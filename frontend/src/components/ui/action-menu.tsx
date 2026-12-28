import { MoreHorizontal } from "lucide-react";
import { Fragment, useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { flushSync } from "react-dom";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Button } from "@/components/ui/button";
import { MobileSheet } from "@/components/ui/mobile-sheet";
import { cn } from "@/lib/tailwindClassNames";

export type ActionMenuItem = {
  key: string;
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  /** A second line, such as why the item is unavailable. */
  hint?: string;
  /** An item that deletes, shown in the error color. */
  destructive?: boolean;
  onSelect: () => void;
};

/** What a menu acts on, named at the top of the phone sheet, its title on up to three lines. */
export type ActionMenuSubject = {
  title: string;
  /** A second line, such as a file's length and size. */
  detail?: string;
  /** A small picture before the title, such as a thumbnail. */
  media?: ReactNode;
};

/**
 * An overflow menu for secondary actions behind a "more" button: a popover,
 * or with `sheet` a bottom sheet for a phone layout, where `subject` names
 * what the actions apply to.
 */
export function ActionMenu({
  label,
  buttonLabel,
  items,
  triggerClassName = "h-[var(--control-icon-size)] w-[var(--control-icon-size)] lg:h-[var(--control-height-sm)] lg:w-auto lg:gap-2 lg:px-[var(--control-padding-sm-x)] lg:text-xs",
  buttonLabelClassName = "hidden lg:inline",
  align = "start",
  keepWhenEmpty = false,
  toolbar = false,
  quiet = false,
  sheet = false,
  subject,
  container,
}: {
  label: string;
  /** Visible on wide layouts; phones show the icon only. */
  buttonLabel: string;
  items: ActionMenuItem[];
  triggerClassName?: string;
  buttonLabelClassName?: string;
  /** Which edge of the button the menu lines up with. */
  align?: "start" | "end";
  /** Shows a disabled button without items instead of nothing, so a toolbar keeps its layout. */
  keepWhenEmpty?: boolean;
  /** Matches the page toolbar's icon buttons instead of the outlined action button. */
  toolbar?: boolean;
  /** A borderless trigger for a row or tile that carries its own actions. */
  quiet?: boolean;
  /** Opens as a bottom sheet instead of a popover; callers pass their phone layout. */
  sheet?: boolean;
  subject?: ActionMenuSubject;
  /** The element the menu renders into, for one opened inside a fullscreen or always dark surface. */
  container?: Element | null;
}) {
  const [open, setOpen] = useState(false);
  const menuId = useId();
  const anchorRef = useRef<HTMLDivElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    // A sheet renders its items a frame or two after opening, so focus waits for them.
    let frame = 0;
    let tries = 0;
    const focusFirstItem = () => {
      const item = menuRef.current?.querySelector<HTMLElement>('[role="menuitem"]:not(:disabled)');
      if (item) item.focus();
      else if (tries++ < 10) frame = window.requestAnimationFrame(focusFirstItem);
    };
    frame = window.requestAnimationFrame(focusFirstItem);
    return () => window.cancelAnimationFrame(frame);
  }, [open]);

  useEffect(() => {
    if (!open || !sheet) return;
    // Until focus is in the sheet, Escape would reach a dialog beneath it and close that instead.
    const dismissBeforeFocus = (event: globalThis.KeyboardEvent) => {
      if (event.key !== "Escape" || menuRef.current?.contains(document.activeElement)) return;
      event.preventDefault();
      event.stopPropagation();
      setOpen(false);
    };
    window.addEventListener("keydown", dismissBeforeFocus, true);
    return () => window.removeEventListener("keydown", dismissBeforeFocus, true);
  }, [open, sheet]);

  if (items.length === 0 && !keepWhenEmpty) return null;

  const close = (restoreFocus: boolean) => {
    setOpen(false);
    if (restoreFocus) buttonRef.current?.focus();
  };
  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close(true);
      return;
    }
    if (event.key === "Tab") {
      close(true);
      return;
    }
    if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
    const menuItems = Array.from(
      menuRef.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not(:disabled)') ?? [],
    );
    if (menuItems.length === 0) return;
    event.preventDefault();
    const current = menuItems.indexOf(document.activeElement as HTMLElement);
    const next =
      event.key === "Home"
        ? 0
        : event.key === "End"
          ? menuItems.length - 1
          : event.key === "ArrowDown"
            ? (current + 1) % menuItems.length
            : (current - 1 + menuItems.length) % menuItems.length;
    menuItems[next]?.focus();
  };

  const menuItems = (
    <div id={menuId} ref={menuRef} role="menu" aria-label={label} onKeyDown={handleKeyDown}>
      {items.map((item, index) => (
        <Fragment key={item.key}>
          {/* A destructive item after others stands apart, so it is not tapped by accident. */}
          {item.destructive && index > 0 && !items[index - 1].destructive && (
            <div role="separator" className={cn("my-1 h-px bg-border", sheet ? "mx-4" : "mx-2")} />
          )}
          <button
            type="button"
            role="menuitem"
            tabIndex={-1}
            disabled={item.disabled}
            className={cn(
              // The first item takes focus on open; only keyboard focus highlights it, so a click does not.
              "flex w-full items-start text-left hover:bg-muted focus:outline-none focus-visible:bg-muted disabled:cursor-not-allowed disabled:hover:bg-transparent",
              sheet ? "min-h-12 gap-3.5 px-5 py-3 text-base" : "min-h-11 gap-2 rounded px-2 py-2 sm:min-h-9",
              item.disabled && "text-muted-foreground",
              item.destructive &&
                !item.disabled &&
                "text-error-foreground hover:bg-error-surface focus-visible:bg-error-surface",
            )}
            onClick={() => {
              // Items often navigate or open a dialog, which defers this
              // page's updates; close first so the menu does not linger.
              flushSync(() => setOpen(false));
              // The item is gone; a dialog it opens takes focus from here and gives it back.
              buttonRef.current?.focus({ preventScroll: true });
              item.onSelect();
            }}
          >
            <span
              className={cn(
                "shrink-0",
                sheet ? "mt-px [&>svg]:h-5 [&>svg]:w-5" : "mt-0.5",
                item.destructive && !item.disabled ? "" : "text-muted-foreground",
              )}
            >
              {item.icon}
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate">{item.label}</span>
              {item.hint && (
                <span className={cn("block text-muted-foreground", sheet ? "text-sm" : "text-xs")}>{item.hint}</span>
              )}
            </span>
          </button>
        </Fragment>
      ))}
    </div>
  );

  return (
    <div className="relative shrink-0" ref={anchorRef}>
      <Button
        ref={buttonRef}
        variant={toolbar ? "toolbar" : open ? "secondary" : quiet ? "ghost" : "outline"}
        size={toolbar ? "icon-sm" : "icon"}
        className={
          toolbar
            ? "lg:w-auto lg:gap-2 lg:px-[var(--control-padding-sm-x)] lg:text-xs"
            : // The open look keeps the outline's border width, so the button does not shift.
              cn(open && "border border-transparent", triggerClassName)
        }
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        disabled={items.length === 0}
        title={label}
        onClick={() => setOpen((value) => !value)}
      >
        <MoreHorizontal className="h-4 w-4" />
        <span className={buttonLabelClassName}>{buttonLabel}</span>
      </Button>
      {sheet ? (
        <MobileSheet
          open={open}
          onOpenChange={(next) => (next ? setOpen(true) : close(true))}
          ariaLabel={label}
          container={container}
        >
          {subject && (
            <div className="flex min-w-0 items-center gap-3 border-b px-4 pb-3 pt-1">
              {subject.media}
              <div className="min-w-0 flex-1">
                {/* The sheet has room for a long name over a few lines. */}
                <p className="line-clamp-3 break-words text-base font-semibold leading-snug [overflow-wrap:anywhere]">
                  {subject.title}
                </p>
                {subject.detail && <p className="truncate text-sm text-muted-foreground">{subject.detail}</p>}
              </div>
            </div>
          )}
          <div className="py-1">{menuItems}</div>
        </MobileSheet>
      ) : (
        <AnchoredPopover
          open={open}
          anchorRef={anchorRef}
          onOpenChange={setOpen}
          align={align}
          container={container}
          floatingLayer
          // The menu fits its longest item; a long label truncates and a hint wraps at the cap.
          className="w-max min-w-40 max-w-[min(16rem,calc(100vw-1.5rem))] p-1 text-sm"
          bottomCollisionPadding={96}
          zIndex={70}
        >
          {menuItems}
        </AnchoredPopover>
      )}
    </div>
  );
}
