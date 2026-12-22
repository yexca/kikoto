import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { useToast } from "@/components/ui/toast";
import { api, type RemoteTrackRunStatus } from "@/lib/api";
import { createEffectScope } from "@/lib/effectScope";
import {
  REMOTE_TRACK_CREATED_EVENT,
  REMOTE_TRACK_TERMINAL_EVENT,
  type RemoteTrackCreatedDetail,
  type RemoteTrackTerminalDetail,
} from "@/lib/remoteTrackWorkflows";
import { openWorkflowRun } from "@/lib/workflowLinks";

export function RemoteTrackWorkflowBridge() {
  const [runs, setRuns] = useState<Record<number, RemoteTrackCreatedDetail>>({});

  useEffect(() => {
    const addRun = (event: Event) => {
      const detail = (event as CustomEvent<RemoteTrackCreatedDetail>).detail;
      if (!detail?.runId) return;
      setRuns((current) => ({ ...current, [detail.runId]: detail }));
    };
    window.addEventListener(REMOTE_TRACK_CREATED_EVENT, addRun);
    return () => window.removeEventListener(REMOTE_TRACK_CREATED_EVENT, addRun);
  }, []);

  const removeRun = useCallback((runId: number) => {
    setRuns((current) => {
      if (!(runId in current)) return current;
      const next = { ...current };
      delete next[runId];
      return next;
    });
  }, []);

  return Object.values(runs).map((detail) => (
    <RemoteTrackWorkflowObserver key={detail.runId} detail={detail} onDone={removeRun} />
  ));
}

function RemoteTrackWorkflowObserver({
  detail,
  onDone,
}: {
  detail: RemoteTrackCreatedDetail;
  onDone: (runId: number) => void;
}) {
  const toast = useToast();
  const auth = useAuth();
  const { hasPermission } = auth;
  const { t } = useTranslation();
  const [run, setRun] = useState<RemoteTrackRunStatus | null>(null);
  const handled = useRef(false);

  useEffect(() => {
    const scope = createEffectScope();
    const poll = (delayMs?: number) =>
      scope.load(
        (signal) => api.getRemoteTrackRunStatus(detail.runId, signal),
        {
          onSuccess: (next) => {
            setRun(next);
            if (next.status === "queued" || next.status === "running") poll(document.hidden ? 10_000 : 1_500);
          },
          onError: () => poll(5_000),
        },
        { delayMs },
      );
    poll();
    return scope.cancel;
  }, [detail.runId]);

  useEffect(() => {
    if (!run || handled.current || run.status === "queued" || run.status === "running") return;
    handled.current = true;
    const summary = parseRemoteTrackSummary(run.summaryJson);
    const succeeded = run.status === "succeeded" || run.status === "partial";
    const primaryCode = summary.primaryCode || detail.primaryCode || detail.requestedCode;
    const terminal: RemoteTrackTerminalDetail = {
      ...detail,
      status: run.status,
      primaryCode,
      workId: summary.workId,
      fileSourceId: summary.fileSourceId || detail.sourceId,
    };
    const canOpenActivity = !auth.demoMode && hasPermission("workflows:run");
    toast.notify({
      kind: succeeded ? "success" : "error",
      message: succeeded
        ? t("workflows.trackCompleted", { id: run.runId, primaryCode })
        : t("workflows.trackFailed", { id: run.runId, primaryCode }),
      actionLabel: canOpenActivity ? t("workflowPage.viewRun") : undefined,
      onAction: canOpenActivity ? () => openWorkflowRun(run.runId) : undefined,
    });
    window.dispatchEvent(new CustomEvent<RemoteTrackTerminalDetail>(REMOTE_TRACK_TERMINAL_EVENT, { detail: terminal }));
    onDone(detail.runId);
  }, [auth.demoMode, detail, hasPermission, onDone, run, t, toast]);

  return null;
}

function parseRemoteTrackSummary(raw: string) {
  let value: Record<string, unknown> = {};
  try {
    const parsed = JSON.parse(raw || "{}");
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) value = parsed as Record<string, unknown>;
  } catch {
    value = {};
  }
  const workId = Number(value.work_id);
  const fileSourceId = Number(value.source_id);
  return {
    workId: Number.isInteger(workId) && workId > 0 ? workId : null,
    fileSourceId: Number.isInteger(fileSourceId) && fileSourceId > 0 ? fileSourceId : 0,
    primaryCode: typeof value.primary_code === "string" ? value.primary_code.trim().toUpperCase() : "",
  };
}
