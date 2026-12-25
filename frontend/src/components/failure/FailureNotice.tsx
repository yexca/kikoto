import { AlertCircle, AlertTriangle, CloudOff, Lock, RefreshCw } from "lucide-react";
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { useReloadAfterOutage, useServerReachability } from "@/hooks/useServerReachability";
import { LOGIN_REQUEST_EVENT } from "@/lib/appEvents";
import { failureKind, failureReason, type FailureKind } from "@/lib/failure";
import { connectionFailureHeld } from "@/lib/serverReachability";
import { cn } from "@/lib/tailwindClassNames";

type FailureNoticeProps = {
  /** What failed, such as the list that did not load. */
  title: ReactNode;
  /** The caught error, which supplies the reason and decides whether trying again can help. */
  error?: unknown;
  /** Classes a failure that comes without a caught error, such as a part the server left out of its answer. */
  kind?: FailureKind;
  /** The reason in the surface's own words, for a failure it knows more about than its error says. */
  reason?: ReactNode;
  /** `area` stands in for the content that did not load; `line` sits beside content that did. */
  size?: "area" | "line";
  /** Loads again. It also runs by itself once the server is back from an outage. */
  onRetry?: () => void;
  retryLabel?: string;
  retrying?: boolean;
  /** Another way out, shown beside Retry. */
  action?: ReactNode;
  className?: string;
};

// Trying again cannot change these answers.
const settledKinds: ReadonlySet<FailureKind> = new Set(["sign-in", "permission", "missing"]);

/**
 * A failure shown where it happened: what failed, why, and what to do. While
 * the status bar already says that the server is unreachable it names only what
 * is missing here, and loads it again once the server is back.
 */
export function FailureNotice({
  title,
  error,
  kind: knownKind,
  reason,
  size = "area",
  onRetry,
  retryLabel,
  retrying = false,
  action,
  className,
}: FailureNoticeProps) {
  const { t } = useTranslation();
  const root = useRef<HTMLDivElement>(null);
  // A dialog covers the status bar, so a failure inside one keeps its reason.
  const [inDialog, setInDialog] = useState(false);
  useLayoutEffect(() => setInDialog(Boolean(root.current?.closest('[role="dialog"], [role="alertdialog"]'))), []);

  const kind = knownKind ?? (error === undefined ? "failed" : failureKind(error));
  const connection = kind === "connection";
  useReloadAfterOutage(connection, retrying ? undefined : onRetry);
  const held = connectionFailureHeld(useServerReachability()) && connection && !inDialog;

  const why = held ? null : (reason ?? (error === undefined ? null : failureReason(error)));
  const Icon = connection
    ? CloudOff
    : kind === "permission" || kind === "sign-in"
      ? Lock
      : kind === "temporary"
        ? AlertTriangle
        : AlertCircle;
  const tone = held ? "held" : connection || kind === "temporary" ? "warning" : "error";
  const actions = !held && (
    <>
      {kind === "sign-in" && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => window.dispatchEvent(new Event(LOGIN_REQUEST_EVENT))}
        >
          {t("account.signIn")}
        </Button>
      )}
      {onRetry && !settledKinds.has(kind) && (
        <Button type="button" size="sm" variant="outline" disabled={retrying} aria-busy={retrying} onClick={onRetry}>
          <RefreshCw className={cn("h-4 w-4", retrying && "animate-spin")} aria-hidden="true" />
          {retryLabel ?? t("common.retry")}
        </Button>
      )}
      {action}
    </>
  );

  if (size === "line") {
    return (
      <div
        ref={root}
        role={held ? undefined : "alert"}
        className={cn(
          "flex flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-md border px-3 py-2 text-sm",
          tone === "held" && "bg-muted/40 text-muted-foreground",
          tone === "warning" && "border-warning-border bg-warning-surface text-warning-foreground",
          tone === "error" && "border-error-border bg-error-surface text-error-foreground",
          className,
        )}
      >
        <div className="flex min-w-0 flex-1 basis-56 items-start gap-2">
          <Icon className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
          <div className="min-w-0 break-words [overflow-wrap:anywhere]">
            <span className="font-medium">{title}</span>
            {why && <> {why}</>}
          </div>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2 empty:hidden">{actions}</div>
      </div>
    );
  }

  return (
    <div
      ref={root}
      role={held ? undefined : "alert"}
      className={cn(
        "flex min-h-48 flex-col items-center justify-center gap-3 rounded-[var(--radius)] border bg-card/50 px-4 py-8 text-center",
        className,
      )}
    >
      <span
        className={cn(
          "grid h-10 w-10 place-items-center rounded-full",
          tone === "held" && "bg-muted text-muted-foreground",
          tone === "warning" && "bg-warning-surface text-warning-foreground",
          tone === "error" && "bg-error-surface text-error-foreground",
        )}
      >
        <Icon className="h-5 w-5" aria-hidden="true" />
      </span>
      <div className="max-w-md space-y-1">
        <div className="font-medium">{title}</div>
        {why && <p className="text-sm text-muted-foreground">{why}</p>}
      </div>
      <div className="flex flex-wrap items-center justify-center gap-2 empty:hidden">{actions}</div>
    </div>
  );
}
