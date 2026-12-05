import { Loader2, RefreshCw } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { forgetListedSources } from "@/components/work-card/listedSources";
import { toastFromError, useToast } from "@/components/ui/toast";
import { formatDateTime, formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type FileSource } from "@/lib/api";

/**
 * A DLTree source's last sync and its Sync now control. The list mirror is
 * what card badges read, so the line says how many codes it holds and when it
 * last completed. A finished Sync now hands the source back with the health
 * the sync recorded, so the whole card shows it.
 */
export function DLTreeSyncStatus({
  source,
  readOnly,
  onSynced,
}: {
  source: FileSource;
  readOnly: boolean;
  onSynced: (source: FileSource) => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const toast = useToast();
  const [requesting, setRequesting] = useState(false);
  const current = source.sync;
  const syncing = requesting || Boolean(current?.syncing);

  const syncNow = async () => {
    setRequesting(true);
    try {
      const result = await api.syncDLTreeSource(source.id);
      onSynced(result.source);
      forgetListedSources();
      if (result.synced) toast.success(t("sourceSetup.dltreeSynced"));
      else toast.warning(t(`sourceSetup.dltreeStatus.${statusKey(result.source.sync?.lastStatus ?? "")}`));
    } catch (error) {
      toast.notify(toastFromError(error, t("sourceSetup.dltreeSyncFailed")));
    } finally {
      setRequesting(false);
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
