import { useState, type ReactNode } from "react";

import { cn } from "@/lib/tailwindClassNames";

/**
 * The title of a full-screen media overlay's header, with a muted line under
 * it such as the item's place in its list. A long title shows on one line;
 * selecting it shows the whole title on as many lines as it needs, for the
 * items stepped to after it too, and selecting it again folds it back.
 */
export function MediaOverlayTitle({ title, detail }: { title: string; detail?: ReactNode }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="min-w-0 flex-1">
      <h2 className="text-sm font-medium sm:text-base">
        <button
          type="button"
          aria-expanded={expanded}
          className={cn(
            "block w-full rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring",
            expanded ? "whitespace-normal break-words [overflow-wrap:anywhere]" : "truncate",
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
