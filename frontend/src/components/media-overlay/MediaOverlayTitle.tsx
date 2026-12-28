import { useState, type ReactNode } from "react";

import { cn } from "@/lib/tailwindClassNames";

/**
 * The title of a full-screen media overlay, with a muted line under it such as
 * the item's place in its list. A long title shows on one line, or on up to
 * two where the layout has room for them; selecting it shows the whole title
 * on as many lines as it needs, for the items stepped to after it too, and
 * selecting it again folds it back.
 */
export function MediaOverlayTitle({ title, detail, lines = 1 }: { title: string; detail?: ReactNode; lines?: 1 | 2 }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="min-w-0 flex-1">
      <h2 className={cn("font-medium sm:text-base", lines === 1 ? "text-sm" : "text-base leading-snug")}>
        <button
          type="button"
          aria-expanded={expanded}
          className={cn(
            "w-full rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring",
            expanded || lines === 2 ? "whitespace-normal break-words [overflow-wrap:anywhere]" : "truncate",
            !expanded && lines === 2 ? "line-clamp-2" : "block",
          )}
          onClick={() => setExpanded((value) => !value)}
        >
          {title}
        </button>
      </h2>
      {detail && <p className="text-xs tabular-nums text-muted-foreground">{detail}</p>}
    </div>
  );
}
