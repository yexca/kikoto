import { ChevronDown, ListChecks, RefreshCw } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import type { WorkListings } from "@/features/work-detail/source/useWorkListings";
import { formatDateTime } from "@/features/work-detail/workDetailHelpers";
import { formatList } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import type { DLTreeWorkSource } from "@/lib/api";

/**
 * One quiet Source info line naming the DLTree sources that list the work,
 * with what each says about it and Check now behind it. A work no source
 * lists has no line.
 */
export function WorkListingsRow({ listings }: { listings: WorkListings }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const rowRef = useRef<HTMLButtonElement | null>(null);
  // The work the details are open for, so they never carry over to another one.
  const [openCode, setOpenCode] = useState<string | null>(null);
  const open = openCode === listings.code;
  const listedNames = listings.sources.filter((source) => source.listed).map((source) => source.displayName);
  // A check that finds the work gone leaves the open details in place to say so.
  if (listings.sources.length === 0 || (listedNames.length === 0 && !open)) return null;
  const label =
    listedNames.length > 0
      ? t("workCard.listedIn", { source: formatList(listedNames, resolvedLocale) })
      : t("libraryDetail.dltreeNotListed");
  const title = t("libraryDetail.dltreeTitle");
  return (
    <>
      <button
        ref={rowRef}
        type="button"
        className="flex min-h-11 w-full items-center gap-2 px-4 text-left text-2xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:bg-muted aria-expanded:text-foreground sm:min-h-10"
        aria-haspopup="dialog"
        aria-expanded={open}
        title={label}
        onClick={() => setOpenCode(open ? null : listings.code)}
      >
        <ListChecks className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate">{label}</span>
        <ChevronDown className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
      </button>
      <AnchoredPopover
        open={open}
        anchorRef={rowRef}
        onOpenChange={(next) => setOpenCode(next ? listings.code : null)}
        ariaLabel={title}
        className="w-[min(20rem,calc(100vw-1.5rem))] p-3 text-sm"
      >
        <div className="flex min-h-7 min-w-0 items-center justify-between gap-2">
          <h4 className="min-w-0 truncate text-xs font-medium text-muted-foreground">{title}</h4>
          {listings.canCheck && (
            <Button
              variant="ghost"
              size="sm"
              className="h-7 shrink-0 px-2 text-xs max-sm:h-11"
              disabled={listings.checking}
              onClick={() => void listings.check()}
            >
              <RefreshCw className={listings.checking ? "h-3.5 w-3.5 animate-spin" : "h-3.5 w-3.5"} />
              {t("libraryDetail.dltreeCheckNow")}
            </Button>
          )}
        </div>
        <ul className="mt-1 divide-y">
          {listings.sources.map((source) => (
            <WorkListingDetails key={source.sourceId} source={source} />
          ))}
        </ul>
      </AnchoredPopover>
    </>
  );
}

function WorkListingDetails({ source }: { source: DLTreeWorkSource }) {
  const { t } = useTranslation();
  const listing = source.listing;
  const facts = [listing?.circle, listing?.sizeBytes ? formatBytes(listing.sizeBytes) : ""].filter(Boolean);
  return (
    <li className="min-w-0 space-y-0.5 py-2 last:pb-0">
      <div className="flex min-w-0 items-center gap-2">
        <span className="truncate font-medium">{source.displayName}</span>
        <Badge variant={source.listed ? "secondary" : "outline"} className="h-5 shrink-0 px-1.5 py-0 text-2xs">
          {source.listed ? t("libraryDetail.dltreeListed") : t("libraryDetail.dltreeNotListed")}
        </Badge>
      </div>
      {listing?.title && <p className="break-words text-xs">{listing.title}</p>}
      {facts.length > 0 && <p className="break-words text-xs text-muted-foreground">{facts.join(" · ")}</p>}
      {source.lastSuccessAt && (
        <p className="text-xs text-muted-foreground">
          {t("libraryDetail.dltreeSyncedAt", { time: formatDateTime(source.lastSuccessAt) })}
        </p>
      )}
      {source.checkError && <p className="text-xs text-warning-foreground">{t("libraryDetail.sourceCheckFailed")}</p>}
    </li>
  );
}
