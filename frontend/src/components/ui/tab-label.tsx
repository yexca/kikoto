import { cn } from "@/lib/tailwindClassNames";

/**
 * A tab's name, as wide as its heavier selected weight whether selected or
 * not, so selecting a tab never moves the tabs beside it. The hidden copy is
 * generated content, so it adds no text to the page or to the tab's name.
 */
export function TabLabel({ label, className }: { label: string; className?: string }) {
  return (
    <span
      data-label={label}
      className={cn(
        "inline-flex flex-col items-center after:invisible after:h-0 after:select-none after:overflow-hidden after:font-medium after:content-[attr(data-label)]",
        className,
      )}
    >
      {label}
    </span>
  );
}
