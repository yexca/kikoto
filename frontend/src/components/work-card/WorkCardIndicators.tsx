import { Captions, History, Star } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useLocale } from "@/i18n/LocaleProvider";
import { ageRatingPresentation } from "@/lib/ageRating";
import { openLibraryAgeRatingSearch } from "@/lib/libraryAgeRatingSearch";
import { cn } from "@/lib/tailwindClassNames";
import { formatCompactCount, formatRating, formatStandardCount } from "./workCardFormat";

export function WorkCardAgeRating({ ageRating: value }: { ageRating?: string }) {
  const { t } = useTranslation();
  const ageRating = ageRatingPresentation(value ?? "");
  if (!ageRating.known) return null;
  return (
    <button
      type="button"
      aria-label={t("library.searchClauseLabels.age", { value: ageRating.label })}
      onClick={(event) => {
        event.stopPropagation();
        openLibraryAgeRatingSearch(value ?? "");
      }}
      className={cn(
        "touch-target relative shrink-0 rounded-full border px-1.5 py-0.5 text-3xs font-semibold leading-none hover:brightness-90 active:brightness-75 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        ageRating.badgeClassName,
      )}
    >
      {ageRating.label}
    </button>
  );
}

export function WorkCardIndicators({
  hasLyrics,
  hasPlaybackHistory,
}: {
  hasLyrics: boolean;
  hasPlaybackHistory: boolean;
}) {
  const { t } = useTranslation();
  if (!hasLyrics && !hasPlaybackHistory) return null;
  return (
    <span className="inline-flex shrink-0 items-center gap-1.5">
      {hasLyrics && (
        <span
          className="inline-flex shrink-0 text-primary"
          title={t("workCard.lyricsAvailable")}
          role="img"
          aria-label={t("workCard.lyricsAvailable")}
        >
          <Captions className="h-3.5 w-3.5" aria-hidden="true" />
        </span>
      )}
      {hasPlaybackHistory && (
        <span
          className="inline-flex shrink-0 text-muted-foreground"
          title={t("workCard.playbackHistory")}
          role="img"
          aria-label={t("workCard.playbackHistory")}
        >
          <History className="h-3.5 w-3.5" aria-hidden="true" />
        </span>
      )}
    </span>
  );
}

export function WorkCardMetrics({
  rating,
  ratingCount,
  sales,
}: {
  rating: number | null;
  ratingCount: number | null;
  sales: number | null;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const normalizedRating = rating !== null && Number.isFinite(rating) ? Math.min(5, Math.max(0, rating)) : null;
  const normalizedRatingCount =
    ratingCount !== null && Number.isFinite(ratingCount) && ratingCount >= 0 ? Math.floor(ratingCount) : null;
  const knownSales = sales !== null && Number.isFinite(sales) && sales >= 0 ? Math.floor(sales) : null;
  // A metric shows only when known, and a work without metadata has no
  // metric line rather than a row of placeholders.
  if (normalizedRating === null && knownSales === null) return null;
  const ratingLabel =
    normalizedRating === null
      ? ""
      : normalizedRatingCount === null
        ? t("workCard.rating", { value: formatRating(normalizedRating, resolvedLocale) })
        : t("workCard.ratingWithCount", {
            value: formatRating(normalizedRating, resolvedLocale),
            count: formatStandardCount(normalizedRatingCount, resolvedLocale),
          });
  const salesLabel =
    knownSales === null ? "" : t("workCard.salesLabel", { value: formatStandardCount(knownSales, resolvedLocale) });
  // Each stat stays whole and wraps as a unit on narrow cards instead of
  // truncating its number.
  return (
    <div className="mt-auto flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 pt-0.5 text-xs text-muted-foreground @max-[12.5rem]/work-card:gap-x-2 @max-[12.5rem]/work-card:gap-y-0.5 @max-[12.5rem]/work-card:pt-0 @max-[12.5rem]/work-card:text-2xs">
      {normalizedRating !== null && (
        <span
          className="inline-flex shrink-0 items-center gap-1"
          title={ratingLabel}
          role="img"
          aria-label={ratingLabel}
        >
          <Star
            className="h-3.5 w-3.5 fill-primary text-primary @max-[12.5rem]/work-card:h-3 @max-[12.5rem]/work-card:w-3"
            aria-hidden="true"
          />
          <span className="font-semibold tabular-nums text-foreground">
            {formatRating(normalizedRating, resolvedLocale)}
          </span>
          {normalizedRatingCount !== null && (
            <span className="tabular-nums">({formatCompactCount(normalizedRatingCount, resolvedLocale)})</span>
          )}
        </span>
      )}
      {knownSales !== null && (
        <span className="inline-flex shrink-0 items-center gap-1" title={salesLabel} aria-label={salesLabel}>
          <span>{t("workCard.sales")}</span>
          <span className="font-semibold tabular-nums text-foreground">
            {formatCompactCount(knownSales, resolvedLocale)}
          </span>
        </span>
      )}
    </div>
  );
}
