import { afterEach, describe, expect, it, vi } from "vitest";

vi.hoisted(() => {
  (globalThis as typeof globalThis & { __APP_VERSION__: string }).__APP_VERSION__ = "test";
});

import { bellOf } from "@/app/header/bellModel";
import { needsActionPath, newsPath, runningPath } from "@/app/header/notificationLinks";
import { needsActionReason, needsActionTitle, newsTitle, runningTitle } from "@/app/header/notificationText";
import i18n, { ensureUiLocale } from "@/i18n";
import type { BellNewsItem, BellRun, NotificationSummary, WorkflowRun } from "@/lib/api";

function entry(run: Partial<WorkflowRun>, overrides: Partial<BellRun> = {}): BellRun {
  return {
    run: { id: 7, workflowCode: "remote_work_fetch", status: "failed", subject: "RJ00000097", ...run } as WorkflowRun,
    runIds: [7],
    batchTotal: 1,
    batchFinished: 0,
    notificationId: 1,
    ...overrides,
  };
}

function message(overrides: Partial<BellNewsItem>): BellNewsItem {
  return {
    id: 1,
    runId: 7,
    type: "workflow_run",
    workflowCode: "remote_work_fetch",
    subject: "RJ00000097",
    count: 1,
    fileSourceId: null,
    createdAt: "2026-01-02T03:04:05Z",
    unread: true,
    ...overrides,
  };
}

const allows =
  (...permissions: string[]) =>
  (permission: string) =>
    permissions.includes(permission);

describe("notification titles", () => {
  afterEach(async () => {
    await i18n.changeLanguage("en");
  });

  it("say what happened to which task", async () => {
    await ensureUiLocale("zh-Hans");
    await i18n.changeLanguage("zh-Hans");
    const { t } = i18n;
    expect(needsActionTitle(entry({}), t)).toBe("获取 RJ00000097 失败");
    expect(needsActionTitle(entry({ failureCount: 3 }), t)).toBe("获取 RJ00000097 连续失败 3 次");
    expect(needsActionTitle(entry({}, { runIds: [7, 6, 5] }), t)).toBe("获取 3 部作品失败");
    expect(runningTitle(entry({ status: "running" }, { batchTotal: 12 }), t)).toBe("获取 12 部作品");
    expect(newsTitle(message({ type: "subscription_release", count: 4 }), t)).toBe("订阅有 4 部新作");
    expect(newsTitle(message({ workflowCode: "database_backup", subject: "" }), t)).toBe("备份数据库完成");
  });

  it("never show a workflow code or number, even of a workflow without a name", () => {
    const run = { workflowCode: "synthetic_future_workflow", subject: "private/path", displayName: "Internal name" };
    expect(needsActionTitle(entry(run), i18n.t)).toBe("Background task failed");
    expect(newsTitle(message({ workflowCode: "dlsite_popular_collection", subject: "", count: 2 }), i18n.t)).toBe(
      "DLsite rankings update (2) finished",
    );
  });

  it("give the cause and what waits for a decision, not the steps a failure left out", () => {
    const failed = { failureCode: "source_unreachable", skippedNodeRuns: 2, skippedJobs: 1 };
    expect(needsActionReason(entry(failed), i18n.t)).toBe("The source did not respond.");
    expect(needsActionReason(entry({ ...failed, pendingCandidates: 2 }), i18n.t)).toBe(
      "The source did not respond. · 2 to review",
    );
  });
});

describe("notification links", () => {
  it("open an ended run in the list that holds it, and a running one on its own", () => {
    const operator = allows("workflows:run", "metadata:sync");
    expect(needsActionPath(entry({}), operator)).toBe("/workflows?tab=attention&run=7");
    expect(newsPath(message({ workflowCode: "database_backup", subject: "" }), operator)).toBe(
      "/workflows?tab=history&run=7",
    );
    expect(newsPath(message({ workflowCode: "metadata_sync", subject: "" }), operator)).toBe(
      "/workflows?tab=history&run=7",
    );
    expect(runningPath(entry({ status: "running" }), operator)).toBe("/workflows?run=7");
  });

  it("lead only to pages the viewer may open", () => {
    const failed = entry({});
    expect(needsActionPath(failed, allows())).toBe("/RJ00000097");
    const translation = entry({ workflowCode: "ai_translation" });
    expect(needsActionPath(translation, allows("library:write"))).toBe("/translation?view=attention");
    expect(needsActionPath(translation, allows())).toBe("/RJ00000097");
    const metadata = entry({ workflowCode: "metadata_sync", subject: "", pendingMetadata: 2 });
    expect(needsActionPath(metadata, allows("metadata:sync", "workflows:run"))).toBe(
      "/metadata?reason=metadata&metadataRun=7",
    );
    expect(needsActionPath(metadata, allows("metadata:sync"))).toBe("/metadata?reason=metadata");
    expect(needsActionPath(entry({ workflowCode: "database_backup", subject: "" }), allows())).toBeNull();

    expect(newsPath(message({ type: "availability_watch_ready" }), allows())).toBeNull();
    expect(newsPath(message({ count: 5 }), allows())).toBeNull();
    expect(newsPath(message({ workflowCode: "remote_source_sync", fileSourceId: 3 }), allows())).toBe(
      "/RJ00000097?view=tracked&trackedSource=3",
    );
    // A source name is not a work code.
    expect(newsPath(message({ workflowCode: "source_presence_check", subject: "Example" }), allows())).toBeNull();
  });
});

describe("a server without the bell's sections", () => {
  it("still has its failures listed once and its messages as read", () => {
    const row = { workId: null, fileSourceId: null, message: "", createdAt: "2026-01-02T03:04:05Z" };
    const summary: NotificationSummary = {
      unreadCount: 2,
      notifications: {
        notifications: [
          { ...row, id: 2, workflowRunId: 8, type: "remote_fetch", status: "failed", workCode: "RJ00000098" },
          { ...row, id: 1, workflowRunId: 7, type: "remote_fetch", status: "succeeded", workCode: "RJ00000097" },
        ],
        page: 1,
        pageSize: 50,
        total: 2,
        totalPages: 1,
        clearableTotal: 1,
      },
      attention: null,
    };
    const bell = bellOf(summary);
    expect(bell.needsAction.items.map((item) => needsActionTitle(item, i18n.t))).toEqual([
      "Fetch of RJ00000098 failed",
    ]);
    expect(bell.news).toMatchObject({ total: 1, unread: 0 });
    const run = entry({ id: 8, subject: "RJ00000098" }).run;
    const operator = bellOf({ ...summary, attention: { total: 1, runs: [run], running: 0, runningRun: null } });
    expect(operator.needsAction).toMatchObject({ total: 1, items: [{ runIds: [8] }] });
    expect(operator.news.total).toBe(1);
  });
});
