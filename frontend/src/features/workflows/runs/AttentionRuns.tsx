import { Loader2, RotateCcw } from "lucide-react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import type { WorkflowRun } from "@/lib/api";

import { canRetryRun } from "../runFailure";
import { canDismissRun, Pager, RunListItem } from "./RunListParts";
import { attentionPageSize, type AttentionRunsState } from "./useAttentionRuns";

/**
 * Runs that wait for a decision, a page at a time: failures nobody dealt with
 * yet, candidates to review, and metadata issues. Each says why it waits and
 * offers what can be done about it here.
 */
export function AttentionRuns({
  attention,
  readOnly,
  canSyncMetadata,
  selectedRunId,
  onSelectRun,
  onOpenRun,
}: {
  attention: AttentionRunsState;
  readOnly: boolean;
  canSyncMetadata: boolean;
  selectedRunId: number | null;
  onSelectRun: (run: WorkflowRun) => void;
  onOpenRun: (runId: number) => void;
}) {
  const { t } = useTranslation();
  const { result, pending } = attention;
  const pages = result ? Math.ceil(result.total / attentionPageSize) : 0;

  const rowActions = (run: WorkflowRun) => {
    if (readOnly) return null;
    const retryRunId = attention.retryOf(run);
    if (retryRunId !== null)
      return (
        <p role="status" className="flex flex-wrap items-center gap-x-1 text-xs text-muted-foreground">
          {t("runFailure.retryStarted", { id: retryRunId })}
          <Button size="sm" variant="ghost" onClick={() => onOpenRun(retryRunId)}>
            {t("workflowPage.viewRun")}
          </Button>
        </p>
      );
    const retrying = pending === `retry:${run.id}`;
    const dismissing = pending === `dismiss:${run.id}`;
    return (
      <>
        {canRetryRun(run) && (
          <Button
            size="sm"
            variant="outline"
            disabled={pending !== null}
            aria-busy={retrying}
            onClick={() => void attention.retry(run)}
          >
            {retrying ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RotateCcw className="h-3.5 w-3.5" />}
            {t("common.retry")}
          </Button>
        )}
        {canDismissRun(run) && (
          <Button
            size="sm"
            variant="ghost"
            disabled={pending !== null}
            aria-busy={dismissing}
            onClick={() => void attention.dismiss(run)}
          >
            {dismissing && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {t("runFailure.dismiss")}
          </Button>
        )}
      </>
    );
  };

  return (
    <div className="min-w-0 space-y-4">
      {attention.error !== null && (
        <FailureNotice
          size={result ? "line" : "area"}
          title={t("runFailure.listLoadFailed")}
          error={attention.error}
          onRetry={attention.reload}
        />
      )}
      {!result ? (
        attention.error === null && (
          <p role="status" className="px-3 py-4 text-sm text-muted-foreground">
            {t("workManagement.loading")}
          </p>
        )
      ) : result.runs.length === 0 ? (
        <p className="px-3 py-10 text-center text-sm text-muted-foreground">{t("workflowActivity.empty.attention")}</p>
      ) : (
        <ol className="divide-y border-b">
          {result.runs.map((run) => (
            <RunListItem
              key={run.id}
              run={run}
              selected={run.id === selectedRunId}
              onSelect={onSelectRun}
              canSyncMetadata={canSyncMetadata}
              explained
              actions={rowActions(run)}
            />
          ))}
        </ol>
      )}
      {result && pages > 1 && <Pager page={attention.page} pages={pages} onChange={attention.setPage} />}
    </div>
  );
}

/** Dismisses every run a dismissal can end; nothing shows while there is none. */
export function DismissAllButton({ attention, readOnly }: { attention: AttentionRunsState; readOnly: boolean }) {
  const { t } = useTranslation();
  if (readOnly || attention.dismissible === 0) return null;
  const dismissing = attention.pending === "dismiss-all";
  return (
    <Button
      size="sm"
      variant="outline"
      disabled={attention.pending !== null}
      aria-busy={dismissing}
      onClick={() => void attention.dismissAll()}
    >
      {dismissing && <Loader2 className="h-4 w-4 animate-spin" />}
      {t("runFailure.dismissAll", { count: attention.dismissible })}
    </Button>
  );
}
