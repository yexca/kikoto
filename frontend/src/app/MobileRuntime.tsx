import { Network } from "@capacitor/network";
import type { TFunction } from "i18next";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import i18n from "@/i18n";
import { APP_CLIENT_VERSION, appClientPlatformName, appCompatibility, githubReleaseURL } from "@/lib/appInfo";
import { ApiError, api, type HealthStatus } from "@/lib/api";
import { createEffectScope } from "@/lib/effectScope";
import { failureReason } from "@/lib/failure";
import { recordDiagnostic } from "@/lib/mobileDiagnostics";
import { manualOfflineOn, subscribeOfflineSwitch } from "@/lib/offlineSwitch";
import { getStoredServerURL, isNativeApp } from "@/lib/serverConfig";
import type { AppCompatibility } from "@/lib/versioning";

export type MobileConnectionKind =
  | "idle"
  | "online"
  | "checking"
  | "reconnecting"
  | "offline"
  | "client-update-available"
  | "client-update-required"
  | "server-update-available"
  | "server-update-required";

type MobileConnection = {
  kind: MobileConnectionKind;
  message: string;
  serverVersion: string;
  releaseUrl: string;
  noticeKey: string;
  lastCheckedAt: string;
};

/** What the connection reports: a text that follows the interface language, or the reason a request failed. */
type ConnectionNotice =
  | { code: AppCompatibility; platform: string; client: string; server: string }
  | { code: "checking" | "networkChanged" | "networkOffline" | "notConfigured" | "manualOffline" }
  | { reason: string };

type ConnectionState = Omit<MobileConnection, "message"> & { notice: ConnectionNotice | null };

type MobileRuntimeContextValue = {
  connection: MobileConnection;
  keyboardOpen: boolean;
  reconnect: () => Promise<HealthStatus | null>;
};

const initialConnection: ConnectionState = {
  kind: "idle",
  notice: null,
  serverVersion: "",
  releaseUrl: "",
  noticeKey: "",
  lastCheckedAt: "",
};

function connectionMessage(notice: ConnectionNotice | null, t: TFunction) {
  if (!notice) return "";
  if ("reason" in notice) return notice.reason;
  return t(`serverConnection.${notice.code}`, { ...notice });
}

const MobileRuntimeContext = createContext<MobileRuntimeContextValue>({
  connection: { ...initialConnection, message: "" },
  keyboardOpen: false,
  reconnect: async () => null,
});

export function MobileRuntimeProvider({ children }: { children: React.ReactNode }) {
  const { t } = useTranslation();
  const [connection, setConnection] = useState<ConnectionState>(initialConnection);
  const [keyboardOpen, setKeyboardOpen] = useState(false);
  const keyboardBaselineHeight = useRef(0);

  useEffect(() => {
    const root = document.documentElement;
    if (!isNativeApp()) {
      root.removeAttribute("data-native-app");
      return;
    }
    root.dataset.nativeApp = "true";
    return () => root.removeAttribute("data-native-app");
  }, []);

  const applyHealth = useCallback((health: HealthStatus) => {
    const compatibility = appCompatibility(health);
    // The version a dismissed notice stays dismissed for: the one that asks for the update.
    const askedBy = compatibility.startsWith("client-") ? health.version : APP_CLIENT_VERSION;
    const next: ConnectionState = {
      kind: compatibility === "compatible" ? "online" : compatibility,
      notice: {
        code: compatibility,
        platform: appClientPlatformName(),
        client: APP_CLIENT_VERSION,
        server: health.version,
      },
      serverVersion: health.version,
      releaseUrl: compatibility === "compatible" ? "" : githubReleaseURL(),
      noticeKey: compatibility === "compatible" ? "" : `${compatibility}:${askedBy}`,
      lastCheckedAt: new Date().toISOString(),
    };
    setConnection(next);
    recordDiagnostic({ kind: "connection", message: `${compatibility} with server ${health.version}` });
  }, []);

  const reconnect = useCallback(async () => {
    if (!isNativeApp()) return null;
    // Offline mode turned on by hand checks nothing: the server counts as out of reach until it is turned off.
    if (manualOfflineOn()) {
      setConnection((current) =>
        current.notice && "code" in current.notice && current.notice.code === "manualOffline"
          ? current
          : {
              ...initialConnection,
              kind: "offline",
              notice: { code: "manualOffline" },
              lastCheckedAt: new Date().toISOString(),
            },
      );
      return null;
    }
    const server = getStoredServerURL();
    if (!server) {
      setConnection({
        ...initialConnection,
        kind: "offline",
        notice: { code: "notConfigured" },
        lastCheckedAt: new Date().toISOString(),
      });
      return null;
    }
    setConnection((current) => ({
      ...current,
      kind: current.kind === "offline" ? "reconnecting" : "checking",
      notice: { code: "checking" },
    }));
    try {
      const health = await api.health(server);
      applyHealth(health);
      return health;
    } catch (error) {
      setConnection({
        ...initialConnection,
        kind: "offline",
        notice: { reason: error instanceof ApiError ? failureReason(error) : i18n.t("failure.connection") },
        lastCheckedAt: new Date().toISOString(),
      });
      recordDiagnostic({
        kind: "connection",
        message: "Connection failed",
        detail: error instanceof Error ? error.message : String(error),
      });
      return null;
    }
  }, [applyHealth]);

  useEffect(() => {
    const viewport = window.visualViewport;
    const root = document.documentElement;
    const isTextInput = (element: Element | null) => {
      if (!(element instanceof HTMLElement)) return false;
      return element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement || element.isContentEditable;
    };
    const currentViewportHeight = () => viewport?.height ?? window.innerHeight;
    const applyViewportMetrics = () => {
      root.style.setProperty("--visual-viewport-width", `${Math.max(1, viewport?.width ?? window.innerWidth)}px`);
      root.style.setProperty("--visual-viewport-height", `${Math.max(1, currentViewportHeight())}px`);
      root.style.setProperty("--visual-viewport-offset-top", `${Math.max(0, viewport?.offsetTop ?? 0)}px`);
      root.style.setProperty("--visual-viewport-offset-left", `${Math.max(0, viewport?.offsetLeft ?? 0)}px`);
    };
    keyboardBaselineHeight.current = Math.max(window.innerHeight, currentViewportHeight());
    let frame: number | null = null;
    const updateKeyboardState = () => {
      frame = null;
      applyViewportMetrics();
      const height = currentViewportHeight();
      const baseline = keyboardBaselineHeight.current || height;
      const focused = isTextInput(document.activeElement);
      const compactViewport = window.matchMedia("(max-width: 1023px)").matches;
      const open = compactViewport && focused && baseline - height > 120;
      setKeyboardOpen(open);
      if (!focused && baseline - height <= 120) {
        keyboardBaselineHeight.current = Math.max(window.innerHeight, height);
      }
    };
    const scheduleUpdate = () => {
      if (frame !== null) return;
      frame = window.requestAnimationFrame(updateKeyboardState);
    };
    updateKeyboardState();
    window.addEventListener("resize", scheduleUpdate);
    window.addEventListener("focusin", scheduleUpdate);
    window.addEventListener("focusout", scheduleUpdate);
    viewport?.addEventListener("resize", scheduleUpdate);
    viewport?.addEventListener("scroll", scheduleUpdate);
    return () => {
      if (frame !== null) window.cancelAnimationFrame(frame);
      window.removeEventListener("resize", scheduleUpdate);
      window.removeEventListener("focusin", scheduleUpdate);
      window.removeEventListener("focusout", scheduleUpdate);
      viewport?.removeEventListener("resize", scheduleUpdate);
      viewport?.removeEventListener("scroll", scheduleUpdate);
      root.style.removeProperty("--visual-viewport-width");
      root.style.removeProperty("--visual-viewport-height");
      root.style.removeProperty("--visual-viewport-offset-top");
      root.style.removeProperty("--visual-viewport-offset-left");
    };
  }, []);

  // Turning offline mode on by hand drops the connection; turning it off reconnects as after an outage.
  useEffect(() => {
    if (!isNativeApp()) return;
    let manual = manualOfflineOn();
    return subscribeOfflineSwitch(() => {
      if (manualOfflineOn() === manual) return;
      manual = manualOfflineOn();
      void reconnect();
    });
  }, [reconnect]);

  useEffect(() => {
    if (!isNativeApp()) return;
    void reconnect();
    const timer = window.setInterval(() => {
      void reconnect();
    }, 30000);
    const scope = createEffectScope();
    Network.addListener("networkStatusChange", (status) => {
      if (scope.signal.aborted) return;
      if (!status.connected && !manualOfflineOn()) {
        setConnection({
          ...initialConnection,
          kind: "offline",
          notice: { code: "networkOffline" },
          lastCheckedAt: new Date().toISOString(),
        });
        recordDiagnostic({ kind: "connection", message: "Network is offline." });
        return;
      }
      setConnection((current) => ({
        ...current,
        kind: "reconnecting",
        notice: { code: "networkChanged" },
      }));
      void reconnect();
    }).catch((error) => {
      recordDiagnostic({
        kind: "runtime",
        message: "Network listener failed",
        detail: error instanceof Error ? error.message : String(error),
      });
    });
    return () => {
      scope.cancel();
      window.clearInterval(timer);
      void Network.removeAllListeners();
    };
  }, [reconnect]);

  const value = useMemo<MobileRuntimeContextValue>(() => {
    const { notice, ...status } = connection;
    return { connection: { ...status, message: connectionMessage(notice, t) }, keyboardOpen, reconnect };
  }, [connection, keyboardOpen, reconnect, t]);
  return <MobileRuntimeContext.Provider value={value}>{children}</MobileRuntimeContext.Provider>;
}

export function useMobileRuntime() {
  return useContext(MobileRuntimeContext);
}
