import type { Bell, BellNewsItem, BellRun, NotificationSummary, WorkflowNotification, WorkflowRun } from "@/lib/api";

const workflowCodes: Record<string, string> = {
  remote_fetch: "remote_work_fetch",
  remote_track: "remote_source_sync",
  metadata_onboarding: "metadata_sync",
  availability_watch_ready: "availability_watch",
  subscription_release: "creator_subscription_refresh",
};

/** The bell of a server, with what that server can do about it. */
export type PanelBell = Bell & {
  /** The server ignores several runs in one request; an older one takes them one at a time. */
  ignoresTogether: boolean;
};

/**
 * What the panel shows. A server before API level 2 sends no sections, so they
 * are read from its flat lists: it keeps no read state, and its failures are
 * runs for an account that lists those and notifications for one that does not.
 */
export function bellOf(summary: NotificationSummary): PanelBell {
  if (summary.bell) return { ...summary.bell, ignoresTogether: true };
  const listed = summary.notifications?.notifications ?? [];
  const failures = summary.attention ? summary.attention.runs.map(singleRun) : listed.filter(isFailed).map(failedRun);
  const running = summary.attention?.runningRun ? [singleRun(summary.attention.runningRun)] : [];
  const news = listed.filter((item) => item.status === "succeeded");
  return {
    needsAction: { total: summary.attention?.total ?? failures.length, items: failures },
    running: { total: summary.attention?.running ?? 0, items: running },
    news: { total: news.length, unread: 0, sequence: 0, items: news.map(readNews) },
    ignoresTogether: false,
  };
}

function isFailed(item: WorkflowNotification) {
  return item.status === "failed";
}

function singleRun(run: WorkflowRun): BellRun {
  return { run, runIds: [run.id], batchTotal: 1, batchFinished: 0, notificationId: 0 };
}

function failedRun(item: WorkflowNotification): BellRun {
  const run = {
    id: item.workflowRunId,
    workflowCode: workflowCodes[item.type] ?? "",
    status: "failed",
    subject: item.workCode,
    createdAt: item.createdAt,
    finishedAt: item.createdAt,
    summaryJson: "{}",
    pendingCandidates: 0,
    skippedNodeRuns: 0,
    skippedJobs: 0,
  } as WorkflowRun;
  return { ...singleRun(run), notificationId: item.id };
}

function readNews(item: WorkflowNotification): BellNewsItem {
  return {
    id: item.id,
    runId: item.workflowRunId,
    type: item.type,
    workflowCode: workflowCodes[item.type] ?? "",
    subject: item.workCode,
    count: 0,
    fileSourceId: item.fileSourceId,
    createdAt: item.createdAt,
    unread: false,
  };
}

/** What waits for a person's decision in a run, which a retry or an ignore does not settle. */
export function reviewCounts(run: WorkflowRun) {
  return {
    items: run.pendingCandidates ?? 0,
    metadata: run.pendingMetadata ?? 0,
  };
}

/** Whether ignoring the run takes it off the list; pending decisions and retryable metadata failures stay. */
export function canIgnoreRun(run: WorkflowRun) {
  return (run.pendingCandidates ?? 0) === 0 && (run.pendingFailedMetadata ?? 0) === 0;
}
