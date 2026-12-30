import type { TFunction } from "i18next";

import type { WorkflowNodeRun, WorkflowRun, WorkflowRunDetail } from "@/lib/api";

/**
 * Why a run failed or did not finish everything, in one sentence. Empty when
 * the server does not know the reason, as for runs older than failure codes,
 * and for a code this client does not know.
 */
export function runFailureReason(run: WorkflowRun, t: TFunction): string {
  return run.failureCode ? t(`runFailure.reasons.${run.failureCode}`, { defaultValue: "" }) : "";
}

/** What to do about the reason; empty when the reason is not known. */
export function runFailureAdvice(run: WorkflowRun, t: TFunction): string {
  return run.failureCode ? t(`runFailure.advice.${run.failureCode}`, { defaultValue: "" }) : "";
}

/** Workflows whose failed runs a server before API level 2 retries. */
const retryableBeforeLevel2 = new Set([
  "local_library_scan",
  "local_media_index",
  "metadata_sync",
  "remote_work_fetch",
  "media_cache",
  "media_cache_cleanup",
  "media_location_cleanup",
  "media_cleanup_forget_work",
  "work_folder_edit",
  "local_media_delete",
  "local_location_cleanup",
  "source_presence_check",
]);

/**
 * Whether the viewer can retry the run. The server decides it, by the same
 * checks a retry makes. A server before API level 2 does not say, so there the
 * workflow decides, and only in the run's details, which carry whether the
 * viewer may manage the run.
 */
export function canRetryRun(run: WorkflowRun | WorkflowRunDetail): boolean {
  if (run.canRetry !== undefined) return run.canRetry;
  if (!("nodeRuns" in run) || run.canManage === false || !retryableBeforeLevel2.has(run.workflowCode)) return false;
  return (
    run.status === "failed" ||
    (run.status === "partial" && run.workflowCode === "remote_work_fetch" && run.pendingCandidates > 0)
  );
}

/** The run that a retry started; null when the retry continues the same run. */
export function retriedAs(run: WorkflowRun, result: { newRunId?: number }): number | null {
  return result.newRunId && result.newRunId !== run.id ? result.newRunId : null;
}

export function endedWithFailure(run: Pick<WorkflowRun, "status">) {
  return run.status === "failed" || run.status === "partial";
}

/** Where the cause of a failure is set up. */
export type FailureSettings = "sources" | "proxy" | "storage" | "services" | "limits" | "cleanup";

/** Workflows whose source is DLsite, which is reached through the proxy settings rather than set up as a source. */
const providerWorkflows = new Set([
  "circle_metadata_refresh",
  "dlsite_popular_collection",
  "metadata_family_sync",
  "metadata_genre_names",
  "metadata_sync",
  "series_catalog_sync",
  "shown_works_metadata_sync",
]);

/** Workflows that read DLsite and file sources, so an unanswered request may be either's. */
const mixedWorkflows = new Set(["availability_watch", "circle_catalog_sync", "creator_subscription_refresh"]);

export function failureSettings(run: Pick<WorkflowRun, "failureCode" | "workflowCode">): FailureSettings | null {
  switch (run.failureCode) {
    case "source_unreachable":
    case "source_access_denied":
      if (mixedWorkflows.has(run.workflowCode)) return null;
      return providerWorkflows.has(run.workflowCode) ? "proxy" : "sources";
    case "source_misconfigured":
    case "source_address_blocked":
      return "sources";
    case "storage_offline":
    case "storage_access_denied":
    case "storage_not_configured":
      return "storage";
    case "disk_full":
      return "cleanup";
    case "download_too_large":
      return "limits";
    case "service_not_ready":
    case "service_rejected":
    case "service_no_result":
    case "policy_blocked":
      return "services";
    default:
      return null;
  }
}

/**
 * A step's name in the viewer's language. Only the steps of built-in
 * workflows are translated: the steps of a custom one carry the names its
 * owner gave them, which stay, as does the name of a step this client does
 * not know.
 */
export function runStepName(
  workflowCode: string,
  node: Pick<WorkflowNodeRun, "nodeId" | "nodeType" | "displayName">,
  t: TFunction,
): string {
  const name = node.displayName || node.nodeId;
  if (!t(`workflowPage.builtInDefinitions.${workflowCode}.name`, { defaultValue: "" })) return name;
  return t(`runSteps.special.${workflowCode}_${node.nodeId}`, {
    defaultValue: t(`runSteps.names.${node.nodeType}`, { defaultValue: name }),
  });
}

/** The server's own text about a step; empty where the step's status already says it. */
export function stepServerMessage(node: Pick<WorkflowNodeRun, "status" | "errorMessage">): string {
  if (node.status === "skipped") return "";
  return node.status === "cancelled" && node.errorMessage === "cancelled manually" ? "" : node.errorMessage;
}

/**
 * The steps that did not succeed, in order, apart from the rest. A run that
 * stops records its error on the step it stopped at and on every step it did
 * not reach, so a step that repeats an earlier one's error is not a failure of
 * its own, and neither is a skipped one.
 */
export function splitFailedSteps(nodeRuns: WorkflowNodeRun[]) {
  const ordered = [...nodeRuns].sort((left, right) => left.position - right.position || left.id - right.id);
  const errors = new Set<string>();
  const failed = ordered.filter((node) => {
    if (node.status === "skipped") return false;
    if (!endedWithFailure(node) && !node.errorMessage) return false;
    if (node.errorMessage && errors.has(node.errorMessage)) return false;
    errors.add(node.errorMessage);
    return true;
  });
  return { ordered, failed, others: ordered.filter((node) => !failed.includes(node)) };
}
