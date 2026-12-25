import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, CheckCircle2, CircleAlert, EyeOff, Loader2, RotateCcw, Sparkles, X } from "lucide-react";

import { canIgnoreRun } from "@/app/header/bellModel";
import { needsActionReason, needsActionTitle, newsTitle, runningTitle } from "@/app/header/notificationText";
import { Button } from "@/components/ui/button";
import {
  formatRelativeTime,
  formatTimestamp,
  hasTransferProgress,
  parseWorkflowTimestamp,
} from "@/features/workflows/runPresentation";
import { canRetryRun } from "@/features/workflows/runFailure";
import { RunTransferProgress } from "@/features/workflows/RunTransferProgress";
import { useNow } from "@/hooks/useNow";
import { intlLocaleFor } from "@/i18n";
import { useLocale } from "@/i18n/LocaleProvider";
import type { BellNewsItem, BellRun } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

export type EntryAction = "retry" | "ignore";

const toneChip = {
  success: "bg-success-surface text-success-foreground",
  warning: "bg-warning-surface text-warning-foreground",
  error: "bg-error-surface text-error-foreground",
  info: "bg-info-surface text-info-foreground",
} as const;

const entryTextClass = "flex w-full min-w-0 flex-1 items-start gap-3 rounded-md p-2 text-left text-sm";

/** The icon and text of an entry; a button only when it leads somewhere. */
function EntryBody({
  icon,
  tone,
  onOpen,
  children,
}: {
  icon: ReactNode;
  tone: keyof typeof toneChip;
  onOpen: (() => void) | null;
  children: ReactNode;
}) {
  const content = (
    <>
      <span className={cn("grid h-8 w-8 shrink-0 place-items-center rounded-full", toneChip[tone])} aria-hidden="true">
        {icon}
      </span>
      <span className="min-w-0 flex-1">{children}</span>
    </>
  );
  if (!onOpen) return <div className={entryTextClass}>{content}</div>;
  return (
    <button
      type="button"
      className={cn(
        entryTextClass,
        "transition-colors hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:bg-muted",
      )}
      onClick={onOpen}
    >
      {content}
    </button>
  );
}

function EntryDetail({ text, timestamp }: { text?: string; timestamp: string }) {
  const { resolvedLocale } = useLocale();
  const locale = intlLocaleFor(resolvedLocale);
  const now = useNow(true, 30_000);
  const moment = parseWorkflowTimestamp(timestamp);
  if (!text && !moment) return null;
  return (
    <span className="mt-0.5 block break-words text-xs text-muted-foreground">
      {text}
      {text && moment && " · "}
      {moment && (
        <time className="tabular-nums" dateTime={moment.toISOString()} title={formatTimestamp(moment, locale)}>
          {formatRelativeTime(moment, locale, now)}
        </time>
      )}
    </span>
  );
}

function EntryError({ text }: { text: string | undefined }) {
  if (!text) return null;
  return (
    <p role="alert" className="px-2 pb-1.5 pl-[3.25rem] text-xs text-error-foreground">
      {text}
    </p>
  );
}

export function NeedsActionEntry({
  entry,
  readOnly,
  busy,
  error,
  onOpen,
  onAction,
}: {
  entry: BellRun;
  readOnly: boolean;
  busy: EntryAction | undefined;
  error: string | undefined;
  onOpen: (() => void) | null;
  onAction: (action: EntryAction) => void;
}) {
  const { t } = useTranslation();
  const { run } = entry;
  const failed = run.status === "failed";
  const title = needsActionTitle(entry, t);
  const actions = [
    { action: "retry" as const, shown: canRetryRun(run), label: t("common.retry"), Icon: RotateCcw },
    { action: "ignore" as const, shown: canIgnoreRun(run), label: t("notifications.ignore"), Icon: EyeOff },
  ].filter((item) => item.shown);
  return (
    <li>
      <EntryBody
        tone={failed ? "error" : "warning"}
        icon={failed ? <CircleAlert className="h-4 w-4" /> : <AlertTriangle className="h-4 w-4" />}
        onOpen={onOpen}
      >
        <span className="line-clamp-2 break-words font-medium">{title}</span>
        <EntryDetail text={needsActionReason(entry, t)} timestamp={run.finishedAt || run.createdAt} />
      </EntryBody>
      {actions.length > 0 && (
        <div className="flex gap-1 pb-1.5 pl-10">
          {actions.map(({ action, label, Icon }) => (
            <Button
              key={action}
              variant="ghost"
              size="sm"
              className="touch-target text-muted-foreground hover:text-foreground"
              aria-label={`${label}: ${title}`}
              aria-busy={busy === action}
              disabled={readOnly || busy !== undefined}
              onClick={() => onAction(action)}
            >
              {busy === action ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Icon className="h-3.5 w-3.5" />}
              {label}
            </Button>
          ))}
        </div>
      )}
      <EntryError text={error} />
    </li>
  );
}

function StepProgress({ current, total, label }: { current: number; total: number; label: string }) {
  return (
    <div className="space-y-1">
      <div
        className="h-1 overflow-hidden rounded-full bg-muted"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={total}
        aria-valuenow={current}
        aria-valuetext={label}
      >
        <div
          className="h-full rounded-full bg-info transition-[width] duration-700 ease-out motion-reduce:transition-none"
          style={{ width: `${Math.min(100, (current / total) * 100)}%` }}
        />
      </div>
      <div className="text-xs tabular-nums text-muted-foreground">{label}</div>
    </div>
  );
}

/** How far a running entry has come: its runs, its bytes, its jobs, or its steps, whichever it counts. */
function RunningProgress({ entry }: { entry: BellRun }) {
  const { t } = useTranslation();
  const { run, batchTotal, batchFinished } = entry;
  const counted = (finished: number, total: number) => (
    <StepProgress current={finished} total={total} label={t("notifications.batchProgress", { finished, total })} />
  );
  if (batchTotal > 1) return counted(batchFinished, batchTotal);
  if (run.status === "queued") {
    return <div className="text-xs text-muted-foreground">{t("notifications.waiting")}</div>;
  }
  if (hasTransferProgress(run)) return <RunTransferProgress run={run} compact />;
  if (run.jobCount > 1) return counted(run.completedJobs, run.jobCount);
  if (run.nodeRunCount > 1) {
    const current = Math.min(run.nodeRunCount, run.completedNodeRuns + 1);
    return (
      <StepProgress
        current={run.completedNodeRuns}
        total={run.nodeRunCount}
        label={t("notifications.stepProgress", { current, total: run.nodeRunCount })}
      />
    );
  }
  return (
    <div
      className="h-1 overflow-hidden rounded-full bg-muted"
      role="progressbar"
      aria-label={t("notifications.running")}
    >
      <div className="h-full w-1/3 rounded-full bg-info motion-safe:animate-pulse" />
    </div>
  );
}

export function RunningEntry({ entry, onOpen }: { entry: BellRun; onOpen: (() => void) | null }) {
  const { t } = useTranslation();
  return (
    <li>
      <EntryBody
        tone="info"
        icon={
          entry.run.status === "queued" && entry.batchTotal < 2 ? (
            <Loader2 className="h-4 w-4" />
          ) : (
            <Loader2 className="h-4 w-4 motion-safe:animate-spin" />
          )
        }
        onOpen={onOpen}
      >
        <span className="line-clamp-2 break-words font-medium">{runningTitle(entry, t)}</span>
        <span className="mt-1.5 block">
          <RunningProgress entry={entry} />
        </span>
      </EntryBody>
    </li>
  );
}

export function NewsEntry({
  item,
  unread,
  readOnly,
  busy,
  error,
  onOpen,
  onDismiss,
}: {
  item: BellNewsItem;
  unread: boolean;
  readOnly: boolean;
  busy: boolean;
  error: string | undefined;
  onOpen: (() => void) | null;
  onDismiss: () => void;
}) {
  const { t } = useTranslation();
  const title = newsTitle(item, t);
  const brought = item.type === "subscription_release" || item.type === "availability_watch_ready";
  return (
    <li>
      <div className="flex items-start gap-1">
        <EntryBody
          tone={brought ? "info" : "success"}
          icon={brought ? <Sparkles className="h-4 w-4" /> : <CheckCircle2 className="h-4 w-4" />}
          onOpen={onOpen}
        >
          <span className="flex items-start gap-2">
            <span className={cn("line-clamp-2 min-w-0 break-words", unread ? "font-medium" : "text-muted-foreground")}>
              {title}
            </span>
            {unread && (
              <span className="mt-1.5 h-2 w-2 shrink-0 rounded-full bg-primary">
                <span className="sr-only">{t("notifications.unread")}</span>
              </span>
            )}
          </span>
          <EntryDetail timestamp={item.createdAt} />
        </EntryBody>
        <Button
          variant="ghost"
          size="icon-sm"
          className="touch-target mt-1.5 shrink-0 rounded-full text-muted-foreground hover:text-foreground"
          aria-label={t("notifications.dismissFor", { title })}
          title={t("notifications.dismiss")}
          aria-busy={busy}
          disabled={readOnly || busy}
          onClick={onDismiss}
        >
          {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <X className="h-3.5 w-3.5" />}
        </Button>
      </div>
      <EntryError text={error} />
    </li>
  );
}
