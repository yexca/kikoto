import { Network } from "@capacitor/network";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";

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

type MobileRuntimeContextValue = {
  connection: MobileConnection;
  keyboardOpen: boolean;
  reconnect: () => Promise<HealthStatus | null>;
};

const initialConnection: MobileConnection = {
  kind: "idle",
  message: "",
  serverVersion: "",
  releaseUrl: "",
  noticeKey: "",
  lastCheckedAt: "",
};

const MANUAL_OFFLINE_MESSAGE = "Offline mode is on.";

function compatibilityMessage(compatibility: AppCompatibility, client: string, server: string) {
  switch (compatibility) {
    case "client-update-required":
      return `${client} is too old for ${server}. Update the app.`;
    case "server-update-required":
      return `${client} needs a newer server than ${server}. Update the server.`;
    case "client-update-available":
      return `${client} lacks features of ${server}. Update the app to use them.`;
    case "server-update-available":
      return `${client} has features that ${server} lacks. Update the server to use them.`;
    case "compatible":
      return "Connected";
  }
}

const MobileRuntimeContext = createContext<MobileRuntimeContextValue>({
  connection: initialConnection,
  keyboardOpen: false,
  reconnect: async () => null,
});

export function MobileRuntimeProvider({ children }: { children: React.ReactNode }) {
  const [connection, setConnection] = useState<MobileConnection>(initialConnection);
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
    const client = `${appClientPlatformName()} client ${APP_CLIENT_VERSION}`;
    const compatibility = appCompatibility(health);
    // The version a dismissed notice stays dismissed for: the one that asks for the update.
    const askedBy = compatibility.startsWith("client-") ? health.version : APP_CLIENT_VERSION;
    const next: MobileConnection = {
      kind: compatibility === "compatible" ? "online" : compatibility,
      message: compatibilityMessage(compatibility, client, `server ${health.version}`),
      serverVersion: health.version,
      releaseUrl: compatibility === "compatible" ? "" : githubReleaseURL(),
      noticeKey: compatibility === "compatible" ? "" : `${compatibility}:${askedBy}`,
      lastCheckedAt: new Date().toISOString(),
    };
    setConnection(next);
    recordDiagnostic({ kind: "connection", message: next.message });
  }, []);

  const reconnect = useCallback(async () => {
    if (!isNativeApp()) return null;
    // Offline mode turned on by hand checks nothing: the server counts as out of reach until it is turned off.
    if (manualOfflineOn()) {
      setConnection((current) =>
        current.kind === "offline" && current.message === MANUAL_OFFLINE_MESSAGE
          ? current
          : {
              ...initialConnection,
              kind: "offline",
              message: MANUAL_OFFLINE_MESSAGE,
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
        message: "Server is not configured.",
        lastCheckedAt: new Date().toISOString(),
      });
      return null;
    }
    setConnection((current) => ({
      ...current,
      kind: current.kind === "offline" ? "reconnecting" : "checking",
      message: "Checking server connection...",
    }));
    try {
      const health = await api.health(server);
      applyHealth(health);
      return health;
    } catch (error) {
      const next = {
        ...initialConnection,
        kind: "offline" as const,
        message: error instanceof ApiError ? failureReason(error) : i18n.t("failure.connection"),
        lastCheckedAt: new Date().toISOString(),
      };
      setConnection(next);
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
        const next = {
          ...initialConnection,
          kind: "offline" as const,
          message: "Network is offline.",
          lastCheckedAt: new Date().toISOString(),
        };
        setConnection(next);
        recordDiagnostic({ kind: "connection", message: next.message });
        return;
      }
      setConnection((current) => ({
        ...current,
        kind: "reconnecting",
        message: `Network changed to ${status.connectionType}; reconnecting...`,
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

  const value = useMemo<MobileRuntimeContextValue>(
    () => ({ connection, keyboardOpen, reconnect }),
    [connection, keyboardOpen, reconnect],
  );
  return <MobileRuntimeContext.Provider value={value}>{children}</MobileRuntimeContext.Provider>;
}

export function useMobileRuntime() {
  return useContext(MobileRuntimeContext);
}
