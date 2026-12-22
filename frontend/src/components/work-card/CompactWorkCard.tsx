import { AudioLines, ChevronDown, Headphones, MicVocal, Star } from "lucide-react";
import { useId, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useLocale } from "@/i18n/LocaleProvider";
import { assetURL } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import { useCoverSourceMarks } from "./listedSources";
import { useWorkCardEntityActions } from "./useWorkCardEntityActions";
import { formatCompactCount, formatDiscount, formatPrice, formatRating } from "./workCardFormat";
import { WorkCardAgeRating, WorkCardIndicators } from "./WorkCardIndicators";
import { availabilityDotClassName } from "./sourceBadges";
import { coverSourceIcon } from "./WorkCardMedia";
import type { WorkCardBadge, WorkCardShellProps, WorkCardViewModel } from "./workCardModel";
import { quickMarkMeta } from "./WorkCardQuickMark";
import { WorkCardShell } from "./WorkCardShell";
import { WorkCardTags } from "./WorkCardTags";
import { coverChipClassName } from "./coverChip";
import { DownloadedCoverBadge } from "./DownloadedCoverBadge";

/**
 * Reduced layouts for a work card. `simple` rests on the cover, the title, and
 * one credit line, and shows the remaining facts and the action row on demand;
 * `row` puts a small cover beside the facts so a single phone column scans
 * like a track list; `tile` keeps the cover dominant and drops tags and
 * credits to stay short; `cover` is the cover and the title alone, without the
 * action row, for scanning a collection by its artwork.
 */
export type CompactWorkCardLayout = "simple" | "row" | "tile" | "cover";

type ReducedWorkCardLayout = Exclude<CompactWorkCardLayout, "simple">;

/** The card for a collection's layout: a reduced layout, or the regular card for null. */
export function LayoutWorkCard({ layout, ...props }: WorkCardShellProps & { layout: CompactWorkCardLayout | null }) {
  return layout ? <CompactWorkCardShell layout={layout} {...props} /> : <WorkCardShell {...props} />;
}

export function CompactWorkCardShell({ layout, ...props }: WorkCardShellProps & { layout: CompactWorkCardLayout }) {
  return layout === "simple" ? <SimpleWorkCardShell {...props} /> : <ReducedWorkCardShell layout={layout} {...props} />;
}

/**
 * The simple card. At rest it is the cover with its quiet status (source
 * marks, listening progress, and the quick mark), the title, and one credit
 * line. The details hold the code, age rating, series, tags, metrics, price,
 * and the action row. On a fine pointer they open over the cards below while
 * the card is hovered, holds keyboard focus, or has a menu open, so the grid
 * never moves; on a touch screen a toggle at the end of the credit line opens
 * them in place. They mount on first use, so a page of resting cards measures
 * no tags. Keyboard focus is card state rather than a `:focus-visible` rule:
 * a control that a style rule hides while focus moves cannot take the focus,
 * so Tab would never reach the details.
 */
function SimpleWorkCardShell({
  work,
  selection,
  footer,
  canOpen = true,
  onOpen,
  onCircleOpen,
  onVoiceOpen,
  onSeriesOpen,
  onTagOpen,
  onRecommendationOpen,
}: WorkCardShellProps) {
  const { t } = useTranslation();
  const { circleOpen, seriesOpen, voiceOpen } = useWorkCardEntityActions(work, {
    onCircleOpen,
    onVoiceOpen,
    onSeriesOpen,
  });
  const interactive = Boolean(onOpen) && canOpen;
  const [detailsMounted, setDetailsMounted] = useState(false);
  const [detailsOpen, setDetailsOpen] = useState(false);
  const [keyboardFocused, setKeyboardFocused] = useState(false);
  const detailsId = useId();
  const hasTags = work.dlsiteTags.length > 0 || (work.userTags?.length ?? 0) > 0;
  const mountDetails = () => setDetailsMounted(true);
  const toggleLabel = detailsOpen ? t("workCard.hideDetails") : t("workCard.showDetails");
  return (
    <Card
      className="work-card-simple @container/work-card relative flex h-full flex-col"
      data-testid="work-card"
      data-card-layout="simple"
      data-details-open={detailsOpen || keyboardFocused ? "true" : undefined}
      onPointerEnter={mountDetails}
      onFocus={(event) => {
        mountDetails();
        if (event.target.matches(":focus-visible")) setKeyboardFocused(true);
      }}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setKeyboardFocused(false);
      }}
    >
      <div className="relative flex shrink-0 flex-col">
        <div
          className={cn(
            "flex flex-col rounded-[inherit] text-left transition-transform duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring motion-reduce:transition-none",
            interactive
              ? "cursor-pointer active:scale-[var(--press-scale)] motion-reduce:active:scale-100"
              : "cursor-default",
          )}
          role={interactive ? "button" : undefined}
          tabIndex={interactive ? 0 : undefined}
          onClick={interactive ? onOpen : undefined}
          onKeyDown={
            interactive
              ? (event) => {
                  if (event.target !== event.currentTarget) return;
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    onOpen?.();
                  }
                }
              : undefined
          }
        >
          <div className="p-1.5 pb-0">
            <CompactCover
              work={work}
              layout="simple"
              selection={selection}
              onRecommendationOpen={onRecommendationOpen}
            />
          </div>
          <div className="flex flex-col gap-1 px-2.5 pb-2.5 pt-2">
            <h3
              className="line-clamp-2 min-h-10 text-[0.9375rem] font-semibold leading-5 @max-[12.5rem]/work-card:text-sm"
              title={work.title}
            >
              {work.title}
              {work.titleSource === "llm" && (
                <span
                  className="ml-1 rounded border px-1 text-[10px] font-normal text-muted-foreground"
                  title={t("workTitles.llm")}
                  aria-label={t("workTitles.llm")}
                >
                  {t("workTitles.llmBadge")}
                </span>
              )}
            </h3>
            <div className="work-card-simple-credit min-w-0">
              <CreditLine work={work} onCircleOpen={circleOpen} onVoiceOpen={voiceOpen} />
            </div>
          </div>
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          className="work-card-details-toggle absolute bottom-1 right-1 text-muted-foreground"
          aria-expanded={detailsOpen}
          aria-controls={detailsMounted ? detailsId : undefined}
          aria-label={toggleLabel}
          title={toggleLabel}
          onClick={() => {
            setDetailsMounted(true);
            setDetailsOpen((open) => !open);
          }}
        >
          <ChevronDown
            className={cn("h-4 w-4 transition-transform motion-reduce:transition-none", detailsOpen && "rotate-180")}
            aria-hidden="true"
          />
        </Button>
      </div>
      {detailsMounted && (
        <div id={detailsId} className="work-card-details">
          <div className="flex flex-col gap-2 px-2.5 pb-2.5 pt-0.5">
            <CodeLine work={work} />
            {work.series && (
              <div className="min-w-0 truncate text-[0.8125rem] leading-[1.125rem]" title={work.series}>
                {seriesOpen ? (
                  <button type="button" className="text-foreground/80 hover:text-primary" onClick={seriesOpen}>
                    {work.series}
                  </button>
                ) : (
                  <span className="text-foreground/80">{work.series}</span>
                )}
              </div>
            )}
            {hasTags && (
              <WorkCardTags
                dlsiteTags={work.dlsiteTags}
                userTags={work.userTags ?? []}
                emptyLabel={t("workCard.noDlsiteTags")}
                onTagOpen={onTagOpen}
              />
            )}
            <MetricLine work={work} />
            <ProgressLine work={work} className="px-0 pb-0" />
          </div>
          {footer}
        </div>
      )}
    </Card>
  );
}

function ReducedWorkCardShell({
  layout,
  work,
  selection,
  footer,
  canOpen = true,
  onOpen,
  onCircleOpen,
  onVoiceOpen,
  onSeriesOpen,
  onTagOpen,
  onRecommendationOpen,
}: WorkCardShellProps & { layout: ReducedWorkCardLayout }) {
  const { t } = useTranslation();
  const { circleOpen, voiceOpen } = useWorkCardEntityActions(work, { onCircleOpen, onVoiceOpen, onSeriesOpen });
  const interactive = Boolean(onOpen) && canOpen;
  const hasTags = work.dlsiteTags.length > 0 || (work.userTags?.length ?? 0) > 0;
  const cover = (
    <CompactCover work={work} layout={layout} selection={selection} onRecommendationOpen={onRecommendationOpen} />
  );
  return (
    <Card
      className="group h-full overflow-hidden transition-[border-color,transform] duration-150 hover:border-primary/40 focus-within:border-primary/40 active:scale-[var(--press-scale)] motion-reduce:transition-none motion-reduce:active:scale-100"
      data-testid="work-card"
      data-card-layout={layout}
    >
      <CardContent className="flex h-full flex-col rounded-[inherit] p-0">
        <div
          className={cn(
            "flex flex-1 flex-col rounded-t-[inherit] text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
            interactive ? "cursor-pointer" : "cursor-default",
          )}
          role={interactive ? "button" : undefined}
          tabIndex={interactive ? 0 : undefined}
          onClick={interactive ? onOpen : undefined}
          onKeyDown={
            interactive
              ? (event) => {
                  if (event.target !== event.currentTarget) return;
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    onOpen?.();
                  }
                }
              : undefined
          }
        >
          {layout === "row" ? (
            <>
              <div className="flex gap-3 p-2.5 pb-2">
                <div className="w-[7.5rem] shrink-0">{cover}</div>
                <div className="flex min-w-0 flex-1 flex-col gap-1">
                  <CodeLine work={work} />
                  <h3 className="line-clamp-2 text-[0.9375rem] font-semibold leading-5" title={work.title}>
                    {work.title}
                    {work.titleSource === "llm" && (
                      <span
                        className="ml-1 rounded border px-1 text-[10px] font-normal text-muted-foreground"
                        title={t("workTitles.llm")}
                        aria-label={t("workTitles.llm")}
                      >
                        {t("workTitles.llmBadge")}
                      </span>
                    )}
                  </h3>
                  <CreditLine work={work} onCircleOpen={circleOpen} onVoiceOpen={voiceOpen} />
                  <MetricLine work={work} className="mt-auto pt-0.5" />
                </div>
              </div>
              {hasTags && (
                <div className="px-2.5 pb-2">
                  <WorkCardTags
                    dlsiteTags={work.dlsiteTags}
                    userTags={work.userTags ?? []}
                    emptyLabel={t("workCard.noDlsiteTags")}
                    singleRow
                    onTagOpen={onTagOpen}
                  />
                </div>
              )}
              <ProgressLine work={work} />
            </>
          ) : layout === "tile" ? (
            <>
              <div className="p-1.5 pb-0">{cover}</div>
              <div className="flex flex-1 flex-col gap-1 px-2.5 pb-2.5 pt-2">
                <CodeLine work={work} />
                <h3 className="line-clamp-2 min-h-10 text-sm font-semibold leading-5" title={work.title}>
                  {work.title}
                  {work.titleSource === "llm" && (
                    <span
                      className="ml-1 rounded border px-1 text-[10px] font-normal text-muted-foreground"
                      title={t("workTitles.llm")}
                      aria-label={t("workTitles.llm")}
                    >
                      {t("workTitles.llmBadge")}
                    </span>
                  )}
                </h3>
                <CreditLine work={work} onCircleOpen={circleOpen} />
                <MetricLine work={work} hidePrice className="mt-auto pt-0.5" />
              </div>
            </>
          ) : (
            <>
              <div className="p-1.5 pb-0">{cover}</div>
              <div className="px-2 pb-2 pt-1.5">
                <h3 className="line-clamp-2 min-h-9 text-[0.8125rem] font-medium leading-[1.125rem]" title={work.title}>
                  {work.title}
                  {work.titleSource === "llm" && (
                    <span
                      className="ml-1 rounded border px-1 text-[10px] font-normal text-muted-foreground"
                      title={t("workTitles.llm")}
                      aria-label={t("workTitles.llm")}
                    >
                      {t("workTitles.llmBadge")}
                    </span>
                  )}
                </h3>
              </div>
            </>
          )}
        </div>
        {layout !== "cover" && footer}
      </CardContent>
    </Card>
  );
}

/** Loading placeholder with the same footprint as the matching card layout. */
export function CompactWorkCardSkeleton({ layout }: { layout: CompactWorkCardLayout }) {
  if (layout === "simple") {
    return (
      <div
        className="skeleton-reveal flex h-full flex-col overflow-hidden rounded-lg border bg-card"
        aria-hidden="true"
      >
        <div className="p-1.5 pb-0">
          <Skeleton className="aspect-[4/3] rounded-[calc(var(--radius)-4px)]" />
        </div>
        <div className="flex flex-col gap-2 px-2.5 pb-2.5 pt-2.5">
          <Skeleton className="h-4 w-full" />
          <Skeleton className="h-4 w-2/3" />
          <Skeleton className="h-3 w-1/2" />
        </div>
      </div>
    );
  }
  if (layout === "cover") {
    return (
      <div
        className="skeleton-reveal flex h-full flex-col overflow-hidden rounded-lg border bg-card"
        aria-hidden="true"
      >
        <div className="p-1.5 pb-0">
          <Skeleton className="aspect-[4/3] rounded-[calc(var(--radius)-4px)]" />
        </div>
        <div className="flex h-[3.125rem] flex-col justify-center gap-1.5 px-2">
          <Skeleton className="h-3 w-full" />
          <Skeleton className="h-3 w-2/3" />
        </div>
      </div>
    );
  }
  return (
    <div className="skeleton-reveal flex h-full flex-col overflow-hidden rounded-lg border bg-card" aria-hidden="true">
      {layout === "row" ? (
        <>
          <div className="flex gap-3 p-2.5 pb-2">
            <Skeleton className="aspect-[4/3] w-[7.5rem] shrink-0 rounded-[calc(var(--radius)-4px)]" />
            <div className="flex min-w-0 flex-1 flex-col gap-2 pt-0.5">
              <Skeleton className="h-3 w-1/3" />
              <Skeleton className="h-4 w-full" />
              <Skeleton className="h-4 w-2/3" />
              <Skeleton className="h-3 w-1/2" />
            </div>
          </div>
          <div className="flex gap-1.5 px-2.5 pb-2">
            <Skeleton className="h-6 w-14" />
            <Skeleton className="h-6 w-20" />
            <Skeleton className="h-6 w-16" />
          </div>
          <div className="mt-auto h-10 border-t border-border/40" />
        </>
      ) : (
        <>
          <div className="p-1.5 pb-0">
            <Skeleton className="aspect-[4/3] rounded-[calc(var(--radius)-4px)]" />
          </div>
          <div className="flex flex-1 flex-col gap-2 px-2.5 pb-2.5 pt-2">
            <Skeleton className="h-3 w-1/2" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-2/3" />
            <Skeleton className="h-3 w-1/2" />
          </div>
          <div className="mt-auto h-11 border-t border-border/70" />
        </>
      )}
    </div>
  );
}

function CompactCover({
  work,
  layout,
  selection,
  onRecommendationOpen,
}: {
  work: WorkCardViewModel;
  layout: CompactWorkCardLayout;
  selection?: ReactNode;
  onRecommendationOpen?: () => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  // A cover card keeps the artwork clear of facts: only source marks and the
  // selection control ride on it.
  const coverOnly = layout === "cover";
  const price = work.price ?? null;
  const progress = coverOnly ? null : (work.progress ?? null);
  const highlighted = work.recommendationHighlighted ?? true;
  // A simple card keeps the score with its details; the order already ranks the works.
  const recommendationClassName = cn(
    coverChipClassName,
    "absolute left-1 top-1 h-5 gap-0.5 px-1.5 text-2xs tabular-nums",
    !highlighted && "font-medium text-muted-foreground",
    layout === "simple" && "work-card-details-only",
  );
  const mark = layout === "simple" && work.mark && work.mark !== "none" ? work.mark : null;
  const markMeta = mark ? quickMarkMeta(mark) : null;
  const markLabel = mark ? t("workCard.mark", { status: t(`workCard.status.${mark}`) }) : "";
  const recommendationContent = (
    <>
      <Star
        className={cn("h-3 w-3", highlighted ? "fill-primary text-primary" : "text-muted-foreground")}
        aria-hidden="true"
      />
      {Number.isFinite(work.recommendationScore) && <span>{work.recommendationScore}</span>}
    </>
  );
  return (
    <div className="relative aspect-[4/3] overflow-hidden rounded-[calc(var(--radius)-4px)] bg-muted after:pointer-events-none after:absolute after:inset-0 after:rounded-[inherit] after:ring-1 after:ring-inset after:ring-foreground/5">
      {work.coverUrl ? (
        <img
          src={assetURL(work.coverUrl)}
          alt=""
          className={cn("h-full w-full", layout === "row" ? "object-cover" : "object-contain")}
          loading="lazy"
          decoding="async"
        />
      ) : (
        <div className="flex h-full flex-col items-center justify-center gap-1 bg-secondary text-secondary-foreground">
          <AudioLines className="h-6 w-6 opacity-50" aria-hidden="true" />
          <span className="max-w-full truncate px-2 font-mono text-2xs opacity-70">
            {work.code || t("workCard.source")}
          </span>
        </div>
      )}
      {work.recommended &&
        !coverOnly &&
        (onRecommendationOpen ? (
          <button
            type="button"
            className={recommendationClassName}
            title={t("workCard.explainRecommendationScore")}
            aria-label={`${t("workCard.explainRecommendationScore")} ${work.recommendationScore ?? 0}`}
            onClick={(event) => {
              event.stopPropagation();
              onRecommendationOpen();
            }}
          >
            {recommendationContent}
          </button>
        ) : (
          <div
            className={cn(
              recommendationClassName,
              work.recommendationRevealDelay !== undefined && "recommendation-reveal",
            )}
            style={
              work.recommendationRevealDelay === undefined
                ? undefined
                : { animationDelay: `${work.recommendationRevealDelay}ms` }
            }
            title={t("workCard.recommendedForYou")}
            aria-label={t("workCard.recommendedForYou")}
          >
            {recommendationContent}
          </div>
        ))}
      {selection ?? <DownloadedCoverBadge code={work.code} compact className="absolute right-1 top-1" />}
      <div className="absolute inset-x-1 bottom-1 flex items-end gap-1">
        <CoverSourceMarks work={work} />
        {layout === "tile" && price !== null && (
          <span className={cn(coverChipClassName, "ml-auto h-5 shrink-0 px-1.5 text-2xs tabular-nums")}>
            {price === 0 ? t("workCard.free") : formatPrice(price, work.priceCurrency, resolvedLocale)}
          </span>
        )}
        {markMeta && (
          <span
            role="img"
            aria-label={markLabel}
            title={markLabel}
            className={cn(coverChipClassName, "ml-auto h-5 w-5 shrink-0 justify-center px-0")}
          >
            <markMeta.icon className={cn("h-3 w-3", markMeta.className)} aria-hidden="true" />
          </span>
        )}
      </div>
      {progress && (
        <div className="absolute inset-x-0 bottom-0 h-1 bg-foreground/15" aria-hidden="true">
          <div className="h-full bg-primary" style={{ width: `${progress.percent}%` }} />
        </div>
      )}
    </div>
  );
}

// A cover this small has room for one labeled mark or two icon marks; the rest
// are summarized as a count and listed in the tooltip.
function CoverSourceMarks({ work }: { work: WorkCardViewModel }) {
  const items: WorkCardBadge[] = useCoverSourceMarks(work);
  if (items.length === 0) return null;
  const chipClassName = cn(coverChipClassName, "h-5 text-2xs font-medium");
  if (work.sourceBadgeStyle === "icon") {
    const visible = items.slice(0, 2);
    const hidden = items.slice(2);
    return (
      <div className="flex min-w-0 items-center gap-1">
        {visible.map((badge) => {
          const Icon = coverSourceIcon(badge);
          const label = badge.title && badge.title !== badge.label ? `${badge.label} (${badge.title})` : badge.label;
          return (
            <span
              key={badge.key ?? badge.label}
              role="img"
              aria-label={label}
              title={label}
              className={cn(
                chipClassName,
                "w-5 shrink-0 justify-center px-0",
                badge.variant === "warning" && "text-warning-foreground",
              )}
            >
              <Icon className="h-3 w-3" aria-hidden="true" />
            </span>
          );
        })}
        {hidden.length > 0 && (
          <span className={cn(chipClassName, "shrink-0 px-1.5")} title={hidden.map((badge) => badge.label).join(", ")}>
            +{hidden.length}
          </span>
        )}
      </div>
    );
  }
  const [first, ...rest] = items;
  return (
    <span
      className={cn(chipClassName, "min-w-0 gap-1 px-1.5")}
      title={items.map((badge) => badge.title ?? badge.label).join(", ")}
    >
      <span className={cn("h-1.5 w-1.5 shrink-0 rounded-full", availabilityDotClassName(first))} aria-hidden="true" />
      <span className="truncate">{first.label}</span>
      {rest.length > 0 && <span className="shrink-0 text-muted-foreground">+{rest.length}</span>}
    </span>
  );
}

function CodeLine({ work }: { work: WorkCardViewModel }) {
  const { t } = useTranslation();
  const codeText = work.code || t("workCard.source");
  return (
    <div className="flex min-h-4 min-w-0 items-center gap-1.5">
      <span
        className="min-w-0 truncate font-mono text-2xs font-medium tracking-wide text-muted-foreground"
        title={codeText}
      >
        {codeText}
      </span>
      <WorkCardAgeRating ageRating={work.ageRating} />
      <span className="ml-auto inline-flex shrink-0">
        <WorkCardIndicators
          hasLyrics={work.hasLyrics === true}
          hasPlaybackHistory={work.hasPlaybackHistory === true && !work.progress}
        />
      </span>
    </div>
  );
}

function CreditLine({
  work,
  onCircleOpen,
  onVoiceOpen,
}: {
  work: WorkCardViewModel;
  onCircleOpen?: () => void;
  onVoiceOpen?: (name: string) => void;
}) {
  const { t } = useTranslation();
  if (work.credits === false) return null;
  const circleLabel = !work.circle || work.circle === "Unknown circle" ? t("workCard.unknownCircle") : work.circle;
  const voices = onVoiceOpen ? (work.voiceActors ?? []) : [];
  const shownVoices = voices.slice(0, 2);
  const hiddenVoiceCount = voices.length - shownVoices.length;
  return (
    <div
      className="min-w-0 truncate text-[0.8125rem] leading-[1.125rem] text-muted-foreground"
      title={[circleLabel, ...voices].join(" · ")}
    >
      {onCircleOpen ? (
        <button
          type="button"
          className="hover:text-primary"
          onClick={(event) => {
            event.stopPropagation();
            onCircleOpen();
          }}
        >
          {circleLabel}
        </button>
      ) : (
        <span>{circleLabel}</span>
      )}
      {shownVoices.length > 0 && (
        <>
          <span className="px-1 opacity-60" aria-hidden="true">
            ·
          </span>
          <MicVocal className="mr-0.5 inline h-3 w-3 align-[-0.125rem]" aria-hidden="true" />
          {shownVoices.map((name, index) => (
            <span key={name}>
              {index > 0 && ", "}
              <button
                type="button"
                className="hover:text-primary"
                onClick={(event) => {
                  event.stopPropagation();
                  onVoiceOpen?.(name);
                }}
              >
                {name}
              </button>
            </span>
          ))}
          {hiddenVoiceCount > 0 && <span className="ml-1 tabular-nums">+{hiddenVoiceCount}</span>}
        </>
      )}
    </div>
  );
}

function MetricLine({
  work,
  hidePrice = false,
  className,
}: {
  work: WorkCardViewModel;
  hidePrice?: boolean;
  className?: string;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const rating = work.rating ?? null;
  const normalizedRating = rating !== null && Number.isFinite(rating) ? Math.min(5, Math.max(0, rating)) : null;
  const ratingCount = work.ratingCount ?? null;
  const sales = work.sales ?? null;
  const price = work.price ?? null;
  const regularPrice = work.regularPrice ?? null;
  const discountedFrom =
    price !== null && price > 0 && regularPrice !== null && regularPrice > price ? regularPrice : null;
  const knownSales = sales !== null && sales >= 0;
  const shownPrice = !hidePrice && price !== null;
  // A work without metadata states no metrics rather than a row of placeholders.
  if (normalizedRating === null && !knownSales && !shownPrice) return null;
  return (
    <div className={cn("flex min-w-0 items-center gap-2 text-xs text-muted-foreground", className)}>
      {normalizedRating !== null && (
        <span
          className="inline-flex shrink-0 items-center gap-0.5"
          title={t("workCard.rating", { value: formatRating(normalizedRating, resolvedLocale) })}
          role="img"
          aria-label={t("workCard.rating", { value: formatRating(normalizedRating, resolvedLocale) })}
        >
          <Star className="h-3 w-3 fill-primary text-primary" aria-hidden="true" />
          <span className="font-semibold tabular-nums text-foreground">
            {formatRating(normalizedRating, resolvedLocale)}
          </span>
          {ratingCount !== null && ratingCount >= 0 && (
            <span className="tabular-nums">({formatCompactCount(ratingCount, resolvedLocale)})</span>
          )}
        </span>
      )}
      {knownSales && (
        <span className="inline-flex min-w-0 shrink items-center gap-1 truncate">
          <span className="truncate">{t("workCard.sales")}</span>
          <span className="font-semibold tabular-nums text-foreground">
            {formatCompactCount(sales, resolvedLocale)}
          </span>
        </span>
      )}
      {shownPrice && (
        <span className="ml-auto inline-flex shrink-0 items-baseline gap-1 tabular-nums">
          <span className={cn("font-semibold", price === 0 ? "text-primary" : "text-foreground")}>
            {price === 0 ? t("workCard.free") : formatPrice(price, work.priceCurrency, resolvedLocale)}
          </span>
          {discountedFrom !== null && (
            <span className="text-2xs font-medium text-primary">
              {formatDiscount(price, discountedFrom, resolvedLocale)}
            </span>
          )}
        </span>
      )}
    </div>
  );
}

function ProgressLine({ work, className }: { work: WorkCardViewModel; className?: string }) {
  const progress = work.progress;
  if (!progress) return null;
  return (
    <div className={cn("flex min-w-0 items-center gap-2 px-2.5 pb-2.5 text-2xs text-muted-foreground", className)}>
      <Headphones className="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
      <span className="min-w-0 flex-1 truncate tabular-nums" title={progress.label}>
        {progress.label}
      </span>
      <span className="shrink-0 font-medium tabular-nums text-foreground">{Math.round(progress.percent)}%</span>
    </div>
  );
}
