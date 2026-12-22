import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { startLoad } from "@/lib/effectScope";
import { cn } from "@/lib/tailwindClassNames";
import { isMobileViewport } from "./mobileViewport";
import { visibleBadgeCountForRows } from "./tagLayout";
import type { WorkCardBadge } from "./workCardModel";

// Chips stay tappable at their regular size in the overflow popover, which
// renders outside the card; only chips inside a narrow card shrink.
const tagChipClassName =
  "inline-block h-6 max-w-full truncate rounded-[var(--badge-radius)] bg-muted px-2 align-top text-xs leading-6 text-muted-foreground transition-colors @max-[12.5rem]/work-card:h-5 @max-[12.5rem]/work-card:px-1.5 @max-[12.5rem]/work-card:text-2xs @max-[12.5rem]/work-card:leading-5";

const personalTagChipClassName = "bg-primary/10 text-primary ring-1 ring-inset ring-primary/20";

const tagButtonClassName =
  "flex max-w-full rounded-[var(--badge-radius)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

const tagRowClassName = "flex min-w-0 flex-wrap gap-1.5 @max-[12.5rem]/work-card:gap-1";

type WorkCardTagItem = { badge: WorkCardBadge; personal: boolean };

function tagItemKey({ badge, personal }: WorkCardTagItem) {
  return `${personal ? "personal" : "dlsite"}:${badge.key ?? `${badge.label}:${badge.variant ?? "secondary"}`}`;
}

/**
 * DLsite tags get a measured number of rows and an overflow popover. A regular
 * card gives them two rows and lists every personal tag in its own row below.
 * A narrow card folds both into one row, personal tags first, so the user's own
 * tags stay visible without adding height. The row count comes from the card's
 * container query (`--work-card-tag-rows`), so CSS owns the breakpoint. A
 * layout that always wants the folded row passes `singleRow`.
 */
export function WorkCardTags({
  dlsiteTags,
  userTags,
  emptyLabel,
  singleRow = false,
  onTagOpen,
}: {
  dlsiteTags: WorkCardBadge[];
  userTags: WorkCardBadge[];
  emptyLabel: string;
  singleRow?: boolean;
  onTagOpen?: (label: string) => void;
}) {
  const { t } = useTranslation();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const measurementRef = useRef<HTMLDivElement | null>(null);
  const overflowRef = useRef<HTMLButtonElement | null>(null);
  const [layout, setLayout] = useState({ rows: 2, visibleCount: dlsiteTags.length });
  const [open, setOpen] = useState(false);
  const personalItems = userTags.map((badge) => ({ badge, personal: true }));
  const dlsiteItems = dlsiteTags.map((badge) => ({ badge, personal: false }));
  const folded = layout.rows < 2;
  const listItems = folded ? [...personalItems, ...dlsiteItems] : dlsiteItems;
  const separateItems = folded ? [] : personalItems;
  // Card view models rebuild badge arrays on every parent render; re-measure only
  // when the rendered badge content changes.
  const badgeLayoutKey = JSON.stringify(
    [...personalItems, ...dlsiteItems].map(({ badge, personal }) => [personal, badge.key, badge.label, badge.variant]),
  );

  const measure = useCallback(() => {
    const container = containerRef.current;
    const measurement = measurementRef.current;
    const containerWidth = container?.clientWidth ?? 0;
    if (!container || !measurement || containerWidth <= 0) return;
    const rows = Number.parseInt(getComputedStyle(container).getPropertyValue("--work-card-tag-rows"), 10) || 2;
    const gap = Number.parseFloat(getComputedStyle(measurement).columnGap) || 0;
    const widths = Array.from(measurement.querySelectorAll<HTMLElement>("[data-measured-badge]"))
      .filter((element) => rows < 2 || element.dataset.measuredBadge !== "personal")
      .map((element) => element.getBoundingClientRect().width);
    const overflowWidth =
      measurement.querySelector<HTMLElement>("[data-measured-overflow]")?.getBoundingClientRect().width ?? 0;
    const visibleCount = visibleBadgeCountForRows(widths, containerWidth, overflowWidth, rows, gap);
    setLayout((current) =>
      current.rows === rows && current.visibleCount === visibleCount ? current : { rows, visibleCount },
    );
  }, []);

  // badgeLayoutKey is the re-measure trigger; measure itself reads only the DOM.
  useLayoutEffect(() => {
    measure();
    const container = containerRef.current;
    const observer = typeof ResizeObserver === "undefined" || !container ? null : new ResizeObserver(measure);
    if (observer && container) observer.observe(container);
    window.addEventListener("resize", measure);
    const fontsReady = document.fonts?.ready;
    const cancelFontsMeasure = fontsReady ? startLoad(() => fontsReady, { onSuccess: measure }) : undefined;
    return () => {
      cancelFontsMeasure?.();
      observer?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [badgeLayoutKey, measure]);

  const safeVisibleCount = Math.min(layout.visibleCount, listItems.length);
  const visibleItems = listItems.slice(0, safeVisibleCount);
  const hiddenItems = listItems.slice(safeVisibleCount);
  const hasHiddenItems = hiddenItems.length > 0;

  useEffect(() => {
    if (!hasHiddenItems) setOpen(false);
  }, [hasHiddenItems]);

  const renderBadge = (item: WorkCardTagItem, onSelected?: () => void) => (
    <CardBadge
      key={tagItemKey(item)}
      badge={item.badge}
      personal={item.personal}
      // Personal tags carry their own search; the DLsite tag search must not apply to them.
      onBadgeClick={item.personal ? undefined : onTagOpen}
      onSelected={onSelected}
    />
  );

  return (
    <>
      <div
        ref={containerRef}
        className={cn(
          "relative min-h-6 min-w-0 @max-[12.5rem]/work-card:min-h-5",
          singleRow
            ? "[--work-card-tag-rows:1]"
            : "[--work-card-tag-rows:2] @max-[12.5rem]/work-card:[--work-card-tag-rows:1]",
        )}
        data-testid="work-card-tags"
      >
        {listItems.length === 0 ? (
          <div className="flex min-h-6 items-center @max-[12.5rem]/work-card:min-h-5">
            <span className="text-xs text-muted-foreground/70 @max-[12.5rem]/work-card:text-2xs">{emptyLabel}</span>
          </div>
        ) : (
          <div className={tagRowClassName}>
            {visibleItems.map((item) => renderBadge(item))}
            {hasHiddenItems && (
              <button
                ref={overflowRef}
                type="button"
                className={tagButtonClassName}
                aria-label={t("workCard.showMoreTags", { count: hiddenItems.length })}
                aria-expanded={open}
                onClick={(event) => {
                  event.stopPropagation();
                  setOpen((current) => !current);
                }}
              >
                <span className={cn(tagChipClassName, tagOverflowClassName)}>+{hiddenItems.length}</span>
              </button>
            )}
          </div>
        )}
        {/* Only widths are measured. A zero-height, clipped column keeps the stacked tags from
            extending the page's scroll height below the last row of cards. */}
        <div
          ref={measurementRef}
          className={cn(
            tagRowClassName,
            "pointer-events-none invisible absolute inset-x-0 top-0 -z-10 h-0 flex-col flex-nowrap items-start overflow-hidden",
          )}
          aria-hidden="true"
        >
          {[...personalItems, ...dlsiteItems].map((item) => (
            <span
              key={tagItemKey(item)}
              data-measured-badge={item.personal ? "personal" : "dlsite"}
              className={tagChipClassName}
            >
              {item.badge.label}
            </span>
          ))}
          <span data-measured-overflow className={cn(tagChipClassName, tagOverflowClassName)}>
            +{personalItems.length + dlsiteItems.length}
          </span>
        </div>
        <AnchoredPopover
          open={open}
          anchorRef={overflowRef}
          onOpenChange={setOpen}
          bottomCollisionPadding={isMobileViewport() ? 168 : 12}
          className="w-[min(20rem,calc(100vw-1.5rem))] p-2"
        >
          <div className="flex flex-wrap gap-1.5">
            {hiddenItems.map((item) => renderBadge(item, () => setOpen(false)))}
          </div>
        </AnchoredPopover>
      </div>
      {separateItems.length > 0 && (
        <div className="flex min-h-6 flex-wrap gap-1.5">{separateItems.map((item) => renderBadge(item))}</div>
      )}
    </>
  );
}

const tagOverflowClassName =
  "bg-transparent font-medium text-foreground ring-1 ring-inset ring-border hover:text-primary";

function CardBadge({
  badge,
  personal = false,
  onBadgeClick,
  onSelected,
}: {
  badge: WorkCardBadge;
  personal?: boolean;
  onBadgeClick?: (label: string) => void;
  onSelected?: () => void;
}) {
  const clickable = Boolean(badge.onClick || onBadgeClick);
  const chip = (
    <span
      className={cn(
        tagChipClassName,
        personal && personalTagChipClassName,
        badge.variant === "warning" && "bg-warning-surface text-warning-foreground",
        clickable && (personal ? "hover:bg-primary/15" : "hover:bg-primary/10 hover:text-primary"),
      )}
      title={badge.title}
    >
      {badge.label}
    </span>
  );
  return clickable ? (
    <button
      type="button"
      className={tagButtonClassName}
      onClick={(event) => {
        event.stopPropagation();
        (badge.onClick ?? (() => onBadgeClick?.(badge.label)))();
        onSelected?.();
      }}
    >
      {chip}
    </button>
  ) : (
    <span className="flex max-w-full">{chip}</span>
  );
}
