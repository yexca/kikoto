import { Loader2 } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { toastFromError, useToast } from "@/components/ui/toast";
import { usePendingAction } from "@/hooks/usePendingAction";
import { api, type WorkflowRunDetail } from "@/lib/api";
import { openMetadataIssues } from "@/lib/metadataMaintenance";
import { cn } from "@/lib/tailwindClassNames";
import { openWorkflowPath } from "@/lib/workflowLinks";

import {
  canRetryRun,
  failureSettings,
  retriedAs,
  runFailureAdvice,
  runFailureReason,
  runStepName,
  splitFailedSteps,
  type FailureSettings,
} from "./runFailure";
import { workflowCopy } from "./workflowPageModel";

const settingsLabels: Record<FailureSettings, string> = {
  sources: "runFailure.openSources",
  proxy: "runFailure.openProxy",
  storage: "runFailure.openStorage",
  services: "runFailure.openServices",
  limits: "runFailure.openLimits",
  cleanup: "runFailure.openCleanup",
};

/**
 * The outcome of a run that failed or did not finish everything: why, at which
 * step, what to do about it, and the actions that do it. Without a known
 * reason the step's own error text stands in for it.
 */
export function RunConclusion({
  run,
  readOnly,
  canSyncMetadata,
  settingsPath,
  onRunAction,
  onOpenRun,
}: {
  run: WorkflowRunDetail;
  readOnly: boolean;
  canSyncMetadata: boolean;
  /** The address of a settings page, or null when the viewer cannot open it. */
  settingsPath: (settings: FailureSettings) => string | null;
  onRunAction: () => Promise<void>;
  onOpenRun: (runId: number) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { pending, run: runAction } = usePendingAction<"retry">();
  const [startedRunId, setStartedRunId] = useState<number | null>(null);
  const failed = run.status === "failed";
  const reason = runFailureReason(run, t);
  const [step] = splitFailedSteps(run.nodeRuns).failed;
  const stepError = reason ? "" : (step?.errorMessage ?? "");
  // The item that waits for a review offers its own retry and source settings.
  const actsOnItem = run.failureCode === "source_address_blocked" && run.pendingCandidates > 0;
  const settings = actsOnItem ? null : failureSettings(run);
  const path = settings && settingsPath(settings);
  const retryable = canRetryRun(run) && !readOnly && !actsOnItem && startedRunId === null;
  const metadataIssues = canSyncMetadata && (run.metadataIssues?.pending ?? 0) > 0;
  const facts = [
    step &&
      t(failed ? "runFailure.failedStep" : "runFailure.partialStep", { step: runStepName(run.workflowCode, step, t) }),
    run.failureCount > 1 && t("runFailure.repeated", { count: run.failureCount }),
    run.pendingCandidates > 0 && t("runFailure.review", { count: run.pendingCandidates }),
    (run.metadataIssues?.pending ?? 0) > 0 &&
      t("workflowActivity.metadataCount", { count: run.metadataIssues?.pending ?? 0 }),
  ].filter(Boolean);

  const retry = () =>
    runAction(
      "retry",
      async () => {
        const result = await api.retryWorkflowRun(run.id);
        setStartedRunId(retriedAs(run, result));
        await onRunAction();
      },
      (error) => toast.notify(toastFromError(error, workflowCopy("runRetryFailed"))),
    );

  return (
    <section
      aria-label={t("runFailure.label")}
      className={cn(
        "min-w-0 space-y-3 rounded-lg border px-3.5 py-3",
        failed ? "border-error-border bg-error-surface" : "border-warning-border bg-warning-surface",
      )}
    >
      <div className="space-y-1">
        <p className={cn("text-sm font-semibold", failed ? "text-error-foreground" : "text-warning-foreground")}>
          {reason || t(failed ? "runFailure.failed" : "runFailure.partial")}
        </p>
        {facts.length > 0 && <p className="break-words text-sm">{facts.join(" · ")}</p>}
        {stepError && (
          <p className="app-scrollbar max-h-40 overflow-y-auto whitespace-pre-line break-words text-sm [overflow-wrap:anywhere]">
            {stepError}
          </p>
        )}
        {reason && <p className="text-sm text-muted-foreground">{runFailureAdvice(run, t)}</p>}
      </div>
      {startedRunId !== null && (
        <p role="status" className="flex flex-wrap items-center gap-x-2 text-sm">
          {t("runFailure.retryStarted", { id: startedRunId })}
          <Button size="sm" variant="ghost" onClick={() => onOpenRun(startedRunId)}>
            {t("workflowPage.viewRun")}
          </Button>
        </p>
      )}
      {(retryable || path || metadataIssues) && (
        <div className="flex flex-wrap gap-2">
          {retryable && (
            <Button size="sm" disabled={pending !== null} aria-busy={pending !== null} onClick={() => void retry()}>
              {pending && <Loader2 className="h-4 w-4 animate-spin" />}
              {workflowCopy("retry")}
            </Button>
          )}
          {metadataIssues && (
            <Button size="sm" variant="outline" onClick={() => openMetadataIssues(run.id)}>
              {t("metadataIssues.openIssues")}
            </Button>
          )}
          {settings && path && (
            <Button size="sm" variant="outline" onClick={() => openWorkflowPath(path)}>
              {t(settingsLabels[settings])}
            </Button>
          )}
        </div>
      )}
    </section>
  );
}
