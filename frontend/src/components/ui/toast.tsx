import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useState } from "react";
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from "lucide-react";
import { useTranslation } from "react-i18next";

import { cn } from "@/lib/tailwindClassNames";
import { ApiError } from "@/lib/api";
import { LOGIN_REQUEST_EVENT } from "@/lib/appEvents";
import i18n from "@/i18n";

export type ToastKind = "success" | "info" | "warning" | "error";

type ToastInput = {
  kind?: ToastKind;
  message: string;
  actionLabel?: string;
  onAction?: () => void;
};

type ToastItem = ToastInput & {
  id: number;
  kind: ToastKind;
  durationMs: number;
};

type ToastContextValue = {
  notify: (toast: ToastInput) => void;
  success: (message: string) => void;
  info: (message: string) => void;
  warning: (message: string) => void;
  error: (message: string) => void;
};

const ToastContext = createContext<ToastContextValue | null>(null);

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);

  const remove = useCallback((id: number) => {
    setItems((current) => current.filter((item) => item.id !== id));
  }, []);

  const notify = useCallback(
    (toast: ToastInput) => {
      const kind = toast.kind ?? "info";
      const item: ToastItem = {
        id: Date.now() + Math.floor(Math.random() * 1000),
        kind,
        message: toast.message,
        actionLabel: toast.actionLabel,
        onAction: toast.onAction,
        durationMs: toastDuration(kind),
      };
      setItems((current) => [...current.slice(-4), item]);
      window.setTimeout(() => remove(item.id), item.durationMs);
    },
    [remove],
  );

  const value = useMemo<ToastContextValue>(
    () => ({
      notify,
      success: (message) => notify({ kind: "success", message }),
      info: (message) => notify({ kind: "info", message }),
      warning: (message) => notify({ kind: "warning", message }),
      error: (message) => notify({ kind: "error", message }),
    }),
    [notify],
  );

  return (
    <ToastContext.Provider value={value}>
      {children}
      <ToastViewport items={items} onClose={remove} />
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

export function toastFromError(error: unknown, fallback: string): ToastInput {
  if (error instanceof ApiError && error.status === 401) {
    return {
      kind: "warning",
      message: i18n.t("errors.authenticationRequired"),
      actionLabel: i18n.t("account.signIn"),
      onAction: () => window.dispatchEvent(new Event(LOGIN_REQUEST_EVENT)),
    };
  }
  if (error instanceof ApiError) {
    const messageKey = apiErrorMessageKeys[error.code];
    if (messageKey) {
      return {
        // Demo rejections are expected read-only feedback, matching usePermissionGate.
        kind:
          error.retryable || error.code === "database_busy" || error.code === "demo_read_only" ? "warning" : "error",
        message: i18n.t(messageKey),
      };
    }
  }
  return { kind: "error", message: fallback };
}

// Public errors use the stable API classification; diagnostic messages stay in
// the existing API diagnostics store instead of leaking into translated UI copy.
const apiErrorMessageKeys: Record<string, string> = {
  storage_pool_offline: "libraryOffline.storage_pool_offline",
  library_offline: "libraryOffline.library_offline",
  metadata_tag_hidden: "metadataEntries.hiddenNameConflict",
  database_busy: "errorFeedback.databaseBusy",
  service_model_not_installed: "errorFeedback.serviceModelNotInstalled",
  service_agreement_required: "errorFeedback.llmServiceAgreementRequired",
  llm_unsupported_language_pair: "errorFeedback.llmUnsupportedLanguagePair",
  llm_service_not_ready: "errorFeedback.llmServiceNotReady",
  llm_service_start_failed: "errorFeedback.llmServiceStartFailed",
  llm_service_out_of_memory: "errorFeedback.llmServiceOutOfMemory",
  llm_service_agreement_required: "errorFeedback.llmServiceAgreementRequired",
  lyrics_folder_blocked: "errorFeedback.lyricsFolderBlocked",
  invalid_request: "errorFeedback.invalidRequest",
  invalid_ui_locale: "errors.invalidLanguage",
  authentication_required: "errors.authenticationRequired",
  permission_denied: "errors.permissionDenied",
  demo_read_only: "permissions.demoReadOnly",
  not_found: "errors.notFound",
  entity_not_in_database: "errors.entityNotInDatabase",
  conflict: "errorFeedback.conflict",
  source_not_usable: "errorFeedback.sourceNotUsable",
  index_run_active: "errorFeedback.indexRunActive",
  source_index_incomplete: "errorFeedback.sourceIndexIncomplete",
  scan_depth_too_shallow: "errorFeedback.scanDepthTooShallow",
  save_template_too_deep: "errorFeedback.saveTemplateTooDeep",
  download_limit_exceeded: "errorFeedback.downloadLimitExceeded",
  insufficient_disk_space: "errorFeedback.insufficientDiskSpace",
  unknown_file_size: "errorFeedback.unknownFileSize",
  rate_limited: "errorFeedback.rateLimited",
  upstream_unavailable: "errors.unavailable",
  service_unavailable: "errors.unavailable",
  internal_error: "errorFeedback.internalError",
};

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

function ToastNotice({ toast, onClose }: { toast: ToastItem; onClose: () => void }) {
  const { t } = useTranslation();
  const Icon = toastIcon(toast.kind);
  // Every kind shares the popover surface; only the icon and the countdown carry the kind, so a
  // notice never brings a color the preset and palette do not use.
  return (
    <div className="relative overflow-hidden rounded-lg border bg-popover text-popover-foreground shadow-xl duration-200 animate-in fade-in-0 slide-in-from-bottom-2">
      <div className="flex items-start gap-3 p-3 pr-10 text-sm">
        <Icon className={cn("mt-0.5 h-4 w-4 shrink-0", toastIconTone(toast.kind))} aria-hidden="true" />
        {/* The action sits under the message, so the message keeps the full width. */}
        <div className="min-w-0 flex-1">
          <div className="break-words">{toast.message}</div>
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
      <div className="h-1 bg-muted">
        <div
          className={cn("h-full origin-left animate-toast-progress", toastProgressTone(toast.kind))}
          style={{ animationDuration: `${toast.durationMs}ms` }}
        />
      </div>
    </div>
  );
}

function useToastTopOffset(active: boolean) {
  const [top, setTop] = useState(76);

  useLayoutEffect(() => {
    if (!active) return;
    let frame = 0;
    let resizeObserver: ResizeObserver | null = null;
    const measure = () => {
      window.cancelAnimationFrame(frame);
      frame = window.requestAnimationFrame(() => {
        const avoid = Array.from(document.querySelectorAll<HTMLElement>("[data-toast-avoid]"));
        setTop(
          toastTopOffset(
            avoid.map((element) => element.getBoundingClientRect()),
            { width: window.innerWidth, height: window.innerHeight },
          ),
        );
        resizeObserver?.disconnect();
        resizeObserver = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
        avoid.forEach((element) => resizeObserver?.observe(element));
      });
    };
    const mutationObserver = new MutationObserver(measure);
    mutationObserver.observe(document.body, { childList: true, subtree: true });
    window.addEventListener("resize", measure);
    window.addEventListener("scroll", measure, true);
    measure();
    return () => {
      window.cancelAnimationFrame(frame);
      resizeObserver?.disconnect();
      mutationObserver.disconnect();
      window.removeEventListener("resize", measure);
      window.removeEventListener("scroll", measure, true);
    };
  }, [active]);

  return top;
}

type ToastAvoidRect = Pick<DOMRect, "top" | "bottom" | "left" | "right">;

const TOAST_GAP = 12;
const TOAST_MIN_TOP = 64 + TOAST_GAP;
// One notice with its progress bar; stacked notices may extend past it.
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

function toastIcon(kind: ToastKind) {
  if (kind === "error") return AlertCircle;
  if (kind === "warning") return AlertTriangle;
  if (kind === "success") return CheckCircle2;
  return Info;
}

function toastIconTone(kind: ToastKind) {
  if (kind === "error") return "text-error";
  if (kind === "warning") return "text-warning";
  if (kind === "success") return "text-success";
  return "text-info";
}

function toastProgressTone(kind: ToastKind) {
  if (kind === "error") return "bg-error";
  if (kind === "warning") return "bg-warning";
  if (kind === "success") return "bg-success";
  return "bg-info";
}
