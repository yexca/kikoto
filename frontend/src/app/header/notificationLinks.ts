import type { BellNewsItem, BellRun } from "@/lib/api";
import { metadataIssuesURL, metadataSyncResultURL } from "@/lib/metadataMaintenance";
import { workflowRunPath, workflowsPath } from "@/lib/workflowLinks";

type CanView = (permission: string) => boolean;

/** Workflows whose subject is a work code; the others name a circle, a voice actor, or a source. */
const workWorkflows = new Set([
  "remote_work_fetch",
  "remote_source_sync",
  "ai_translation",
  "llm_translation",
  "asr_transcription",
  "media_cache",
  "work_folder_edit",
  "local_media_delete",
  "metadata_family_sync",
]);

function workPath(workflowCode: string, subject: string | undefined) {
  return subject && workWorkflows.has(workflowCode) ? `/${encodeURIComponent(subject)}` : null;
}

/** Where an entry that needs attention can be settled; a run opens in the list that holds it too. */
export function needsActionPath({ run }: BellRun, canView: CanView): string | null {
  if (run.workflowCode === "ai_translation" && canView("library:write")) return "/translation?view=attention";
  if (run.workflowCode === "asr_transcription" && run.subject) return `/${encodeURIComponent(run.subject)}?view=local`;
  const canViewRuns = canView("workflows:run");
  const hasIssues = (run.pendingMetadata ?? 0) > 0 || (run.workflowCode === "metadata_sync" && !canViewRuns);
  if (hasIssues && canView("metadata:sync")) return metadataIssuesURL(canViewRuns ? run.id : undefined);
  return canViewRuns ? workflowRunPath(run.id, "attention") : workPath(run.workflowCode, run.subject);
}

/** A running entry opens its run, which no list of ended runs holds, or the list of what runs for a batch. */
export function runningPath({ run, batchTotal }: BellRun, canView: CanView): string | null {
  const canViewRuns = canView("workflows:run");
  if (batchTotal > 1) return canViewRuns ? workflowsPath() : null;
  return canViewRuns ? workflowRunPath(run.id) : workPath(run.workflowCode, run.subject);
}

export function newsPath(item: BellNewsItem, canView: CanView): string | null {
  const canViewRuns = canView("workflows:run");
  if (item.type === "subscription_release") return "/discover";
  if (item.type === "availability_watch_ready") {
    return canViewRuns ? `/discover?view=watch&dialog=ready&run=${item.runId}` : null;
  }
  if (item.type === "metadata_onboarding" || item.workflowCode === "metadata_sync") {
    if (canViewRuns) return workflowRunPath(item.runId, "history");
    return canView("metadata:sync") ? metadataSyncResultURL(item.runId, false, false) : null;
  }
  if (item.count > 1) return canViewRuns ? workflowsPath({ tab: "history" }) : null;
  const work = workPath(item.workflowCode, item.subject);
  if (work && item.workflowCode === "remote_source_sync") {
    return `${work}?view=tracked${item.fileSourceId ? `&trackedSource=${item.fileSourceId}` : ""}`;
  }
  if (work) return item.workflowCode === "remote_work_fetch" ? `${work}?view=local` : work;
  return canViewRuns ? workflowRunPath(item.runId, "history") : null;
}
