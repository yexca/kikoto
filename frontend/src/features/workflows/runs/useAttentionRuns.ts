import { useState } from "react";
import { useTranslation } from "react-i18next";

import { toastFromError, useToast } from "@/components/ui/toast";
import { usePendingAction } from "@/hooks/usePendingAction";
import { formatList } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type WorkflowRun, type WorkflowRunsReviewResult } from "@/lib/api";

import { retriedAs } from "../runFailure";
import { useRunList } from "./useRunList";

export const attentionPageSize = 20;

/** How long a retry's new run may stay unlisted before its row stops waiting for it. */
const retryListingMs = 20_000;

/** A row's retry or dismissal, or the dismissal of every run. */
export type AttentionAction = `retry:${number}` | `dismiss:${number}` | "dismiss-all";

/**
 * The runs of Needs attention, a page at a time, with the actions on them: a
 * run is retried or dismissed on its row, and every run that a dismissal can
 * end at once.
 */
export function useAttentionRuns({
  enabled,
  refreshKey,
  staticDemo,
  activeRuns,
  onChanged,
}: {
  enabled: boolean;
  refreshKey: number;
  staticDemo: boolean;
  activeRuns: WorkflowRun[];
  /** A run was retried or dismissed, so other lists changed too. */
  onChanged: () => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const toast = useToast();
  const [page, setPage] = useState(1);
  const [retries, setRetries] = useState<Record<number, { runId: number; at: number }>>({});
  const { pending, run: runAction } = usePendingAction<AttentionAction>();
  const list = useRunList({
    view: "attention",
    page,
    pageSize: attentionPageSize,
    refreshKey,
    staticDemo,
    enabled,
    onPageOutOfRange: setPage,
  });
  const changed = () => {
    list.reload();
    onChanged();
  };

  /** The new run that retries this one, until it ends. */
  const retryOf = (run: WorkflowRun): number | null => {
    const started = retries[run.id];
    if (!started) return null;
    const active = activeRuns.some((item) => item.id === started.runId);
    return active || Date.now() - started.at < retryListingMs ? started.runId : null;
  };

  const retry = (run: WorkflowRun) =>
    runAction(
      `retry:${run.id}`,
      async () => {
        const runId = retriedAs(run, await api.retryWorkflowRun(run.id));
        if (runId !== null) setRetries((current) => ({ ...current, [run.id]: { runId, at: Date.now() } }));
        changed();
      },
      (error) => toast.notify(toastFromError(error, t("workflowPage.runRetryFailed"))),
    );

  const dismiss = (run: WorkflowRun) =>
    runAction(
      `dismiss:${run.id}`,
      async () => {
        await api.reviewWorkflowRun(run.id);
        changed();
      },
      (error) => toast.notify(toastFromError(error, t("runFailure.dismissFailed"))),
    );

  /** What was dismissed and what a dismissal could not end, which the shorter list does not say. */
  const dismissalSummary = (result: WorkflowRunsReviewResult) => {
    const left = [
      result.remainingCandidates > 0 && t("runFailure.remainingReview", { count: result.remainingCandidates }),
      result.remainingMetadata > 0 && t("runFailure.remainingMetadata", { count: result.remainingMetadata }),
    ].filter((item): item is string => typeof item === "string");
    return t("runFailure.dismissalSummary", {
      dismissed:
        result.reviewed > 0 ? t("runFailure.dismissed", { count: result.reviewed }) : t("runFailure.dismissedNone"),
      rest:
        result.remaining === 0
          ? t("runFailure.nothingLeft")
          : left.length > 0
            ? t("runFailure.remainingItems", { items: formatList(left, resolvedLocale) })
            : t("runFailure.remaining", { count: result.remaining }),
    });
  };

  const dismissAll = () =>
    runAction(
      "dismiss-all",
      async () => {
        const result = await api.reviewWorkflowRuns();
        toast.notify({ kind: result.reviewed > 0 ? "success" : "info", message: dismissalSummary(result) });
        changed();
      },
      (error) => toast.notify(toastFromError(error, t("runFailure.dismissFailed"))),
    );

  return {
    result: list.result,
    error: list.error,
    reload: list.reload,
    page,
    setPage,
    pending,
    /** How many runs Dismiss all would end. */
    dismissible: list.result?.dismissible ?? 0,
    retryOf,
    retry,
    dismiss,
    dismissAll,
  };
}

export type AttentionRunsState = ReturnType<typeof useAttentionRuns>;
