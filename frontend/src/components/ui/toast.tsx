import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { flushSync } from "react-dom";
import { X } from "lucide-react";
import { useTranslation } from "react-i18next";

import { cn } from "@/lib/tailwindClassNames";
import { ApiError } from "@/lib/api";
import { LOGIN_REQUEST_EVENT } from "@/lib/appEvents";
import { createEffectScope } from "@/lib/effectScope";
import { failureKind, failureReason, isConnectionFailure } from "@/lib/failure";
import {
  connectionFailureHeld,
  onServerReturn,
  serverReachability,
  subscribeServerReachability,
} from "@/lib/serverReachability";
import i18n from "@/i18n";

import { statusIcons, type StatusTone } from "./statusTone";

export type ToastKind = StatusTone;

export type ToastInput = {
  kind?: ToastKind;
  /** What happened; for a failure, what failed. */
  message: string;
  /** Why it failed. */
  detail?: string;
  actionLabel?: string;
  onAction?: () => void;
  /** Stays until the viewer closes it. Errors always do; other kinds only when they report a failure. */
  persistent?: boolean;
  /**
   * Set when the server gave no answer. While the status bar says so the notice
   * waits; once the server is back it is dropped, or shown when what it offers
   * still applies.
   */
  afterOutage?: "drop" | "show";
};

type ToastItem = ToastInput & {
  id: number;
  kind: ToastKind;
  /** Null for a notice that stays. */
  durationMs: number | null;
  /** Grows each time the same notice is raised again, which starts its countdown over. */
  repeat: number;
};

type ToastContextValue = {
  notify: (toast: ToastInput) => void;
  success: (message: string) => void;
  info: (message: string) => void;
  warning: (message: string) => void;
  error: (message: string) => void;
  /** Takes away the notices with this message, once what they announced is over. */
  dismiss: (message: string) => void;
};

const MAX_TOASTS = 5;

const ToastContext = createContext<ToastContextValue | null>(null);

let nextToastID = 1;

/**
 * The notices after `toast` is raised, newest last. One that says the same as
 * a notice on screen takes its place instead of repeating it, and over the
 * limit the oldest notice that would leave on its own goes first.
 */
export function withToast(items: readonly ToastItem[], toast: ToastInput): ToastItem[] {
  const kind = toast.kind ?? "info";
  const same = items.find(
    (item) =>
      item.kind === kind &&
      item.message === toast.message &&
      item.detail === toast.detail &&
      item.actionLabel === toast.actionLabel,
  );
  const item: ToastItem = {
    ...toast,
    kind,
    id: same?.id ?? nextToastID++,
    durationMs: kind === "error" || toast.persistent ? null : toastDuration(kind),
    repeat: same ? same.repeat + 1 : 0,
  };
  const others = items.filter((other) => other !== same);
  while (others.length >= MAX_TOASTS) {
    const timed = others.findIndex((other) => other.durationMs !== null);
    others.splice(Math.max(0, timed), 1);
  }
  return [...others, item];
}

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const reachability = useSyncExternalStore(subscribeServerReachability, serverReachability, serverReachability);
  const held = connectionFailureHeld(reachability);

  const remove = useCallback((id: number) => {
    setItems((current) => current.filter((item) => item.id !== id));
  }, []);

  const notify = useCallback((toast: ToastInput) => setItems((current) => withToast(current, toast)), []);

  const waiting = held && items.some((item) => item.afterOutage === "drop");
  useEffect(() => {
    if (!waiting) return;
    const scope = createEffectScope();
    onServerReturn(() => setItems((current) => current.filter((item) => item.afterOutage !== "drop")), scope.signal);
    return scope.cancel;
  }, [waiting]);

  const value = useMemo<ToastContextValue>(
    () => ({
      notify,
      success: (message) => notify({ kind: "success", message }),
      info: (message) => notify({ kind: "info", message }),
      warning: (message) => notify({ kind: "warning", message }),
      error: (message) => notify({ kind: "error", message }),
      dismiss: (message) => setItems((current) => current.filter((item) => item.message !== message)),
    }),
    [notify],
  );

  return (
    <ToastContext.Provider value={value}>
      {children}
      <ToastViewport items={held ? items.filter((item) => !item.afterOutage) : items} onClose={remove} />
    </ToastContext.Provider>
  );
}

export function useToast() {
  const value = useContext(ToastContext);
  if (!value) {
    throw new Error("useToast must be used inside ToastProvider");
  }
  return value;
}

/**
 * The notice for a failed action: `action` names what failed, and the error
 * supplies why. Signing in and Demo's read-only answer are guidance rather
 * than failures, so they keep their own words and leave on their own.
 */
export function toastFromError(error: unknown, action: string): ToastInput {
  if (error instanceof ApiError && error.status === 401) {
    return {
      kind: "warning",
      message: i18n.t("errors.authenticationRequired"),
      actionLabel: i18n.t("account.signIn"),
      onAction: () => window.dispatchEvent(new Event(LOGIN_REQUEST_EVENT)),
    };
  }
  if (error instanceof ApiError && error.code === "demo_read_only") {
    return { kind: "warning", message: i18n.t("permissions.demoReadOnly") };
  }
  const reason = failureReason(error);
  return {
    kind: ["connection", "temporary"].includes(failureKind(error)) ? "warning" : "error",
    message: action,
    ...(reason === action ? {} : { detail: reason }),
    persistent: true,
    ...(isConnectionFailure(error) ? { afterOutage: "drop" as const } : {}),
  };
}

function ToastViewport({ items, onClose }: { items: ToastItem[]; onClose: (id: number) => void }) {
  const top = useToastTopOffset(items.length > 0);
  if (items.length === 0) return null;
  return (
    <div
      className="fixed inset-x-3 z-toast flex flex-col gap-2 sm:left-auto sm:right-4 sm:w-[min(360px,calc(100vw-2rem))]"
      style={{ top }}
      data-app-toast-region
      aria-live="polite"
      aria-atomic="false"
    >
      {[...items].reverse().map((item) => (
        <ToastNotice key={item.id} toast={item} onClose={() => onClose(item.id)} />
      ))}
    </div>
  );
}

/** Closes a notice after `durationMs`, not counting the time it is paused; `repeat` starts the time over. */
function useToastCountdown(durationMs: number | null, repeat: number, paused: boolean, onClose: () => void) {
  const remaining = useRef({ repeat, ms: durationMs ?? 0 });
  const close = useRef(onClose);
  useLayoutEffect(() => {
    close.current = onClose;
  });
  useEffect(() => {
    if (durationMs === null) return;
    if (remaining.current.repeat !== repeat) remaining.current = { repeat, ms: durationMs };
    if (paused) return;
    const left = remaining.current;
    const startedAt = Date.now();
    const timer = window.setTimeout(() => close.current(), left.ms);
    return () => {
      window.clearTimeout(timer);
      left.ms = Math.max(0, left.ms - (Date.now() - startedAt));
    };
  }, [durationMs, paused, repeat]);
}

function ToastNotice({ toast, onClose }: { toast: ToastItem; onClose: () => void }) {
  const { t } = useTranslation();
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const paused = hovered || focused;
  useToastCountdown(toast.durationMs, toast.repeat, paused, onClose);
  const { Icon, className: iconTone } = statusIcons[toast.kind];
  // Every kind shares the popover surface; only the icon and the countdown carry the kind, so a
  // notice never brings a color the preset and palette do not use.
  return (
    <div
      className="relative overflow-hidden rounded-lg border bg-popover text-popover-foreground shadow-xl duration-200 animate-in fade-in-0 slide-in-from-bottom-2"
      // A touch leaves no pointer behind to end the pause, so only a pointer that hovers starts one.
      onPointerEnter={(event) => setHovered(event.pointerType !== "touch")}
      onPointerLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)}
      onBlur={(event) => setFocused(event.currentTarget.contains(event.relatedTarget))}
    >
      <div className="flex items-start gap-3 p-3 pr-10 text-sm">
        <Icon className={cn("mt-0.5 h-4 w-4 shrink-0", iconTone)} aria-hidden="true" />
        {/* The action sits under the text, so the text keeps the full width. */}
        <div className="min-w-0 flex-1">
          <div className={cn("break-words", toast.detail && "font-medium")}>{toast.message}</div>
          {toast.detail && <div className="mt-0.5 break-words text-muted-foreground">{toast.detail}</div>}
          {toast.actionLabel && toast.onAction && (
            <div className="-mb-1.5 -mr-7 mt-1 flex justify-end">
              <button
                type="button"
                className="min-h-9 rounded-md px-2.5 text-sm font-semibold text-primary hover:bg-primary/10"
                onClick={() => {
                  toast.onAction?.();
                  onClose();
                }}
              >
                {toast.actionLabel}
              </button>
            </div>
          )}
        </div>
        <button
          type="button"
          className="absolute right-1 top-1 flex h-9 w-9 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
          aria-label={t("errorFeedback.dismiss")}
          onClick={onClose}
        >
          <X className="h-3.5 w-3.5" />
        </button>
      </div>
      {toast.durationMs !== null && (
        <div className="h-1 bg-muted">
          <div
            key={toast.repeat}
            className={cn("h-full origin-left animate-toast-progress", toastProgressTone(toast.kind))}
            style={{
              animationDuration: `${toast.durationMs}ms`,
              animationPlayState: paused ? "paused" : "running",
            }}
          />
        </div>
      )}
    </div>
  );
}

/**
 * Where the notices start, below the marked controls. They stay put while one
 * is pressed: a page that finishes loading between the press and the release
 * would otherwise move the button away and lose the click.
 */
function useToastTopOffset(active: boolean) {
  const [top, setTop] = useState(76);

  useLayoutEffect(() => {
    if (!active) return;
    let frame = 0;
    let resizeObserver: ResizeObserver | null = null;
    let pressed = false;
    let releaseTimer = 0;
    const measure = () => {
      window.cancelAnimationFrame(frame);
      frame = window.requestAnimationFrame(() => {
        if (pressed) return;
        const avoid = Array.from(document.querySelectorAll<HTMLElement>("[data-toast-avoid]"));
        const next = toastTopOffset(
          avoid.map((element) => element.getBoundingClientRect()),
          { width: window.innerWidth, height: window.innerHeight },
        );
        // Within this frame, so a press cannot begin between the measurement and the move.
        flushSync(() => setTop(next));
        resizeObserver?.disconnect();
        resizeObserver = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
        avoid.forEach((element) => resizeObserver?.observe(element));
      });
    };
    const press = (event: PointerEvent) => {
      if (!(event.target instanceof Element) || !event.target.closest("[data-app-toast-region]")) return;
      window.clearTimeout(releaseTimer);
      pressed = true;
    };
    const release = () => {
      if (!pressed) return;
      window.clearTimeout(releaseTimer);
      releaseTimer = window.setTimeout(() => {
        pressed = false;
        measure();
      }, TOAST_RELEASE_MS);
    };
    const mutationObserver = new MutationObserver(measure);
    mutationObserver.observe(document.body, { childList: true, subtree: true });
    window.addEventListener("resize", measure);
    window.addEventListener("scroll", measure, true);
    window.addEventListener("pointerdown", press, true);
    window.addEventListener("pointerup", release, true);
    window.addEventListener("pointercancel", release, true);
    measure();
    return () => {
      window.cancelAnimationFrame(frame);
      window.clearTimeout(releaseTimer);
      resizeObserver?.disconnect();
      mutationObserver.disconnect();
      window.removeEventListener("resize", measure);
      window.removeEventListener("scroll", measure, true);
      window.removeEventListener("pointerdown", press, true);
      window.removeEventListener("pointerup", release, true);
      window.removeEventListener("pointercancel", release, true);
    };
  }, [active]);

  return top;
}

type ToastAvoidRect = Pick<DOMRect, "top" | "bottom" | "left" | "right">;

// The click of a touch follows its release a moment later.
const TOAST_RELEASE_MS = 100;
const TOAST_GAP = 12;
const TOAST_MIN_TOP = 64 + TOAST_GAP;
// One short notice with its countdown; longer or stacked notices may extend past it.
const TOAST_BAND_HEIGHT = 72;

/**
 * Toasts sit at the top of their column and step below a marked control only
 * when that control occupies the band where the first notice would land.
 * Controls lower on the page leave the empty space above them usable.
 */
export function toastTopOffset(avoid: readonly ToastAvoidRect[], viewport: { width: number; height: number }) {
  const column =
    viewport.width >= 640
      ? { left: viewport.width - 16 - Math.min(360, viewport.width - 32), right: viewport.width - 16 }
      : { left: 12, right: viewport.width - 12 };
  const overlaps = (start: number, end: number, from: number, to: number) => start < to && from < end;
  const obstacles = avoid
    .filter(
      (rect) =>
        overlaps(rect.top, rect.bottom, 0, viewport.height) &&
        overlaps(rect.left, rect.right, column.left, column.right),
    )
    .sort((a, b) => a.top - b.top);
  let top = TOAST_MIN_TOP;
  for (const rect of obstacles) {
    if (overlaps(rect.top, rect.bottom + TOAST_GAP, top, top + TOAST_BAND_HEIGHT)) {
      top = Math.max(top, rect.bottom + TOAST_GAP);
    }
  }
  return Math.min(Math.max(TOAST_GAP, viewport.height - 96), Math.ceil(top));
}

function toastDuration(kind: ToastKind) {
  if (kind === "success") return 5000;
  if (kind === "info") return 3000;
  if (kind === "error") return 20000;
  return 10000;
}

function toastProgressTone(kind: ToastKind) {
  if (kind === "error") return "bg-error";
  if (kind === "warning") return "bg-warning";
  if (kind === "success") return "bg-success";
  return "bg-info";
}
