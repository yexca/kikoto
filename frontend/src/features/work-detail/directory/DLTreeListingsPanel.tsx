import { ListChecks, RefreshCw } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { forgetListedSources } from "@/components/work-card/listedSources";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { toastFromError, useToast } from "@/components/ui/toast";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import { formatDateTime } from "@/features/work-detail/workDetailHelpers";
import { api, type DLTreeWorkListings, type DLTreeWorkSource } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

/**
 * The DLTree sources that list this work. A listed work is known to the index
 * only: it cannot be played, Tracked, or Fetched from there. The panel reads
 * the synced lists; Check now asks each source about this code and keeps the
 * answer. It shows nothing when no DLTree source is enabled.
 */
export function DLTreeListingsPanel({ code }: { code: string }) {
  const { t } = useTranslation();
  const auth = useAuth();
  const toast = useToast();
  const [listings, setListings] = useState<DLTreeWorkListings | null>(null);
  // The code a check is running for; the panel stays mounted across works.
  const [checkingCode, setCheckingCode] = useState<string | null>(null);
  const currentCode = useRef(code);
  const checking = checkingCode === code;
  const canCheck = !auth.demoMode && auth.hasPermission("remote:track");

  useEffect(() => {
    currentCode.current = code;
    setListings(null);
    if (!code) return;
    // The panel is a hint: a viewer who may not read listings sees nothing.
    return startLoad((signal) => api.getWorkDLTreeListings(code, signal), { onSuccess: setListings });
  }, [code]);

  if (!listings || listings.sources.length === 0) return null;

  const checkNow = async () => {
    const checked = code;
    setCheckingCode(checked);
    try {
      const result = await api.checkWorkDLTreeListings(checked);
      // The work may have changed while the sources answered; the cards still learn the answer.
      if (currentCode.current === checked) setListings(result);
      forgetListedSources();
      if (result.sources.some((source) => source.checkError)) toast.warning(t("libraryDetail.dltreeCheckFailed"));
    } catch (error) {
      toast.notify(toastFromError(error, t("libraryDetail.dltreeCheckFailed")));
    } finally {
      setCheckingCode((current) => (current === checked ? null : current));
    }
  };

  return (
    <section className="mt-4 rounded-md border p-3 text-sm" aria-labelledby="dltree-listings-title">
      <div className="flex min-w-0 items-center justify-between gap-2">
        <h3 id="dltree-listings-title" className="flex min-w-0 items-center gap-1.5 font-medium">
          <ListChecks className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span className="truncate">{t("libraryDetail.dltreeTitle")}</span>
        </h3>
        {canCheck && (
          <Button
            variant="ghost"
            size="sm"
            className="h-7 shrink-0 px-2 text-xs"
            disabled={checking}
            onClick={() => void checkNow()}
          >
            <RefreshCw className={checking ? "h-3.5 w-3.5 animate-spin" : "h-3.5 w-3.5"} />
            {t("libraryDetail.dltreeCheckNow")}
          </Button>
        )}
      </div>
      <p className="mt-1 text-xs text-muted-foreground">{t("libraryDetail.dltreeDescription")}</p>
      <ul className="mt-2 divide-y">
        {listings.sources.map((source) => (
          <DLTreeSourceRow key={source.sourceId} source={source} />
        ))}
      </ul>
    </section>
  );
}

function DLTreeSourceRow({ source }: { source: DLTreeWorkSource }) {
  const { t } = useTranslation();
  const listing = source.listing;
  const details = [
    listing?.title,
    listing?.circle,
    listing?.sizeBytes ? formatBytes(listing.sizeBytes) : "",
    source.lastSuccessAt ? t("libraryDetail.dltreeSyncedAt", { time: formatDateTime(source.lastSuccessAt) }) : "",
  ].filter(Boolean);
  return (
    <li className="flex min-w-0 flex-col gap-0.5 py-2 first:pt-0 last:pb-0">
      <div className="flex min-w-0 items-center gap-2">
        <span className="truncate font-medium">{source.displayName}</span>
        <Badge variant={source.listed ? "secondary" : "outline"} className="h-5 shrink-0 px-1.5 py-0 text-2xs">
          {source.listed ? t("libraryDetail.dltreeListed") : t("libraryDetail.dltreeNotListed")}
        </Badge>
        {source.checkError && (
          <span className="shrink-0 text-xs text-warning-foreground">{t("libraryDetail.dltreeCheckFailed")}</span>
        )}
      </div>
      {details.length > 0 && <div className="truncate text-xs text-muted-foreground">{details.join(" · ")}</div>}
    </li>
  );
}
