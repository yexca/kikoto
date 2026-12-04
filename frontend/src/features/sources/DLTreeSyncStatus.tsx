import { Loader2, RefreshCw } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { forgetListedSources } from "@/components/work-card/listedSources";
import { toastFromError, useToast } from "@/components/ui/toast";
import { formatDateTime, formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type DLTreeSyncState, type FileSource } from "@/lib/api";

/**
 * A DLTree source's last sync and its Sync now control. The list mirror is
 * what card badges read, so the line says how many codes it holds and when it
 * last completed.
 */
export function DLTreeSyncStatus({ source, readOnly }: { source: FileSource; readOnly: boolean }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const toast = useToast();
  const [state, setState] = useState<DLTreeSyncState | undefined>(source.sync);
  const [syncing, setSyncing] = useState(false);
  const current = state ?? source.sync;

  const syncNow = async () => {
    setSyncing(true);
    try {
      const result = await api.syncDLTreeSource(source.id);
      setState(result.sync);
      forgetListedSources();
      if (result.synced) toast.success(t("sourceSetup.dltreeSynced"));
      else toast.warning(t(`sourceSetup.dltreeStatus.${statusKey(result.sync.lastStatus)}`));
    } catch (error) {
      toast.notify(toastFromError(error, t("sourceSetup.dltreeSyncFailed")));
    } finally {
      setSyncing(false);
    }
  };

  const lastSuccess = current?.lastSuccessAt ? formatDateTime(current.lastSuccessAt, resolvedLocale) : "";
  const failed = current && current.lastStatus !== "ok" && current.lastStatus !== "never";
  return (
    <div className="flex min-w-0 items-center justify-between gap-2 pl-5 text-xs">
      <span className="min-w-0 truncate text-muted-foreground">
        {lastSuccess
          ? t("sourceSetup.dltreeListed", {
              codes: formatNumber(current?.entryCount ?? 0, resolvedLocale),
              time: lastSuccess,
            })
          : t("sourceSetup.dltreeStatus.never")}
        {failed && (
          <span className="text-warning-foreground">
            {" · "}
            {t(`sourceSetup.dltreeStatus.${statusKey(current.lastStatus)}`)}
          </span>
        )}
      </span>
      <Button
        variant="ghost"
        size="sm"
        className="h-7 shrink-0 px-2 text-xs"
        disabled={readOnly || syncing || !source.enabled}
        onClick={() => void syncNow()}
      >
        {syncing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RefreshCw className="h-3.5 w-3.5" />}
        {t("sourceSetup.dltreeSyncNow")}
      </Button>
    </div>
  );
}

function statusKey(status: string) {
  return ["unauthorized", "unsupported", "unavailable"].includes(status) ? status : "unavailable";
}
