import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { useMobileRuntime, type MobileConnectionKind } from "@/app/MobileRuntime";
import { useToast } from "@/components/ui/toast";
import { useOfflineDownloads, useOfflineSwitch } from "@/hooks/useOfflineDownloads";
import { supportsOfflineDownloads } from "@/lib/offlineStore";
import { setOfflineModeActive } from "@/lib/offlineSwitch";

// Every health answer reaches the server, whatever it says about versions.
const reachableKinds: ReadonlySet<MobileConnectionKind> = new Set([
  "online",
  "client-update-available",
  "client-update-required",
  "server-update-available",
  "server-update-required",
]);

/**
 * Whether the app shows this device's downloads instead of the server.
 * It does when the app opened without the server, and on Android when the
 * server stops answering during a session while there are downloads. A
 * check in progress keeps the last answer. Once the server answers again
 * the normal bootstrap runs, and `epoch` changes so the server's pages
 * mount afresh instead of mixing with what offline mode showed.
 *
 * Offline mode turned on by hand (`manual`) is the same offline mode: the
 * connection reads as lost without a request, and turning it off reconnects.
 */
export function useOfflineMode() {
  const auth = useAuth();
  const { t } = useTranslation();
  const toast = useToast();
  const { connection } = useMobileRuntime();
  const { works } = useOfflineDownloads();
  const { manualOffline } = useOfflineSwitch();
  const kind = connection.kind;
  const [serverLost, setServerLost] = useState(false);
  const [epoch, setEpoch] = useState(0);

  useEffect(() => {
    if (kind === "offline") setServerLost(true);
    else if (reachableKinds.has(kind)) setServerLost(false);
  }, [kind]);

  const duringSession =
    supportsOfflineDownloads() && serverLost && Boolean(auth.user) && !auth.demoMode && works.length > 0;
  // A signed-in device stays offline while the switch is on, even after its last download goes.
  const offline = auth.offline || duringSession || (manualOffline && Boolean(auth.user));

  useEffect(() => {
    setOfflineModeActive(offline);
  }, [offline]);

  const { retryBootstrap } = auth;
  const reachable = reachableKinds.has(kind);
  useEffect(() => {
    if (auth.offline && reachable) void retryBootstrap();
  }, [auth.offline, reachable, retryBootstrap]);

  const previous = useRef({ offline, startedOffline: auth.offline });
  useEffect(() => {
    const before = previous.current;
    previous.current = { offline, startedOffline: auth.offline };
    if (!before.offline || offline) return;
    setEpoch((value) => value + 1);
    toast.success(t("offline.backOnline"));
    // An app that opened offline already reran the bootstrap above.
    if (!before.startedOffline) void retryBootstrap();
  }, [auth.offline, offline, retryBootstrap, t, toast]);

  return { offline, manual: offline && manualOffline, epoch };
}
