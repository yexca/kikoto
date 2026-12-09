import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { toastFromError, useToast } from "@/components/ui/toast";
import { isActiveWorkflowStatus, useWorkflowRunWatcher } from "@/hooks/useWorkflowRunWatcher";
import { api, type MediaCleanupMode } from "@/lib/api";
import { openWorkflowRun } from "@/lib/workflowLinks";

export type { MediaCleanupMode } from "@/lib/api";

export type MediaDeleteTarget = {
  kind: "cache" | "local" | "local_root";
  locationId: number;
  folderId?: number;
  expectedPath?: string;
  workId: number;
  title: string;
  path: string;
  sizeBytes: number | null;
};

export type MediaCleanupCompletion = {
  runId: number;
  mode: MediaCleanupMode;
  partial: boolean;
  workForgotten: boolean;
};

export function useMediaCleanupWorkflow({
  onAccepted,
  onCompleted,
}: {
  onAccepted: () => void;
  onCompleted: (completion: MediaCleanupCompletion) => Promise<void>;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [activeRunId, setActiveRunId] = useState<number | null>(null);
  const watchedRun = useWorkflowRunWatcher(activeRunId);

  useEffect(() => {
    const run = watchedRun.run;
    if (!run || !activeRunId || isActiveWorkflowStatus(run.status)) return;
    setActiveRunId(null);
    if (run.status === "succeeded" || run.status === "partial") {
      const summary = parseCleanupSummary(run.summaryJson);
      const mode: MediaCleanupMode = summary.mode === "files_and_forget_work" ? "files_and_forget_work" : "files_only";
      const workForgotten = Boolean(
        summary.work_forgotten === true ||
        (typeof summary.forgotten_family_count === "number" && summary.forgotten_family_count > 0),
      );
      const completion: MediaCleanupCompletion = {
        runId: run.id,
        mode,
        partial: run.status === "partial",
        workForgotten,
      };
      if (completion.partial) {
        toast.notify({
          kind: "warning",
          message: t("libraryDetail.mediaCleanup.partial", { runId: run.id }),
          actionLabel: t("notifications.openActivity"),
          onAction: () => openWorkflowRun(run.id),
        });
      } else if (workForgotten) {
        toast.success(t("libraryDetail.mediaCleanup.forgotten", { runId: run.id }));
      } else {
        toast.success(t("libraryDetail.mediaCleanup.deleted", { runId: run.id }));
      }
      void (async () => {
        try {
          await onCompleted(completion);
        } catch (error) {
          toast.notify(toastFromError(error, t("libraryDetail.mediaCleanup.refreshFailed")));
        }
      })();
      return;
    }
    toast.notify({
      kind: "error",
      message: t("libraryDetail.mediaCleanup.runEnded", {
        runId: run.id,
        status: t(`workflowActivity.status.${run.status}`, run.status),
      }),
      actionLabel: t("notifications.openActivity"),
      onAction: () => openWorkflowRun(run.id),
    });
  }, [activeRunId, onCompleted, t, toast, watchedRun.run]);

  const submit = async (targets: MediaDeleteTarget[], mode: MediaCleanupMode = "files_only") => {
    if (targets.length === 0) return;
    setIsSubmitting(true);
    try {
      const orderedTargets = [
        ...targets.filter((target) => target.kind !== "local_root"),
        ...targets.filter((target) => target.kind === "local_root"),
      ];
      const result = await api.cleanupMediaLocations(
        orderedTargets.map(({ kind, locationId, folderId, expectedPath }) => ({
          kind,
          locationId,
          ...(folderId ? { folderId } : {}),
          ...(expectedPath ? { expectedPath } : {}),
        })),
        mode,
      );
      setActiveRunId(result.runId);
      onAccepted();
      toast.notify({
        kind: "success",
        message: t(
          mode === "files_and_forget_work"
            ? "libraryDetail.mediaCleanup.queuedForget"
            : "libraryDetail.mediaCleanup.queued",
          { count: targets.length, runId: result.runId },
        ),
        actionLabel: t("notifications.openActivity"),
        onAction: () => openWorkflowRun(result.runId),
      });
    } catch (error) {
      toast.notify(toastFromError(error, t("libraryDetail.mediaCleanup.submitFailed")));
    } finally {
      setIsSubmitting(false);
    }
  };

  return {
    activeRunId,
    isBusy: isSubmitting || Boolean(activeRunId),
    isSubmitting,
    runStatus: watchedRun.run?.status ?? "queued",
    submit,
  };
}

function parseCleanupSummary(raw: string): Record<string, unknown> {
  try {
    const parsed: unknown = JSON.parse(raw || "{}");
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}
