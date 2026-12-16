import { USER_PREFERENCES_CHANGED } from "@/lib/recommendationSession";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";

import {
  api,
  ApiError,
  type AuthState,
  type CurrentUser,
  type InitialSetupPayload,
  type RuntimeSettings,
} from "@/lib/api";
import { ApiSessionChangedError, apiSessionVersion, subscribeSessionRejected } from "@/lib/apiSession";
import { setDemoMetadataLanguageUser } from "@/lib/demoMetadataLanguages";
import { createEffectScope } from "@/lib/effectScope";
import { consumeOfflineStart, offlineEntry } from "@/lib/offlineEntry";
import { confirmOfflineAccount, forgetOfflineAccount } from "@/lib/offlineStore";
import { offlineCurrentUser } from "@/lib/offlineUserSnapshot";
import { getStoredServerURL } from "@/lib/serverConfig";

type AuthContextValue = {
  isLoading: boolean;
  /**
   * The server could not answer who the viewer is (network failure or a
   * server error). This is not a signed-out state; only `retryBootstrap`
   * or a later successful refresh can resolve it.
   */
  bootstrapFailed: boolean;
  retryBootstrap: () => Promise<void>;
  /**
   * The server could not be reached and the viewer is the account this device
   * last saw confirmed there; only downloaded works can be used, and nothing
   * is written. Retrying the bootstrap leaves it once the server answers.
   */
  offline: boolean;
  recommendationThreshold: number;
  user: CurrentUser | null;
  /** A production instance with no administrator; only initial setup can proceed. */
  setupRequired: boolean;
  login: (username: string, password: string) => Promise<void>;
  completeSetup: (payload: InitialSetupPayload) => Promise<void>;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
  refreshRuntime: () => Promise<void>;
  hasPermission: (permission: string) => boolean;
  runtimeMode: RuntimeSettings["mode"];
  demoMode: boolean;
  anonymousAccessEnabled: boolean;
  /** The Record library is on; known once the viewer is signed in. */
  recordEnabled: boolean;
};

const AuthContext = createContext<AuthContextValue | null>(null);

// Returning to the foreground asks again at most this often.
const FOREGROUND_RECHECK_MS = 60_000;

// A request that never got an answer, or a server error, says nothing about
// the viewer's session. Other rejections keep the signed-out fallback.
function isServerUnavailable(error: unknown) {
  return !(error instanceof ApiError) || error.status >= 500;
}

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [auth, setAuthState] = useState<AuthState | null>(null);
  // Requests made for a Demo session carry its browser-local metadata language.
  const setAuth = useCallback((state: AuthState) => {
    setDemoMetadataLanguageUser(state.authenticated && state.user.demoMode ? state.user.id : null);
    setAuthState(state);
  }, []);
  const [isLoading, setIsLoading] = useState(true);
  const [bootstrapFailed, setBootstrapFailed] = useState(false);
  const [offline, setOffline] = useState(false);
  const offlineRef = useRef(false);
  const setOfflineMode = useCallback((value: boolean) => {
    offlineRef.current = value;
    setOffline(value);
  }, []);
  const [runtimeMode, setRuntimeMode] = useState<RuntimeSettings["mode"]>("production");
  const [anonymousAccessEnabled, setAnonymousAccessEnabled] = useState(false);
  const [recordEnabled, setRecordEnabled] = useState(false);

  const userId = auth?.authenticated ? auth.user.id : null;
  const [recommendationThreshold, setRecommendationThreshold] = useState({ userId, value: 50 });
  useEffect(() => {
    const scope = createEffectScope();
    const refreshPreferences = () =>
      scope.load((signal) => api.getRuntimeSettings(signal), {
        onSuccess: (settings) => setRecommendationThreshold({ userId, value: settings.recommendationThreshold ?? 50 }),
      });
    refreshPreferences();
    window.addEventListener(USER_PREFERENCES_CHANGED, refreshPreferences);
    return () => {
      scope.cancel();
      window.removeEventListener(USER_PREFERENCES_CHANGED, refreshPreferences);
    };
  }, [userId]);

  const lastCheckedRef = useRef(0);
  const refresh = useCallback(async () => {
    const state = await api.me();
    setOfflineMode(false);
    setAuth(state);
    setBootstrapFailed(false);
    lastCheckedRef.current = Date.now();
  }, [setAuth, setOfflineMode]);

  const refreshRuntime = useCallback(async () => {
    const settings = await api.getRuntimeSettings();
    setRuntimeMode(settings.mode);
    setAnonymousAccessEnabled(settings.anonymousAccessEnabled ?? false);
    setRecordEnabled(settings.recordLibraryEnabled ?? false);
  }, []);

  // A network failure or server error keeps the viewer's state unknown rather
  // than presenting it as signed out, so a restart during an outage does not
  // send a signed-in viewer to the login page.
  // An unreachable server opens offline when this device has downloads and
  // the account the server last confirmed for it; otherwise it stays unknown.
  const enterOffline = useCallback(async () => {
    const snapshot = await offlineEntry();
    if (!snapshot) return false;
    setOfflineMode(true);
    setAuth({ authenticated: true, user: offlineCurrentUser(snapshot) });
    setBootstrapFailed(false);
    return true;
  }, [setAuth, setOfflineMode]);

  const bootstrap = useCallback(async () => {
    const version = apiSessionVersion();
    // The server gate already found the server unreachable at startup.
    if (consumeOfflineStart() && (await enterOffline())) return;
    const [authResult, runtimeResult] = await Promise.allSettled([refresh(), refreshRuntime()]);
    if (version !== apiSessionVersion()) return;
    let failed = false;
    if (authResult.status === "rejected") {
      if (isServerUnavailable(authResult.reason)) failed = true;
      else {
        setOfflineMode(false);
        setAuth({ authenticated: false });
      }
    }
    if (runtimeResult.status === "rejected" && isServerUnavailable(runtimeResult.reason)) failed = true;
    if (failed && (offlineRef.current || (await enterOffline()))) return;
    setBootstrapFailed(failed);
  }, [enterOffline, refresh, refreshRuntime, setAuth, setOfflineMode]);

  // The account the server confirms is the one offline mode and the native
  // downloader act for on this server.
  const confirmedUser = !offline && auth?.authenticated ? auth.user : null;
  useEffect(() => {
    if (confirmedUser) void confirmOfflineAccount(getStoredServerURL(), confirmedUser);
  }, [confirmedUser]);

  useEffect(() => {
    void bootstrap().finally(() => setIsLoading(false));
  }, [bootstrap]);

  // A signed-in viewer stays signed in only while the server accepts the
  // session, which can expire or be revoked while the app stays open. A refused
  // request, or a return to the foreground, asks again; only the server's answer
  // changes the state, never a failure to reach it.
  const signedIn = auth?.authenticated === true;
  const signedInRef = useRef(signedIn);
  useEffect(() => {
    signedInRef.current = signedIn;
  }, [signedIn]);
  const recheckingRef = useRef(false);
  const recheckSession = useCallback(() => {
    if (!signedInRef.current || recheckingRef.current) return;
    recheckingRef.current = true;
    lastCheckedRef.current = Date.now();
    void (async () => {
      try {
        const state = await api.me();
        setOfflineMode(false);
        setAuth(state);
        setBootstrapFailed(false);
        // Signed-out readers are told less about the instance; read what they may see.
        if (!state.authenticated) await refreshRuntime();
      } catch {
        // An unreachable server or a changed session says nothing about this one.
      } finally {
        recheckingRef.current = false;
      }
    })();
  }, [refreshRuntime, setAuth, setOfflineMode]);

  useEffect(() => subscribeSessionRejected(recheckSession), [recheckSession]);

  useEffect(() => {
    const onVisibilityChange = () => {
      if (document.visibilityState !== "visible") return;
      if (Date.now() - lastCheckedRef.current < FOREGROUND_RECHECK_MS) return;
      recheckSession();
    };
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => document.removeEventListener("visibilitychange", onVisibilityChange);
  }, [recheckSession]);

  const value = useMemo<AuthContextValue>(
    () => ({
      isLoading,
      bootstrapFailed,
      retryBootstrap: bootstrap,
      offline,
      recommendationThreshold: recommendationThreshold.userId === userId ? recommendationThreshold.value : 50,
      user: auth?.authenticated ? auth.user : null,
      setupRequired: auth?.authenticated === false && auth.setupRequired === true,
      // Signed-out readers are not told which instance features are on, so signing in reads them again.
      login: async (username, password) => {
        const state = await api.login(username, password);
        setOfflineMode(false);
        setAuth(state);
        await refreshRuntime().catch(() => undefined);
      },
      completeSetup: async (payload) => {
        const state = await api.completeInitialSetup(payload);
        setOfflineMode(false);
        setAuth(state);
        await refreshRuntime().catch(() => undefined);
      },
      logout: async () => {
        // Downloads stay on the device; offline entry ends until the next sign-in.
        void forgetOfflineAccount(getStoredServerURL());
        let logoutFailed = false;
        let logoutError: unknown;
        try {
          await api.logout();
        } catch (error) {
          if (error instanceof ApiSessionChangedError) throw error;
          logoutFailed = true;
          logoutError = error;
        }
        await Promise.all([
          refresh().catch((error) => {
            if (error instanceof ApiSessionChangedError) return;
            setOfflineMode(false);
            setAuth({ authenticated: false });
          }),
          refreshRuntime().catch((error) => {
            if (error instanceof ApiSessionChangedError) return;
            setAnonymousAccessEnabled(false);
            setRecordEnabled(false);
          }),
        ]);
        if (logoutFailed) throw logoutError;
      },
      refresh,
      refreshRuntime,
      hasPermission: (permission) => {
        if (!auth?.authenticated) return false;
        return auth.user.permissions.includes(permission) || auth.user.permissions.includes("system:admin");
      },
      runtimeMode,
      demoMode: runtimeMode === "demo",
      anonymousAccessEnabled,
      recordEnabled,
    }),
    [
      anonymousAccessEnabled,
      auth,
      bootstrap,
      bootstrapFailed,
      isLoading,
      offline,
      refresh,
      refreshRuntime,
      runtimeMode,
      recommendationThreshold,
      recordEnabled,
      setAuth,
      setOfflineMode,
      userId,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const value = useContext(AuthContext);
  if (!value) {
    throw new Error("useAuth must be used inside AuthProvider");
  }
  return value;
}
