import type { TFunction } from "i18next";

import type { BellNewsItem, BellRun } from "@/lib/api";
import { runFailureReason } from "@/features/workflows/runFailure";

import { reviewCounts } from "./bellModel";

type Task = { workflowCode: string; subject?: string; total?: number };

/**
 * A task by what it does, never by its run number: of one subject, or of the
 * several runs one request queued. A workflow without a name of its own is a
 * background task.
 */
export function taskName({ workflowCode, subject = "", total = 1 }: Task, t: TFunction): string {
  const known = t(`notifications.tasks.${workflowCode}.name`, { defaultValue: "" }) !== "";
  const key = `notifications.tasks.${known ? workflowCode : "other"}`;
  const name = t(`${key}.name`);
  if (total > 1) {
    return t(`${key}.many`, { total, defaultValue: "" }) || t("notifications.taskBatch", { name, total });
  }
  return (subject && t(`${key}.one`, { subject, defaultValue: "" })) || name;
}

/** A code such as RJ00000001 stands apart from the Chinese characters after it. */
function spaced(text: string) {
  return text.replace(/([0-9A-Za-z])(?=\p{Script=Han})/gu, "$1 ");
}

function batchTask({ run, runIds }: BellRun, total: number, t: TFunction) {
  return taskName({ workflowCode: run.workflowCode, subject: run.subject, total: Math.max(total, runIds.length) }, t);
}

export function needsActionTitle(entry: BellRun, t: TFunction) {
  const { run, runIds } = entry;
  const task = batchTask(entry, runIds.length, t);
  if (run.status === "failed") {
    const total = run.failureCount ?? 0;
    return spaced(
      runIds.length === 1 && total > 1
        ? t("notifications.failedRepeatedly", { task, total })
        : t("notifications.failed", { task }),
    );
  }
  return spaced(t(run.status === "partial" ? "notifications.partlyFailed" : "notifications.needsReview", { task }));
}

/** Why the entry needs someone. The reason of several failures names the work it belongs to. */
export function needsActionReason({ run, runIds }: BellRun, t: TFunction) {
  const reason = run.status === "failed" || run.status === "partial" ? runFailureReason(run, t) : "";
  const named = reason && runIds.length > 1 && run.subject;
  const counts = reviewCounts(run);
  return [
    named ? t("notifications.reasonOf", { subject: run.subject, reason }) : reason,
    counts.items > 0 && t("notifications.reviewItems", { count: counts.items }),
    counts.metadata > 0 && t("notifications.metadataIssues", { count: counts.metadata }),
  ]
    .filter(Boolean)
    .join(" · ");
}

export function runningTitle(entry: BellRun, t: TFunction) {
  return batchTask(entry, entry.batchTotal, t);
}

export function newsTitle(item: BellNewsItem, t: TFunction) {
  const { subject: workCode, count: total } = item;
  switch (item.type) {
    case "metadata_onboarding":
      return t("metadataOnboarding.succeeded");
    case "subscription_release":
      if (total === 1) return t("notifications.releaseOne", { workCode });
      return total > 1 ? t("notifications.releases", { total }) : t("notifications.releasesIncluding", { workCode });
    case "availability_watch_ready":
      if (total === 1) return t("notifications.availableOne", { workCode });
      return total > 1 ? t("notifications.available", { total }) : t("notifications.availableIncluding", { workCode });
    default:
      return spaced(
        t("notifications.finished", {
          task: taskName({ workflowCode: item.workflowCode, subject: item.subject, total }, t),
        }),
      );
  }
}
