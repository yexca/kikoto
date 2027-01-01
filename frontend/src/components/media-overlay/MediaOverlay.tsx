import { useEffect, useRef, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react";

import { lockPageScroll } from "@/components/ui/pageScrollLock";
import { cn } from "@/lib/tailwindClassNames";

/**
 * A full-screen dark layer for a video player or photo viewer. It is a modal
 * dialog, so Escape (once no dialog is open over it) and the native back gesture close it, the page
 * behind it does not scroll, and focus returns to the tile that opened it.
 * The stage stays dark in every theme, so its controls use the dark tokens.
 * A player that still has something to finish can move `away`: it slides off
 * the screen and is no dialog any more, so the page behind it is free again.
 */
export function MediaOverlay({
  label,
  onClose,
  onKeyDown,
  away = false,
  offset = 0,
  enter = "fade",
  children,
}: {
  label: string;
  onClose: () => void;
  onKeyDown?: (event: ReactKeyboardEvent<HTMLDivElement>) => void;
  away?: boolean;
  /** How far a drag has pulled the layer down, in pixels. */
  offset?: number;
  enter?: "fade" | "rise";
  children: ReactNode;
}) {
  const panel = useRef<HTMLDivElement | null>(null);
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  });

  useEffect(() => {
    if (away) return;
    return lockPageScroll(document.documentElement, window.innerWidth);
  }, [away]);

  // The page keeps the gutter of a classic scrollbar, which the overlay cannot cover; the stylesheet darkens it.
  useEffect(() => {
    if (away) return;
    const root = document.documentElement;
    root.dataset.mediaOverlay = "";
    return () => {
      delete root.dataset.mediaOverlay;
    };
  }, [away]);

  useEffect(() => {
    if (away) return;
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    panel.current?.focus({ preventScroll: true });
    return () => {
      if (previous?.isConnected) previous.focus({ preventScroll: true });
    };
  }, [away]);

  useEffect(() => {
    if (away) return;
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      // A fullscreen video leaves fullscreen first; the browser handles that Escape.
      if (document.fullscreenElement) return;
      // A dialog opened over the overlay, such as a delete review, closes first.
      const modals = document.querySelectorAll("[aria-modal='true']");
      if (modals[modals.length - 1] !== panel.current) return;
      event.preventDefault();
      onCloseRef.current();
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [away]);

  return (
    <div
      ref={panel}
      role={away ? undefined : "dialog"}
      aria-modal={away ? undefined : "true"}
      aria-label={away ? undefined : label}
      inert={away}
      tabIndex={-1}
      onKeyDown={onKeyDown}
      className={cn(
        "dark fixed inset-0 z-overlay flex flex-col bg-black pb-[var(--safe-area-bottom)] pl-[var(--safe-area-left)] pr-[var(--safe-area-right)] pt-[var(--safe-area-top)] text-foreground outline-none duration-150 animate-in",
        enter === "rise" ? "slide-in-from-bottom" : "fade-in-0",
        offset === 0 && "transition-transform ease-out motion-reduce:transition-none",
      )}
      style={
        away ? { transform: "translateY(100%)" } : offset > 0 ? { transform: `translateY(${offset}px)` } : undefined
      }
    >
      {children}
    </div>
  );
}
