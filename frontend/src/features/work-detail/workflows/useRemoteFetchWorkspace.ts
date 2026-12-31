import { useCallback, useMemo, useRef, useState } from "react";
import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { REMOTE_FETCH_PERMISSIONS, usePermissionGate } from "@/auth/usePermissionGate";
import { toastFromError, useToast } from "@/components/ui/toast";
import { buildRemoteTree, emptyTree, remoteSelectablePaths } from "@/features/work-detail/media/mediaTreeModel";
import {
  createRemoteFetchDraft,
  createDemoRemoteFetchPlan,
  formatRemoteFetchPreparation,
  remoteDetailActionCode,
  remoteFetchEditionRemoteCode,
  remoteFetchNeedsPlan,
  remoteFetchPlanKey,
  remoteFetchReadiness,
  selectRemoteFetchEdition,
  withRemoteFetchPlan,
  type FetchIntent,
  type RemoteFetchDraft,
} from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";
import { useDebouncedRequest } from "@/hooks/useDebouncedRequest";
import { api, type RemoteFetchFileDecision, type RemoteWorkSavePlan, type RemoteWorkSaveResult } from "@/lib/api";
import { fetchDestinationCode, fetchSubmissionFailure, librarySettingsPath } from "@/lib/fetchDestination";
import { filterRemoteFetchPaths } from "@/lib/remoteFetchFilters";
import { naturalNameCompare } from "@/lib/naturalNameOrder";
import { openWorkflowPath, openWorkflowRun, workflowsPath } from "@/lib/workflowLinks";

export type { FetchIntent, RemoteFetchDraft } from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";

const PLAN_DELAY_MS = 750;

export function useRemoteFetchWorkspace({
  onWorksChanged,
}: {
  onWorksChanged?: () => void | Promise<void>;
} = {}) {
  const toast = useToast();
  const { t } = useTranslation();
  const auth = useAuth();
  const requireRemoteFetch = usePermissionGate(REMOTE_FETCH_PERMISSIONS);
  const [draft, setDraft] = useState<RemoteFetchDraft | null>(null);
  const [isBusy, setIsBusy] = useState(false);
  const [isPublishing, setIsPublishing] = useState(false);
  const busyRef = useRef(false);
  // Selection edits replace the draft but keep its detail; rebuild the tree only for a new detail.
  const draftDetail = draft?.detail;
  const tree = useMemo(
    () =>
      draftDetail
        ? buildRemoteTree(draftDetail.tracks, {
            sourceId: draftDetail.sourceId,
            workCode: remoteDetailActionCode(draftDetail),
          })
        : emptyTree(),
    [draftDetail],
  );
  // Stable so callers can close the workspace from effects keyed on their own identity.
  const close = useCallback(() => {
    if (!busyRef.current) setDraft(null);
  }, []);
  const selectedPaths = useMemo(() => sortedValues(draft?.selectedPaths), [draft?.selectedPaths]);
  const selectedLocalPaths = useMemo(() => sortedValues(draft?.selectedLocalPaths), [draft?.selectedLocalPaths]);

  const requestPlan = async (current: RemoteFetchDraft, signal?: AbortSignal) =>
    auth.demoMode
      ? createDemoRemoteFetchPlan({
          detail: current.detail,
          paths: sortedValues(current.selectedPaths),
          targetRoot: current.targetRoot,
        })
      : api.planRemoteSourceWorkFetch(
          current.intent.sourceId,
          remoteDetailActionCode(current.detail),
          sortedValues(current.selectedPaths),
          sortedValues(current.selectedLocalPaths),
          current.targetRoot,
          decisionList(current.decisions),
          undefined,
          current.intent.editionCode,
          signal,
        );

  // Every edit plans again on its own while the selection stays editable. A plan
  // that answers an older selection is dropped.
  const planKey = useMemo(() => (draft ? remoteFetchPlanKey(draft) : ""), [draft]);
  const [planFailure, setPlanFailure] = useState<{ key: string; error: unknown } | null>(null);
  const planRequest = useDebouncedRequest<{ key: string; plan: RemoteWorkSavePlan }>({
    key: planKey,
    enabled: draft !== null && !isBusy && remoteFetchNeedsPlan(draft),
    delayMs: PLAN_DELAY_MS,
    send: async (signal) => {
      setPlanFailure(null);
      try {
        return { key: planKey, plan: await requestPlan(draft!, signal) };
      } catch (error) {
        if (!signal.aborted) {
          setPlanFailure({ key: planKey, error });
          notifyFetchDestination(toast, error, t);
        }
        throw error;
      }
    },
    onResult: ({ key, plan }) => {
      setPlanFailure(null);
      setDraft((current) => (current ? withRemoteFetchPlan(current, plan, key) : current));
    },
  });
  const planError = planFailure?.key === planKey ? planFailure.error : null;
  const retryPlan = () => {
    setPlanFailure(null);
    planRequest.retry();
  };

  const open = async (intent: FetchIntent) => {
    const remoteCode = intent.remoteCode.trim();
    if (intent.sourceId <= 0 || !remoteCode || (!auth.demoMode && !requireRemoteFetch())) return false;
    if (!beginOperation()) return false;
    const preparing = t("remoteFetch.preparing");
    toast.info(preparing);
    try {
      const detail =
        fetchIntentDetailMatches(intent, remoteCode) && intent.detail!.tracks.length > 0
          ? intent.detail!
          : await api.getRemoteSourceWork(intent.sourceId, remoteCode);
      const paths = filterRemoteFetchPaths(
        remoteSelectablePaths(
          buildRemoteTree(detail.tracks, { sourceId: detail.sourceId, workCode: remoteDetailActionCode(detail) }),
        ),
        intent.excludeExtensions,
      );
      if (paths.length === 0) {
        toast.notify({ kind: "warning", message: t("remoteFetch.noFiles") });
        return false;
      }
      const plan = auth.demoMode
        ? createDemoRemoteFetchPlan({ detail, paths })
        : await api.planRemoteSourceWorkFetch(
            intent.sourceId,
            remoteDetailActionCode(detail),
            paths,
            [],
            "",
            [],
            undefined,
            intent.editionCode,
          );
      setDraft(createRemoteFetchDraft({ intent, detail, paths, plan }));
      // The dialog opens where the notice is, which would cover what the draft says first.
      toast.dismiss(preparing);
      return true;
    } catch (error) {
      if (!notifyFetchDestination(toast, error, t)) toast.notify(toastFromError(error, t("remoteFetch.planFailed")));
      return false;
    } finally {
      endOperation();
    }
  };

  const selectEdition = async (editionCode: string) => {
    if (!draft) return false;
    const cleanCode = editionCode.trim();
    if (!cleanCode) return false;
    if (!beginOperation()) return false;
    try {
      const remoteCode = remoteFetchEditionRemoteCode(draft.preparation, draft.intent.sourceId, cleanCode);
      const detail = await api.getRemoteSourceWork(draft.intent.sourceId, remoteCode);
      const paths = filterRemoteFetchPaths(
        remoteSelectablePaths(
          buildRemoteTree(detail.tracks, { sourceId: detail.sourceId, workCode: remoteDetailActionCode(detail) }),
        ),
        draft.intent.excludeExtensions,
      );
      if (paths.length === 0) {
        toast.notify({ kind: "warning", message: t("remoteFetch.noEditionFiles", { code: cleanCode }) });
        return false;
      }
      setDraft((current) => {
        if (!current) return current;
        const next = selectRemoteFetchEdition({ draft: current, detail, paths, editionCode: cleanCode });
        if (!auth.demoMode) return next;
        const plan = createDemoRemoteFetchPlan({ detail, paths });
        return {
          ...next,
          plan,
          preparation: plan.preparation,
          message: formatRemoteFetchPreparation(plan),
        };
      });
      return true;
    } catch (error) {
      const sourceName = draft.intent.sourceDisplayName || draft.detail.sourceName || t("remoteFetch.thisSource");
      toast.notify(toastFromError(error, t("remoteFetch.editionUnavailable", { code: cleanCode, source: sourceName })));
      return false;
    } finally {
      endOperation();
    }
  };

  const readiness = draft
    ? remoteFetchReadiness({
        draft,
        readOnly: auth.demoMode,
        busy: isBusy,
        publishing: isPublishing,
        planFailed: planError !== null,
      })
    : "empty";

  /** Submits the reviewed draft; it does nothing while the plan does not answer the selection. */
  const save = async () => {
    if (!draft?.plan || readiness !== "ready") return;
    if (!requireRemoteFetch()) return;
    if (!beginOperation()) return;
    setIsPublishing(true);
    try {
      const result = await api.fetchRemoteSourceWork(
        draft.intent.sourceId,
        remoteDetailActionCode(draft.detail),
        selectedPaths,
        selectedLocalPaths,
        draft.requestId,
        draft.targetRoot || draft.plan.saveRoot,
        decisionList(draft.decisions),
        undefined,
        draft.intent.editionCode,
      );
      notifyFetchQueued(toast, result, t);
      setDraft(null);
      try {
        await onWorksChanged?.();
      } catch (error) {
        toast.notify({ ...toastFromError(error, t("remoteFetch.queuedRefreshFailed")), kind: "warning" });
      }
    } catch (error) {
      if (notifyFetchDestination(toast, error, t)) {
        // The library setting, not the plan, needs attention.
      } else if (fetchSubmissionFailure(error) === "sign_in") {
        toast.notify(toastFromError(error, t("remoteFetch.submissionFailed")));
      } else if (fetchSubmissionFailure(error) === "rejected") {
        // The server answered and refused: say why, and that nothing was started.
        toast.notify(toastFromError(error, t("failure.fetchNotStarted")));
      } else if (fetchSubmissionFailure(error) === "plan_changed") {
        try {
          const plan = await requestPlan(draft);
          setDraft((current) => (current ? withRemoteFetchPlan(current, plan, planKey) : current));
          toast.notify({ kind: "warning", message: t("remoteFetch.destinationChanged") });
        } catch (refreshError) {
          toast.notify(toastFromError(refreshError, t("remoteFetch.conflictRefreshFailed")));
        }
      } else {
        notifyFetchUnconfirmed(toast, t);
      }
    } finally {
      setIsPublishing(false);
      endOperation();
    }
  };

  return {
    draft,
    tree,
    isBusy,
    readiness,
    planError,
    retryPlan,
    readOnly: auth.demoMode,
    open,
    selectEdition,
    save,
    close,
    setTargetRoot: (targetRoot: string) =>
      setDraft((current) => (current ? { ...current, targetRoot, planDirty: true, message: "" } : current)),
    setSelectedPaths: (paths: Set<string>) =>
      setDraft((current) => (current ? { ...current, selectedPaths: paths, planDirty: true, message: "" } : current)),
    setSelectedLocalPaths: (paths: Set<string>) =>
      setDraft((current) =>
        current ? { ...current, selectedLocalPaths: paths, planDirty: true, message: "" } : current,
      ),
    setDecision: (decision: RemoteFetchFileDecision) =>
      setDraft((current) =>
        current
          ? {
              ...current,
              decisions: { ...current.decisions, [decision.itemKey]: decision },
              planDirty: true,
            }
          : current,
      ),
  };

  function beginOperation() {
    if (busyRef.current) return false;
    busyRef.current = true;
    setIsBusy(true);
    return true;
  }

  function endOperation() {
    busyRef.current = false;
    setIsBusy(false);
  }
}

export type RemoteFetchWorkspace = ReturnType<typeof useRemoteFetchWorkspace>;

function sortedValues(values: Set<string> | undefined) {
  return Array.from(values ?? []).sort(naturalNameCompare);
}

function decisionList(decisions: Record<string, RemoteFetchFileDecision>) {
  return Object.values(decisions).sort((left, right) => left.itemKey.localeCompare(right.itemKey));
}

function fetchIntentDetailMatches(intent: FetchIntent, remoteCode: string) {
  const detail = intent.detail;
  if (!detail || detail.sourceId !== intent.sourceId) return false;
  return [remoteDetailActionCode(detail), detail.remoteId, detail.primaryCode].some(
    (candidate) => candidate.trim() === remoteCode,
  );
}

function notifyFetchQueued(toast: ReturnType<typeof useToast>, result: RemoteWorkSaveResult, t: TFunction) {
  toast.notify({
    kind: "success",
    message: result.deduplicated
      ? t("remoteFetch.alreadyQueued", { runId: result.runId })
      : t("remoteFetch.queued", { code: result.primaryCode, runId: result.runId }),
    actionLabel: t("remoteFetch.activity"),
    onAction: () => openWorkflowRun(result.runId),
  });
}

// A Fetch that cannot write into the library points at the setting that
// fixes it, such as choosing a Fetch storage pool.
function notifyFetchDestination(toast: ReturnType<typeof useToast>, error: unknown, t: TFunction) {
  const code = fetchDestinationCode(error);
  if (!code) return false;
  toast.notify({
    kind: "warning",
    message: t(`remoteFetch.destination.${code}`),
    actionLabel: t("remoteFetch.destination.openSettings"),
    onAction: () => openActivity(librarySettingsPath),
  });
  return true;
}

function notifyFetchUnconfirmed(toast: ReturnType<typeof useToast>, t: TFunction) {
  toast.notify({
    kind: "warning",
    message: t("remoteFetch.unconfirmed"),
    actionLabel: t("remoteFetch.activity"),
    onAction: () => openWorkflowPath(workflowsPath()),
  });
}

function openActivity(path: string) {
  window.history.pushState({}, "", path);
  window.dispatchEvent(new Event("kikoto:navigation"));
}
