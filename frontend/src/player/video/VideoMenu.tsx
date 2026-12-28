import { Check, Loader2 } from "lucide-react";
import { type KeyboardEvent as ReactKeyboardEvent, type ReactNode, useEffect, useId, useRef } from "react";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { cn } from "@/lib/tailwindClassNames";
import { GlyphButton } from "@/player/mediaControls";

export type VideoMenuOption = {
  key: string;
  label: string;
  checked: boolean;
  loading?: boolean;
  /** Shown but not chosen; it stays in the arrow-key order. */
  disabled?: boolean;
  hint?: string;
};

export const videoMenuItemClassName =
  "flex min-h-11 w-full items-start gap-2 rounded px-2 py-2 text-left hover:bg-muted focus:bg-muted focus:outline-none sm:min-h-9";

/** The single-choice items of a player menu; the element around them is the menu. */
export function VideoMenuOptions({
  options,
  onSelect,
}: {
  options: readonly VideoMenuOption[];
  onSelect: (key: string) => void;
}) {
  return options.map((option) => (
    <button
      key={option.key}
      type="button"
      role="menuitemradio"
      aria-checked={option.checked}
      aria-busy={option.loading || undefined}
      aria-disabled={option.disabled || undefined}
      tabIndex={-1}
      className={cn(
        videoMenuItemClassName,
        option.disabled && "cursor-default text-muted-foreground hover:bg-transparent",
      )}
      onClick={() => {
        if (!option.disabled) onSelect(option.key);
      }}
    >
      <span className="mt-0.5 h-4 w-4 shrink-0 text-primary">
        {option.loading ? (
          <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
        ) : (
          option.checked && <Check className="h-4 w-4" />
        )}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block break-words [overflow-wrap:anywhere]">{option.label}</span>
        {option.hint && <span className="block text-xs text-muted-foreground">{option.hint}</span>}
      </span>
    </button>
  ));
}

const itemSelector = '[role^="menuitem"]';

/**
 * A player control that opens a menu, which renders into `container`, the
 * player's own element, so it stays dark and shows in fullscreen. Opening it,
 * or changing `page`, moves focus to the checked item, or else the first one.
 */
export function VideoMenuButton({
  label,
  menuLabel = label,
  trigger,
  className = "h-10 min-w-10 px-1",
  menuClassName = "min-w-32",
  selected = false,
  disabled,
  open,
  onOpenChange,
  container,
  page = "",
  children,
}: {
  label: string;
  /** The open menu's own name, where its pages have different ones. */
  menuLabel?: string;
  trigger: ReactNode;
  className?: string;
  menuClassName?: string;
  selected?: boolean;
  disabled?: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  container: Element | null;
  /** Names the items the menu shows, for a menu with more than one set of them. */
  page?: string;
  children: (close: () => void) => ReactNode;
}) {
  const menuId = useId();
  const buttonRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const frame = window.requestAnimationFrame(() => {
      const items = menuRef.current?.querySelectorAll<HTMLElement>(itemSelector);
      const checked = menuRef.current?.querySelector<HTMLElement>('[role="menuitemradio"][aria-checked="true"]');
      (checked ?? items?.[0])?.focus();
    });
    return () => window.cancelAnimationFrame(frame);
  }, [open, page]);

  const close = () => {
    onOpenChange(false);
    buttonRef.current?.focus();
  };

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close();
      return;
    }
    if (event.key === "Tab") {
      close();
      return;
    }
    if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
    const items = Array.from(menuRef.current?.querySelectorAll<HTMLElement>(itemSelector) ?? []);
    if (items.length === 0) return;
    event.preventDefault();
    const current = items.indexOf(document.activeElement as HTMLElement);
    const next =
      event.key === "Home"
        ? 0
        : event.key === "End"
          ? items.length - 1
          : event.key === "ArrowDown"
            ? (current + 1) % items.length
            : (current - 1 + items.length) % items.length;
    items[next]?.focus();
  };

  return (
    <>
      <GlyphButton
        ref={buttonRef}
        className={className}
        aria-label={label}
        title={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        selected={selected}
        disabled={disabled}
        onClick={() => onOpenChange(!open)}
      >
        {trigger}
      </GlyphButton>
      <AnchoredPopover
        open={open}
        anchorRef={buttonRef}
        onOpenChange={(next) => {
          // The popover closes on Escape before the menu sees the key, so focus returns here.
          if (!next && menuRef.current?.contains(document.activeElement)) buttonRef.current?.focus();
          onOpenChange(next);
        }}
        container={container}
        floatingLayer
        className={cn("w-max max-w-[min(20rem,calc(100vw-1.5rem))] p-1 text-sm", menuClassName)}
        zIndex={70}
      >
        <div id={menuId} ref={menuRef} role="menu" aria-label={menuLabel} onKeyDown={handleKeyDown}>
          {children(close)}
        </div>
      </AnchoredPopover>
    </>
  );
}
