import { AudioLines, Cloud, CloudOff, Database, GitBranchPlus, HardDrive, ListMusic, Star } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Checkbox } from "@/components/ui/checkbox";
import { useLocale } from "@/i18n/LocaleProvider";
import { assetURL } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { coverChipClassName } from "./coverChip";
import { DownloadedCoverBadge } from "./DownloadedCoverBadge";
import { formatDiscount, formatPrice } from "./workCardFormat";
import type { CoverSourceBadgeStyle, WorkCardBadge } from "./workCardModel";

export function WorkCardMedia({
  coverUrl,
  code,
  regularPrice,
  price,
  priceCurrency,
  sourceBadges = [],
  sourceBadgeStyle = "label",
  selection,
  recommended = false,
  recommendationHighlighted = true,
  recommendationScore,
  recommendationRevealDelay,
  onRecommendationOpen,
  coverMark,
}: {
  coverUrl?: string;
  code: string;
  regularPrice: number | null;
  price: number | null;
  priceCurrency?: string;
  sourceBadges?: WorkCardBadge[];
  sourceBadgeStyle?: CoverSourceBadgeStyle;
  selection?: ReactNode;
  recommended?: boolean;
  recommendationHighlighted?: boolean;
  recommendationScore?: number;
  recommendationRevealDelay?: number;
  onRecommendationOpen?: () => void;
  coverMark?: string;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const codeText = code || t("workCard.source");
  const discountedFrom =
    price !== null && price > 0 && regularPrice !== null && regularPrice > price ? regularPrice : null;
  const recommendationContent = (
    <>
      <Star
        className={cn("h-3.5 w-3.5", recommendationHighlighted ? "fill-primary text-primary" : "text-muted-foreground")}
        aria-hidden="true"
      />
      {Number.isFinite(recommendationScore) && <span>{recommendationScore}</span>}
    </>
  );
  return (
    <div className="p-1.5 pb-0 @max-[12.5rem]/work-card:p-1 @max-[12.5rem]/work-card:pb-0">
      <div className="relative aspect-[4/3] overflow-hidden rounded-[calc(var(--radius)-4px)] bg-muted after:pointer-events-none after:absolute after:inset-0 after:rounded-[inherit] after:ring-1 after:ring-inset after:ring-foreground/5">
        {coverUrl ? (
          <img
            src={assetURL(coverUrl)}
            alt=""
            className="h-full w-full object-contain transition-transform duration-300 ease-out group-hover:scale-[1.03] motion-reduce:group-hover:scale-100"
            loading="lazy"
            decoding="async"
          />
        ) : (
          <div className="flex h-full flex-col items-center justify-center gap-2 bg-secondary text-secondary-foreground">
            <AudioLines className="h-8 w-8 opacity-50" aria-hidden="true" />
            <span className="max-w-full truncate px-3 font-mono text-xs opacity-70">{codeText}</span>
          </div>
        )}
        {recommended &&
          (onRecommendationOpen ? (
            <button
              type="button"
              className={cn(
                coverChipClassName,
                "absolute left-1.5 top-1.5 h-7 tabular-nums hover:bg-background",
                !recommendationHighlighted && "font-medium text-muted-foreground",
              )}
              title={t("workCard.explainRecommendationScore")}
              aria-label={`${t("workCard.explainRecommendationScore")} ${recommendationScore ?? 0}`}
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
                coverChipClassName,
                "absolute left-1.5 top-1.5 h-7 tabular-nums",
                !recommendationHighlighted && "font-medium text-muted-foreground",
                recommendationRevealDelay !== undefined && "recommendation-reveal",
              )}
              style={
                recommendationRevealDelay === undefined
                  ? undefined
                  : { animationDelay: `${recommendationRevealDelay}ms` }
              }
              title={t("workCard.recommendedForYou")}
              aria-label={t("workCard.recommendedForYou")}
            >
              {recommendationContent}
            </div>
          ))}
        {coverMark && !recommended && (
          <span
            className={cn(coverChipClassName, "absolute left-1.5 top-1.5 bg-primary text-primary-foreground ring-0")}
          >
            {coverMark}
          </span>
        )}
        {selection ?? <DownloadedCoverBadge code={code} className="absolute right-1.5 top-1.5" />}
        <div className="absolute inset-x-1.5 bottom-1.5 flex items-end gap-1.5">
          <CoverAvailability badges={sourceBadges} style={sourceBadgeStyle} />
          {price !== null && (
            <span
              className={cn(coverChipClassName, "ml-auto shrink-0 tabular-nums")}
              title={
                discountedFrom !== null
                  ? t("workCard.regularPrice", {
                      price: formatPrice(discountedFrom, priceCurrency, resolvedLocale),
                    })
                  : undefined
              }
            >
              {price === 0 ? t("workCard.free") : formatPrice(price, priceCurrency, resolvedLocale)}
              {discountedFrom !== null && (
                <span className="font-medium text-primary">
                  {formatDiscount(price, discountedFrom, resolvedLocale)}
                </span>
              )}
            </span>
          )}
        </div>
      </div>
    </div>
  );
}

// File availability rides on the cover so it reads at a glance without a
// dedicated row. Only availability badges get a status dot; other badges a
// view model adds (catalog state, for example) stay neutral. A regular card
// shows two badges; a narrow card shows only the first so its label stays
// readable beside the price, and counts the rest.
// The marks come from useCoverSourceMarks, which adds the unavailable warning.
function CoverAvailability({ badges: items, style }: { badges: WorkCardBadge[]; style: CoverSourceBadgeStyle }) {
  if (items.length === 0) return <div className="min-w-0 flex-1" />;
  if (style === "icon") return <CoverAvailabilityIcons badges={items} />;
  const visible = items.slice(0, 2);
  const hidden = items.slice(2);
  const narrowHidden = items.slice(1);
  const overflowChipClassName = cn(coverChipClassName, "shrink-0 font-medium");
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1">
      {visible.map((badge, index) => (
        <span
          key={badge.key ?? `${badge.label}:${badge.variant ?? "secondary"}`}
          className={cn(coverChipClassName, "min-w-0 font-medium", index > 0 && "@max-[12.5rem]/work-card:hidden")}
          title={badge.title ?? badge.label}
        >
          <span
            className={cn("h-1.5 w-1.5 shrink-0 rounded-full", availabilityDotClassName(badge))}
            aria-hidden="true"
          />
          <span className="truncate">{badge.label}</span>
        </span>
      ))}
      {hidden.length > 0 && (
        <span
          className={cn(overflowChipClassName, "@max-[12.5rem]/work-card:hidden")}
          title={hidden.map((badge) => badge.label).join(", ")}
        >
          +{hidden.length}
        </span>
      )}
      {narrowHidden.length > 0 && (
        <span
          className={cn(overflowChipClassName, "hidden @max-[12.5rem]/work-card:inline-flex")}
          title={narrowHidden.map((badge) => badge.label).join(", ")}
        >
          +{narrowHidden.length}
        </span>
      )}
    </div>
  );
}

// A shown mark already means the source holds the work, so icon marks drop the
// dot and tint only a warning.
function CoverAvailabilityIcons({ badges }: { badges: WorkCardBadge[] }) {
  const visible = badges.slice(0, 3);
  const hidden = badges.slice(3);
  const narrowHidden = badges.slice(2);
  const overflowChipClassName = cn(coverChipClassName, "shrink-0 font-medium");
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1">
      {visible.map((badge, index) => {
        const Icon = coverSourceIcon(badge);
        return (
          <span
            key={badge.key ?? `${badge.label}:${badge.variant ?? "secondary"}`}
            role="img"
            aria-label={badge.title && badge.title !== badge.label ? `${badge.label} (${badge.title})` : badge.label}
            title={badge.title && badge.title !== badge.label ? `${badge.label} · ${badge.title}` : badge.label}
            className={cn(
              coverChipClassName,
              "w-6 shrink-0 justify-center px-0",
              badge.variant === "warning" && "text-warning-foreground",
              index > 1 && "@max-[12.5rem]/work-card:hidden",
            )}
          >
            <Icon className="h-3.5 w-3.5" aria-hidden="true" />
          </span>
        );
      })}
      {hidden.length > 0 && (
        <span
          className={cn(overflowChipClassName, "@max-[12.5rem]/work-card:hidden")}
          title={hidden.map((badge) => badge.label).join(", ")}
        >
          +{hidden.length}
        </span>
      )}
      {narrowHidden.length > 0 && (
        <span
          className={cn(overflowChipClassName, "hidden @max-[12.5rem]/work-card:inline-flex")}
          title={narrowHidden.map((badge) => badge.label).join(", ")}
        >
          +{narrowHidden.length}
        </span>
      )}
    </div>
  );
}

export function coverSourceIcon(badge: WorkCardBadge) {
  const key = badge.key ?? "";
  if (key.startsWith("source:local")) return HardDrive;
  if (key.startsWith("source:tracked")) return GitBranchPlus;
  if (key.startsWith("source:cache")) return Database;
  if (badge.variant === "warning" || /^source:(?:missing|no-source|unavailable)/u.test(key)) return CloudOff;
  return key.startsWith("source:listed") ? ListMusic : Cloud;
}

export function availabilityDotClassName(badge: WorkCardBadge) {
  if (badge.variant === "warning") return "bg-warning";
  if (badge.key?.startsWith("source:") && !badge.key.startsWith("source:listed")) return "bg-success";
  return "bg-muted-foreground";
}

export function WorkCardSelection({
  checked,
  disabled,
  onChange,
}: {
  checked: boolean;
  disabled?: boolean;
  onChange: (checked: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <div
      className={cn(
        "absolute right-0.5 top-0.5 z-10 grid h-11 w-11 place-items-center bg-transparent",
        disabled ? "cursor-default" : "cursor-pointer",
      )}
      onClick={(event) => {
        event.stopPropagation();
        if (!disabled) onChange(!checked);
      }}
    >
      <Checkbox
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
        onClick={(event) => event.stopPropagation()}
        className="shadow-sm"
        aria-label={t("workCard.selectWork")}
      />
    </div>
  );
}
