import { ChevronDown } from "lucide-react";
import type { ComponentProps, ReactNode } from "react";

import { cn } from "@/lib/tailwindClassNames";

/** In the app header as the page's title, or leading the toolbar while a search holds the header. */
export type PhoneTitleMenuPlacement = "header" | "toolbar";

/** The width a title menu's wrapper may take; its name truncates past that. */
export function phoneTitleMenuClassName(placement: PhoneTitleMenuPlacement) {
  return cn("relative", placement === "header" ? "min-w-0 max-w-48" : "max-w-24 shrink-0");
}

/** The phone title of a browse page that names what is open, such as a source or a list, and opens the menu of others. */
export function PhoneTitleMenuButton({
  placement,
  open,
  children,
  ...props
}: Omit<ComponentProps<"button">, "className" | "type"> & {
  placement: PhoneTitleMenuPlacement;
  open: boolean;
  children: ReactNode;
}) {
  return (
    <button
      {...props}
      type="button"
      className={cn(
        "touch-target inline-flex h-10 max-w-full min-w-0 items-center gap-1 rounded-[var(--control-radius)] pl-2 pr-1.5 text-foreground transition-colors hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring aria-expanded:bg-muted [&>svg]:shrink-0",
        placement === "header" ? "text-xl font-semibold [font-family:var(--font-heading)]" : "text-sm font-medium",
      )}
      aria-haspopup="menu"
      aria-expanded={open}
    >
      <span className="min-w-0 truncate">{children}</span>
      <ChevronDown
        className={cn("text-muted-foreground", placement === "header" ? "h-4 w-4" : "h-3.5 w-3.5")}
        aria-hidden="true"
      />
    </button>
  );
}
