import { useEffect, useId, useRef, useState } from "react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Activity, Bell as BellIcon, Inbox, Loader2 } from "lucide-react";

import { bellOf, canIgnoreRun, type PanelBell } from "@/app/header/bellModel";
import { HeaderPopover, PopoverHeader, trayButtonClass } from "@/app/header/HeaderPopover";
import { NeedsActionEntry, NewsEntry, RunningEntry, type EntryAction } from "@/app/header/NotificationEntries";
import { needsActionPath, newsPath, runningPath } from "@/app/header/notificationLinks";
import { useBellUpdates } from "@/app/header/useBellUpdates";
import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import { useStableCallback } from "@/hooks/useStableCallback";
import { api, type BellNewsItem, type BellRun, type CurrentUser } from "@/lib/api";
import { failureReason } from "@/lib/failure";
import { cn } from "@/lib/tailwindClassNames";
import { workflowsPath } from "@/lib/workflowLinks";

const emptyBell: PanelBell = {
  needsAction: { total: 0, items: [] },
  running: { total: 0, items: [] },
  news: { total: 0, unread: 0, sequence: 0, items: [] },
  ignoresTogether: false,
};

/**
 * The header bell. Its panel is one column: what needs a decision with the
 * actions for it, what is running, and messages. The badge counts only the
 * first, and a dot stands for unread messages when nothing needs attention.
 * Opening the panel reads the messages it shows. Workflows remains the full
 * surface; this panel summarizes and links into it.
 */
export function NotificationCenter({
  user,
  canView,
  readOnly,
  onOpenPath,
}: {
  user: CurrentUser;
  canView: (permission: string) => boolean;
  readOnly: boolean;
  onOpenPath: (path: string) => void;
}) {
  const { t } = useTranslation();
  const canViewWorkflows = canView("workflows:run");
  const [open, setOpen] = useState(false);
  const [loaded, setLoaded] = useState<PanelBell | null>(null);
  const [loadError, setLoadError] = useState<unknown>(null);
  // The newest message this session has seen. A read-only server keeps no read
  // state, so the dot goes by this alone there.
  const [readThrough, setReadThrough] = useState(0);
  // The server did not record what an opening showed. The next one marks it
  // again; trying within the same opening would repeat a failing request.
  const [unrecorded, setUnrecorded] = useState(false);
  // Messages that were unread when this opening of the panel showed them.
  const [highlighted, setHighlighted] = useState<ReadonlySet<number>>(new Set());
  const [busy, setBusy] = useState<Record<string, EntryAction | "dismiss" | "clear">>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const bell = loaded ?? emptyBell;
  const { needsAction, running, news, ignoresTogether } = bell;

  // Stable so the update effects re-subscribe only when their inputs change.
  // A failed refresh keeps what is shown until the next one.
  const refresh = useStableCallback(() =>
    api.getNotificationSummary().then((summary) => {
      setLoaded(bellOf(summary));
      setLoadError(null);
    }, setLoadError),
  );

  useBellUpdates({
    refresh,
    pollFast: open && running.total > 0,
    sessionKey: `${user.id}:${canViewWorkflows}`,
  });

  // Opening the panel reads the current state at once.
  useEffect(() => {
    if (open) void refresh();
  }, [open, refresh]);

  const hasUnread = news.unread > 0 && (news.sequence > readThrough || (unrecorded && !open));
  useEffect(() => {
    if (!open || !hasUnread) return;
    const unread = news.items.filter((item) => item.unread).map((item) => item.id);
    setHighlighted((shown) => new Set([...shown, ...unread]));
    setReadThrough(news.sequence);
    if (readOnly) return;
    void api.markNotificationsRead(news.sequence).then(
      () => setUnrecorded(false),
      () => setUnrecorded(true),
    );
  }, [open, hasUnread, news, readOnly]);

  const openChange = (next: boolean) => {
    setOpen(next);
    if (next) {
      if (unrecorded) setReadThrough(0);
      setUnrecorded(false);
      return;
    }
    setHighlighted(new Set());
    setErrors({});
  };

  const opener = (path: string | null) =>
    path
      ? () => {
          openChange(false);
          onOpenPath(path);
        }
      : null;

  // Runs one entry's request and reads the bell again, so the entry moves or
  // goes only once the server has settled it. Its button goes with it, so the
  // focus returns to the list.
  const act = async (
    key: string,
    action: EntryAction | "dismiss" | "clear",
    failure: string,
    run: () => Promise<unknown>,
  ) => {
    setBusy((current) => ({ ...current, [key]: action }));
    setErrors(({ [key]: _cleared, ...rest }) => rest);
    try {
      await run();
    } catch (error) {
      setErrors((current) => ({ ...current, [key]: `${failure} ${failureReason(error)}` }));
    }
    await refresh();
    setBusy(({ [key]: _done, ...rest }) => rest);
    if (document.activeElement === document.body) bodyRef.current?.focus();
  };

  const settleRuns = (entry: BellRun, action: EntryAction) => {
    const failure = t(action === "retry" ? "notifications.retryFailed" : "notifications.ignoreFailed");
    return act(`run-${entry.run.id}`, action, failure, async () => {
      if (action === "ignore" && !canViewWorkflows) {
        await api.dismissNotification(entry.notificationId, true);
        return;
      }
      if (action === "ignore" && ignoresTogether) {
        await api.reviewWorkflowRuns(entry.runIds);
        return;
      }
      const settle = action === "ignore" ? api.reviewWorkflowRun : api.retryWorkflowRun;
      for (const runId of entry.runIds) await settle(runId);
    });
  };

  // Entries that wait for a decision stay; the server leaves them out.
  const ignoreAll = () => act("needsAction", "ignore", t("notifications.ignoreFailed"), () => api.reviewWorkflowRuns());

  const dismiss = (item: BellNewsItem) =>
    act(`news-${item.id}`, "dismiss", t("notifications.dismissFailed"), () => api.dismissNotification(item.id, true));

  const clearNews = () =>
    act("news", "clear", t("notifications.clearFailed"), () => api.clearSucceededNotifications(news.sequence));

  const state = [
    needsAction.total > 0 && t("notifications.attentionCount", { count: needsAction.total }),
    hasUnread && t("notifications.hasUnread"),
  ].filter(Boolean);
  const label = [t("notifications.title"), ...state].join(", ");
  const empty = needsAction.total + running.total + news.total === 0;

  return (
    <HeaderPopover
      open={open}
      onOpenChange={openChange}
      trigger={
        <Button
          variant="ghost"
          size="icon"
          aria-label={label}
          title={label}
          className={cn(trayButtonClass, "relative")}
        >
          <BellIcon className="h-4 w-4" />
          {needsAction.total > 0 ? (
            <span className="absolute right-1 top-1 grid h-4 min-w-4 place-items-center rounded-full bg-primary px-1 text-3xs font-semibold leading-none text-primary-foreground ring-2 ring-card sm:-right-0.5 sm:-top-0.5">
              {needsAction.total > 99 ? "99+" : needsAction.total}
            </span>
          ) : (
            hasUnread && (
              <span className="absolute right-2 top-2 h-2 w-2 rounded-full bg-primary ring-2 ring-card sm:right-0.5 sm:top-0.5" />
            )
          )}
        </Button>
      }
      ariaLabel={t("notifications.title")}
    >
      <div className="flex min-h-0 w-[min(24rem,calc(100vw-1rem))] max-w-full flex-col">
        <PopoverHeader title={t("notifications.title")} />
        {/* Positioned, so the hidden "unread" texts scroll with the list instead of stretching the popover. */}
        <div
          ref={bodyRef}
          tabIndex={-1}
          className="app-scroll relative min-h-0 flex-1 space-y-1 overflow-auto p-1.5 focus:outline-none"
        >
          {empty &&
            (!loaded && loadError !== null ? (
              <FailureNotice
                title={t("notifications.loadFailed")}
                error={loadError}
                onRetry={refresh}
                className="border-0 bg-transparent"
              />
            ) : (
              <PanelState loading={!loaded} />
            ))}
          {needsAction.total > 0 && (
            <PanelSection
              title={t("notifications.needsAction")}
              error={errors.needsAction}
              action={
                canViewWorkflows &&
                ignoresTogether &&
                needsAction.total > 1 &&
                needsAction.items.some((entry) => canIgnoreRun(entry.run)) && (
                  <SectionAction
                    label={t("notifications.ignoreAll")}
                    busy={busy.needsAction !== undefined}
                    disabled={readOnly}
                    onClick={() => void ignoreAll()}
                  />
                )
              }
            >
              {needsAction.items.map((entry) => {
                const key = `run-${entry.run.id}`;
                return (
                  <NeedsActionEntry
                    key={key}
                    entry={entry}
                    readOnly={readOnly}
                    busy={busy[key] as EntryAction | undefined}
                    error={errors[key]}
                    onOpen={opener(needsActionPath(entry, canView))}
                    onAction={(action) => void settleRuns(entry, action)}
                  />
                );
              })}
              <MoreItems
                count={needsAction.total - needsAction.items.length}
                onOpen={canViewWorkflows ? opener(workflowsPath({ tab: "attention" })) : null}
              />
            </PanelSection>
          )}
          {running.total > 0 && (
            <PanelSection title={t("notifications.running")}>
              {running.items.map((entry) => (
                <RunningEntry key={`run-${entry.run.id}`} entry={entry} onOpen={opener(runningPath(entry, canView))} />
              ))}
              <MoreItems
                count={running.total - running.items.length}
                onOpen={canViewWorkflows ? opener(workflowsPath()) : null}
              />
            </PanelSection>
          )}
          {news.total > 0 && (
            <PanelSection
              title={t("notifications.news")}
              error={errors.news}
              action={
                <SectionAction
                  label={t("notifications.clearAll")}
                  busy={busy.news !== undefined}
                  disabled={readOnly}
                  onClick={() => void clearNews()}
                />
              }
            >
              {news.items.map((item) => {
                const key = `news-${item.id}`;
                return (
                  <NewsEntry
                    key={key}
                    item={item}
                    unread={highlighted.has(item.id)}
                    readOnly={readOnly}
                    busy={busy[key] !== undefined}
                    error={errors[key]}
                    onOpen={opener(newsPath(item, canView))}
                    onDismiss={() => void dismiss(item)}
                  />
                );
              })}
              <MoreItems count={news.total - news.items.length} onOpen={null} />
            </PanelSection>
          )}
        </div>
        {canViewWorkflows && (
          <div className="shrink-0 border-t p-1.5">
            <button
              type="button"
              className="flex h-11 w-full items-center justify-center gap-2 rounded-md text-sm font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:bg-muted sm:h-9"
              onClick={opener(workflowsPath()) ?? undefined}
            >
              <Activity className="h-4 w-4" />
              {t("notifications.openActivity")}
            </button>
          </div>
        )}
      </div>
    </HeaderPopover>
  );
}

function PanelSection({
  title,
  action,
  error,
  children,
}: {
  title: string;
  action?: ReactNode;
  error?: string;
  children: ReactNode;
}) {
  const headingId = useId();
  return (
    <section aria-labelledby={headingId}>
      <div className="flex min-h-8 items-center justify-between gap-2 px-2">
        <h3 id={headingId} className="text-xs font-medium text-muted-foreground">
          {title}
        </h3>
        {action}
      </div>
      {error && (
        <p role="alert" className="px-2 pb-1.5 text-xs text-error-foreground">
          {error}
        </p>
      )}
      <ul className="space-y-0.5">{children}</ul>
    </section>
  );
}

/** Acts on every entry of a section, from its heading. */
function SectionAction({
  label,
  busy,
  disabled,
  onClick,
}: {
  label: string;
  busy: boolean;
  disabled: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      variant="ghost"
      size="sm"
      className="touch-target text-muted-foreground hover:text-foreground"
      aria-busy={busy}
      disabled={disabled || busy}
      onClick={onClick}
    >
      {busy && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
      {label}
    </Button>
  );
}

function MoreItems({ count, onOpen }: { count: number; onOpen: (() => void) | null }) {
  const { t } = useTranslation();
  if (count <= 0) return null;
  if (!onOpen) {
    return <li className="px-2 py-1.5 text-xs text-muted-foreground">{t("notifications.moreItems", { count })}</li>;
  }
  return (
    <li>
      <button
        type="button"
        className="touch-target min-h-8 w-full rounded-md px-2 text-left text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        onClick={onOpen}
      >
        {t("notifications.moreInActivity", { count })}
      </button>
    </li>
  );
}

function PanelState({ loading }: { loading: boolean }) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col items-center gap-2 px-4 py-8 text-center text-sm text-muted-foreground">
      {loading ? (
        <Loader2 className="h-5 w-5 animate-spin" aria-label={t("common.loading")} />
      ) : (
        <span className="grid h-10 w-10 place-items-center rounded-full bg-muted">
          <Inbox className="h-5 w-5" />
        </span>
      )}
      {!loading && t("notifications.empty")}
    </div>
  );
}
