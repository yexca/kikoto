import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, CloudOff, Download, ExternalLink, Server, WifiOff, X } from "lucide-react";

import { useMobileRuntime } from "@/app/MobileRuntime";
import { Button } from "@/components/ui/button";
import { useToast } from "@/components/ui/toast";
import { deviceKey, localStore } from "@/lib/clientStorage";
import { setManualOffline } from "@/lib/offlineEntry";
import { isNativeApp } from "@/lib/serverConfig";

const DISMISSED_VERSION_NOTICE_KEY = deviceKey("kikoto:dismissed-version-notice");

/**
 * The native shell's banner under the header: offline mode, or the connection
 * and version state. Offline mode turned on by hand says so and turns off here.
 */
export function ConnectionBanner({ offline, manual = false }: { offline: boolean; manual?: boolean }) {
  const mobileRuntime = useMobileRuntime();
  const reconnect = () => void mobileRuntime.reconnect();
  if (offline && manual) return <ManualOfflineBanner />;
  if (offline) return <OfflineModeBanner onReconnect={reconnect} />;
  return (
    <MobileConnectionBanner
      kind={mobileRuntime.connection.kind}
      message={mobileRuntime.connection.message}
      releaseUrl={mobileRuntime.connection.releaseUrl}
      noticeKey={mobileRuntime.connection.noticeKey}
      onReconnect={reconnect}
    />
  );
}

function OfflineModeBanner({ onReconnect }: { onReconnect: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="border-b bg-muted/70 px-4 py-2 text-sm lg:px-6" role="status" data-toast-avoid>
      <div className="flex items-center gap-2">
        <CloudOff className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className="min-w-0 flex-1">{t("offline.banner")}</span>
        <Button variant="outline" size="sm" onClick={onReconnect}>
          {t("account.reconnect")}
        </Button>
      </div>
    </div>
  );
}

function ManualOfflineBanner() {
  const { t } = useTranslation();
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  // Turning it off reconnects as after an outage: the server is checked, then the sign-in.
  const goOnline = () => {
    setBusy(true);
    setManualOffline(false)
      .catch(() => toast.error(t("offline.manualOfflineFailed")))
      .finally(() => setBusy(false));
  };
  return (
    <div className="border-b bg-muted/70 px-4 py-2 text-sm lg:px-6" role="status" data-toast-avoid>
      <div className="flex items-center gap-2">
        <CloudOff className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className="min-w-0 flex-1">{t("offline.manualBanner")}</span>
        <Button variant="outline" size="sm" onClick={goOnline} disabled={busy}>
          {t("offline.goOnline")}
        </Button>
      </div>
    </div>
  );
}

function MobileConnectionBanner({
  kind,
  message,
  releaseUrl,
  noticeKey,
  onReconnect,
}: {
  kind: string;
  message: string;
  releaseUrl: string;
  noticeKey: string;
  onReconnect: () => void;
}) {
  const { t } = useTranslation();
  const [dismissedNotice, setDismissedNotice] = useState(() => localStore.read(DISMISSED_VERSION_NOTICE_KEY) ?? "");
  const isClientUpdate = kind === "client-update-available" || kind === "client-update-required";
  const isServerUpdate = kind === "server-update-available" || kind === "server-update-required";
  const isRequired = kind === "client-update-required" || kind === "server-update-required";
  const isDismissed = !isRequired && noticeKey && dismissedNotice === noticeKey;
  if (!isNativeApp() || !message || ["online", "idle", "checking", "reconnecting"].includes(kind)) return null;
  if (isDismissed) return null;
  const Icon = isRequired ? AlertTriangle : isClientUpdate ? Download : isServerUpdate ? Server : WifiOff;
  return (
    <div className="border-b bg-muted/70 px-4 py-2 text-sm lg:px-6" data-toast-avoid>
      <div className="flex items-center gap-2">
        <Icon className="h-4 w-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1">{message}</span>
        {(isClientUpdate || isServerUpdate) && releaseUrl ? (
          <Button variant="outline" size="sm" asChild>
            <a href={releaseUrl} target="_blank" rel="noreferrer">
              <ExternalLink className="h-3.5 w-3.5" />
              {isClientUpdate ? t("app.viewUpdate") : t("app.viewRelease")}
            </a>
          </Button>
        ) : (
          <Button variant="outline" size="sm" onClick={onReconnect}>
            {t("account.reconnect")}
          </Button>
        )}
        {!isRequired && noticeKey && (
          <button
            className="grid h-9 w-9 shrink-0 place-items-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
            onClick={() => {
              localStore.write(DISMISSED_VERSION_NOTICE_KEY, noticeKey);
              setDismissedNotice(noticeKey);
            }}
            aria-label={t("app.dismissVersionNotice")}
            title={t("app.remindNextVersion")}
          >
            <X className="h-4 w-4" />
          </button>
        )}
      </div>
    </div>
  );
}
