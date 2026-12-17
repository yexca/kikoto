import { useCallback, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";

import { cn } from "@/lib/tailwindClassNames";

import { popoverLeft, type PopoverAlign } from "./anchoredPopoverPosition";

type PopoverPosition = {
  left: number;
  top: number;
  maxHeight: number;
  anchorWidth: number;
  visible: boolean;
  /** The anchor sits in a mobile sheet, whose layer is above the popover's default one. */
  inSheet: boolean;
};
// `sheet` on the shared stacking scale (tailwind.config.cjs): portaled after the sheet, the
// popover paints above it at the same level and stays below toasts (`toast`, 80).
const aboveSheetZIndex = 70;
const openFloatingLayerSelector = "[data-app-floating-layer][data-state='open']";
// Layers that are spawned from inside a popover but portaled elsewhere: modal dialogs
// (panel and scrim), mobile sheets and the toast region.
const nestedLayerSelector = ".dialog-scrim, [aria-modal='true'], [data-mobile-sheet], [data-app-toast-region]";

function isInsideNestedLayer(target: EventTarget | null, content: HTMLElement | null) {
  if (target instanceof Element) {
    const layer = target.closest(nestedLayerSelector);
    if (layer && !layer.contains(content)) return true;
  }
  // While any modal dialog is open it owns outside pointer input, including its backdrop.
  return Array.from(document.querySelectorAll("[aria-modal='true']")).some((modal) => !modal.contains(content));
}

export function AnchoredPopover({
  open,
  anchorRef,
  children,
  className,
  align = "start",
  gap = 8,
  collisionPadding = 12,
  bottomCollisionPadding = collisionPadding,
  zIndex,
  ariaLabel,
  floatingLayer = false,
  matchAnchorWidth = false,
  dismissOnOutsidePointer = true,
  preserveOnNestedLayers = false,
  container,
  onOpenChange,
}: {
  open: boolean;
  anchorRef: RefObject<HTMLElement | null>;
  children: ReactNode;
  className?: string;
  /** The anchor edge to line up with; the other edge takes over when this one would run off screen. */
  align?: PopoverAlign;
  gap?: number;
  collisionPadding?: number;
  bottomCollisionPadding?: number;
  zIndex?: number;
  ariaLabel?: string;
  floatingLayer?: boolean;
  matchAnchorWidth?: boolean;
  dismissOnOutsidePointer?: boolean;
  /** Keep the popover open for pointer input inside dialogs, sheets or toasts opened on top of it. */
  preserveOnNestedLayers?: boolean;
  /**
   * The element the popover renders into, `document.body` by default. A
   * popover opened from inside a fullscreen element must render into that
   * element to be visible.
   */
  container?: Element | null;
  onOpenChange?: (open: boolean) => void;
}) {
  const contentRef = useRef<HTMLDivElement | null>(null);
  const [position, setPosition] = useState<PopoverPosition>({
    left: 0,
    top: 0,
    maxHeight: 0,
    anchorWidth: 0,
    visible: false,
    inSheet: false,
  });

  const updatePosition = useCallback(() => {
    const anchor = anchorRef.current;
    const content = contentRef.current;
    if (!anchor || !content) return;
    const anchorRect = anchor.getBoundingClientRect();
    const contentRect = content.getBoundingClientRect();
    // The height the content needs, not the height the last placement capped
    // it to, so content that grows while open can move to the roomier side.
    const contentHeight = Math.max(
      contentRect.height,
      content.scrollHeight + content.offsetHeight - content.clientHeight,
    );
    const contentWidth = matchAnchorWidth ? Math.max(contentRect.width, anchorRect.width) : contentRect.width;
    const viewport = window.visualViewport;
    const viewportLeft = viewport?.offsetLeft ?? 0;
    const viewportTop = viewport?.offsetTop ?? 0;
    const viewportWidth = viewport?.width ?? window.innerWidth;
    const viewportHeight = viewport?.height ?? window.innerHeight;
    const viewportBottom = viewportTop + viewportHeight;
    const availableBelow = viewportBottom - bottomCollisionPadding - anchorRect.bottom - gap;
    const availableAbove = anchorRect.top - viewportTop - collisionPadding - gap;
    const openBelow = availableBelow >= contentHeight || availableBelow >= availableAbove;
    const desiredTop = openBelow ? anchorRect.bottom + gap : anchorRect.top - contentHeight - gap;
    const minTop = viewportTop + collisionPadding;
    const maxTop = Math.max(minTop, viewportBottom - Math.min(contentHeight, availableBelow) - bottomCollisionPadding);
    const availableHeight = Math.max(8, openBelow ? availableBelow : availableAbove);
    setPosition({
      left: popoverLeft({
        align,
        anchorLeft: anchorRect.left,
        anchorRight: anchorRect.right,
        contentWidth,
        viewportLeft,
        viewportWidth,
        collisionPadding,
      }),
      top: Math.max(minTop, Math.min(maxTop, desiredTop)),
      maxHeight: availableHeight,
      anchorWidth: anchorRect.width,
      visible: true,
      inSheet: anchor.closest("[data-mobile-sheet]") !== null,
    });
  }, [align, anchorRef, bottomCollisionPadding, collisionPadding, gap, matchAnchorWidth]);

  useLayoutEffect(() => {
    if (!open) {
      setPosition((current) => ({ ...current, visible: false }));
      return;
    }
    updatePosition();
    const content = contentRef.current;
    const observer = typeof ResizeObserver === "undefined" || !content ? null : new ResizeObserver(updatePosition);
    if (observer && content) {
      // A capped popover keeps its size while its content grows, so the content is watched too.
      observer.observe(content);
      for (const child of content.children) observer.observe(child);
    }
    window.addEventListener("resize", updatePosition);
    window.addEventListener("scroll", updatePosition, true);
    window.visualViewport?.addEventListener("resize", updatePosition);
    window.visualViewport?.addEventListener("scroll", updatePosition);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", updatePosition);
      window.removeEventListener("scroll", updatePosition, true);
      window.visualViewport?.removeEventListener("resize", updatePosition);
      window.visualViewport?.removeEventListener("scroll", updatePosition);
    };
  }, [open, updatePosition]);

  useLayoutEffect(() => {
    if (!open || !onOpenChange) return;
    const dismiss = (event: PointerEvent) => {
      if (!dismissOnOutsidePointer) return;
      const target = event.target as Node | null;
      if (target && (anchorRef.current?.contains(target) || contentRef.current?.contains(target))) return;
      if (target instanceof Element && target.closest(openFloatingLayerSelector)) return;
      if (preserveOnNestedLayers && isInsideNestedLayer(target, contentRef.current)) return;
      onOpenChange(false);
    };
    const dismissWithKeyboard = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      if (!floatingLayer && document.querySelector(openFloatingLayerSelector)) return;
      if (preserveOnNestedLayers && isInsideNestedLayer(null, contentRef.current)) return;
      // The popover consumes this Escape, so a dialog beneath it stays open.
      event.preventDefault();
      onOpenChange(false);
    };
    document.addEventListener("pointerdown", dismiss, true);
    window.addEventListener("keydown", dismissWithKeyboard, true);
    return () => {
      document.removeEventListener("pointerdown", dismiss, true);
      window.removeEventListener("keydown", dismissWithKeyboard, true);
    };
  }, [anchorRef, dismissOnOutsidePointer, floatingLayer, onOpenChange, open, preserveOnNestedLayers]);

  if (!open) return null;
  return createPortal(
    <div
      ref={contentRef}
      data-android-back-close
      data-app-floating-layer={floatingLayer ? "true" : undefined}
      data-state={floatingLayer ? "open" : undefined}
      role={ariaLabel ? "dialog" : undefined}
      aria-label={ariaLabel}
      className={cn(
        "theme-floating-surface app-scrollbar fixed z-50 max-h-[calc(100dvh-1.5rem)] overflow-y-auto rounded-lg border bg-popover text-popover-foreground shadow-xl",
        className,
      )}
      style={{
        left: position.left,
        top: position.top,
        maxHeight: position.maxHeight > 0 ? position.maxHeight : undefined,
        minWidth: matchAnchorWidth && position.anchorWidth > 0 ? position.anchorWidth : undefined,
        visibility: position.visible ? "visible" : "hidden",
        zIndex: zIndex ?? (position.inSheet ? aboveSheetZIndex : undefined),
      }}
      onPointerDown={(event) => event.stopPropagation()}
    >
      {children}
    </div>,
    container ?? document.body,
  );
}
