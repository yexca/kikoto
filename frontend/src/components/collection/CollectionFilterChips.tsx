import { useLayoutEffect, useRef } from "react";

import type { CollectionFilterOption } from "@/components/collection/CollectionFilterPicker";
import { cn } from "@/lib/tailwindClassNames";

/**
 * One-tap filter for a collection with a handful of fixed views. The pressed
 * chip names the active view without opening a menu. The chips wrap; `quiet`
 * chips, for a frameless phone toolbar, are text on one row that scrolls
 * sideways, keeps the pressed one in view, fades at its end, and fills the
 * pressed one alone.
 */
export function CollectionFilterChips<Value extends string>({
  label,
  value,
  options,
  onChange,
  quiet = false,
  className,
}: {
  label: string;
  value: Value;
  options: readonly CollectionFilterOption<Value>[];
  onChange: (value: Value) => void;
  quiet?: boolean;
  className?: string;
}) {
  const rowRef = useRef<HTMLDivElement | null>(null);

  // The pressed chip names the view, so it may not hide past the row's edge.
  useLayoutEffect(() => {
    const row = rowRef.current;
    const chip = row?.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (!quiet || !row || !chip) return;
    const reveal = () => {
      const { paddingLeft, paddingRight } = getComputedStyle(row);
      const rowBox = row.getBoundingClientRect();
      const chipBox = chip.getBoundingClientRect();
      const before = rowBox.left + parseFloat(paddingLeft) - chipBox.left;
      const after = chipBox.right - (rowBox.right - parseFloat(paddingRight));
      if (before > 0) row.scrollLeft -= Math.ceil(before);
      else if (after > 0) row.scrollLeft += Math.ceil(after);
    };
    reveal();
    if (typeof ResizeObserver !== "function") return;
    // The row narrows when a count beside it loads or a search moves the page name there.
    const observer = new ResizeObserver(reveal);
    observer.observe(row);
    return () => observer.disconnect();
  }, [quiet, value]);

  return (
    <div
      ref={rowRef}
      role="group"
      aria-label={label}
      className={cn(
        "flex",
        quiet
          ? "scrollbar-hidden overflow-x-auto overflow-y-hidden pr-5 [mask-image:linear-gradient(to_right,#000_calc(100%-1.25rem),transparent)]"
          : "flex-wrap gap-1.5",
        className,
      )}
    >
      {options.map((option) => {
        const active = option.value === value;
        if (quiet) {
          return (
            <button
              key={option.value}
              type="button"
              // The button is taller than the pill it draws, for a comfortable touch target.
              className="group inline-flex h-10 shrink-0 items-center whitespace-nowrap text-sm font-medium focus-visible:outline-none"
              aria-pressed={active}
              onClick={() => onChange(option.value)}
            >
              <span
                className={cn(
                  "inline-flex h-8 items-center rounded-[var(--badge-radius)] px-2.5 transition-colors group-focus-visible:ring-2 group-focus-visible:ring-inset group-focus-visible:ring-ring",
                  active ? "bg-primary/10 text-primary" : "text-muted-foreground group-active:bg-muted",
                )}
              >
                {option.label}
              </span>
            </button>
          );
        }
        return (
          <button
            key={option.value}
            type="button"
            className={cn(
              "inline-flex h-8 shrink-0 items-center whitespace-nowrap rounded-[var(--badge-radius)] border px-3 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:bg-muted",
              active
                ? "border-primary/30 bg-primary/10 text-primary"
                : "border-border bg-card text-muted-foreground hover:text-foreground",
            )}
            aria-pressed={active}
            onClick={() => onChange(option.value)}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}
