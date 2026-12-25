import { Compass, Loader2, RotateCcw } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { usePageHeaderBack } from "@/components/pageHeader";
import { useAuth } from "@/auth/AuthProvider";
import { DemoReadOnlyNotice } from "@/components/DemoReadOnlyNotice";
import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import { contentPageClassName } from "@/components/ui/page-width";
import { toastFromError, useToast } from "@/components/ui/toast";
import { metadataSyncSources } from "@/features/workflows/metadataSyncModel";
import { MetadataOptionsDialog } from "@/features/workflows/operations/MetadataOptionsDialog";
import {
  metadataRunOptionsFromConfig,
  metadataRunOptionsSummary,
  metadataRunPayload,
  sameMetadataRunOptions,
  readMetadataRunOptions,
  usableMetadataRunOptions,
  writeMetadataRunOptions,
  type MetadataRunOptions,
} from "@/features/workflows/operations/metadataRunOptions";
import { OperationCard } from "@/features/workflows/operations/OperationCard";
import {
  operationLocked,
  operationState,
  operationsFromDefinitions,
  type Operation,
  type OperationGroup,
} from "@/features/workflows/operations/operationModel";
import { useOperationRuns } from "@/features/workflows/operations/useOperationRuns";
import { RunDetail } from "@/features/workflows/RunDetail";
import type { FailureSettings } from "@/features/workflows/runFailure";
import { AttentionRuns, DismissAllButton } from "@/features/workflows/runs/AttentionRuns";
import { NowSection, RunningRuns } from "@/features/workflows/runs/NowRuns";
import { useAttentionRuns } from "@/features/workflows/runs/useAttentionRuns";
import { WorkflowRuns } from "@/features/workflows/runs/WorkflowRuns";
import { NextTriggers, type NextTriggerOwner } from "@/features/workflows/triggers/NextTriggers";
import { OperationTriggersDialog } from "@/features/workflows/triggers/OperationTriggersDialog";
import { useWorkflowsLocation } from "@/features/workflows/useWorkflowsLocation";
import { openWorkflowPath } from "@/lib/workflowLinks";
import { workflowCopy } from "@/features/workflows/workflowPageModel";
import { WorkflowMetadataLoadingState } from "@/features/workflows/WorkflowPanelParts";
import {
  operationTriggerConfig,
  pageManagedWorkflows,
  triggerRunsFull,
  triggerTakesMetadataOptions,
  workflowTriggerSummary,
} from "@/features/workflows/workflowTriggerModel";
import { workflowIcon } from "@/features/workflows/workflowVisuals";
import { useLatestLoad } from "@/hooks/useLatestLoad";
import { useMetadataSyncSources } from "@/hooks/useMetadataSyncSources";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";
import { useWorkflowRunWatcher } from "@/hooks/useWorkflowRunWatcher";
import { api, type WorkflowDefinition, type WorkflowRun, type WorkflowTrigger } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { cleanupPath, systemSettingsPath } from "@/pages/settingsPaths";

/** A run requested here that the run list has not shown yet; `runId` is null until the request answers. */
type PendingRun = { runId: number | null };

/** How long a requested run may stay unlisted before its operation stops waiting for it. */
const pendingRunTimeoutMs = 20_000;

/** Whose triggers the dialog shows, and a trigger to open straight to. */
type TriggerDialogState = { definitionId: number } | null;

/** The sections of Operations, in order. */
const operationGroups: OperationGroup[] = ["library", "record"];

/**
 * Workflows: what is running, above three tabs. Operations holds the
 * maintenance an administrator starts by hand as cards, Library (Scan,
 * Metadata, and Index) and Record (Record scan and Media details), with what
 * triggers run next; Needs attention the runs that wait for a decision; and
 * History the runs that ended. A run opens beside the tab shown on wide
 * screens, and a run that a link from another page opens brings its tab.
 */
export function WorkflowsPage({
  canRun,
  canSyncMetadata,
  readOnly = false,
}: {
  canRun: boolean;
  canSyncMetadata: boolean;
  readOnly?: boolean;
}) {
  const toast = useToast();
  const { t } = useTranslation();
  const auth = useAuth();
  const location = useWorkflowsLocation();
  const mobile = useMobileNavigationLayout();
  const [revision, setRevision] = useState(0);
  const [definitions, setDefinitions] = useState<WorkflowDefinition[]>([]);
  const [triggers, setTriggers] = useState<WorkflowTrigger[]>([]);
  const [pending, setPending] = useState<Record<string, PendingRun>>({});
  const [fullChoices, setFullChoices] = useState<Record<string, boolean>>({});
  const [triggerDialog, setTriggerDialog] = useState<TriggerDialogState>(null);
  const [metadataOptions, setMetadataOptions] = useState<MetadataRunOptions>(readMetadataRunOptions);
  const [metadataOptionsOpen, setMetadataOptionsOpen] = useState(false);
  const metadataSources = useMetadataSyncSources(canSyncMetadata);
  const capableSources = metadataSources.sources ? metadataSyncSources(metadataSources.sources) : null;
  // Sources switched off or removed since the options were saved drop out of the fallback.
  const metadataRun = usableMetadataRunOptions(metadataOptions, capableSources);
  const [isLoading, setIsLoading] = useState(true);
  const [hasSnapshot, setHasSnapshot] = useState(false);
  const [loadError, setLoadError] = useState<unknown>(null);
  const metadataLoad = useLatestLoad();

  const refresh = useCallback(() => {
    setIsLoading(true);
    setLoadError(null);
    void metadataLoad.run(() => Promise.all([api.listWorkflowDefinitions(), api.listWorkflowTriggers()]), {
      onSuccess: ([nextDefinitions, nextTriggers]) => {
        setDefinitions(nextDefinitions);
        setTriggers(nextTriggers);
        setHasSnapshot(true);
      },
      onError: setLoadError,
      onSettled: () => setIsLoading(false),
    });
  }, [metadataLoad]);

  useEffect(() => {
    refresh();
  }, [refresh]);

  const operations = useMemo(
    () => operationsFromDefinitions(definitions, { recordEnabled: auth.recordEnabled }),
    [auth.recordEnabled, definitions],
  );
  const codes = useMemo(() => operations.map((operation) => operation.definition.code), [operations]);
  const runs = useOperationRuns({ codes, refreshKey: revision, staticDemo: auth.demoMode });

  const attention = useAttentionRuns({
    enabled: location.tab === "attention",
    refreshKey: revision,
    staticDemo: auth.demoMode,
    activeRuns: runs.activeRuns,
    onChanged: () => setRevision((value) => value + 1),
  });

  // A run that starts or ends moves its trigger's next run, so Next reloads with the queue.
  const queueSignature = runs.activeRuns.map((run) => run.id).join(",");
  const lastQueue = useRef(queueSignature);
  useEffect(() => {
    if (lastQueue.current === queueSignature) return;
    lastQueue.current = queueSignature;
    api
      .listWorkflowTriggers()
      .then(setTriggers)
      .catch(() => undefined);
  }, [queueSignature]);

  // A requested run that never shows up stops holding its operation.
  useEffect(() => {
    if (Object.keys(pending).length === 0) return;
    const timer = window.setTimeout(() => setPending({}), pendingRunTimeoutMs);
    return () => window.clearTimeout(timer);
  }, [pending]);

  const watched = useWorkflowRunWatcher(location.runId, !auth.demoMode);
  const openRun = watched.run?.id === location.runId ? watched.run : null;
  const { runUnplaced, placeRun } = location;
  useEffect(() => {
    if (runUnplaced && openRun) placeRun(openRun.id, openRun.view);
  }, [openRun, placeRun, runUnplaced]);
  usePageHeaderBack({
    label: t("workflowActivity.backToHistory"),
    onBack: location.closeRun,
    enabled: mobile && location.runId !== null,
  });
  const refreshRun = async () => {
    await watched.refresh(true);
    setRevision((value) => value + 1);
  };
  /** Selecting the row of the open run again closes it. */
  const selectRow = (run: Pick<WorkflowRun, "id">) =>
    run.id === location.runId ? location.closeRun() : location.openRun(run.id);

  /**
   * Marks the operation as starting at once, then waits for the run list to
   * show the run the request created. An operation that runs per target says
   * when its new run waits behind another of its runs, which its card keeps
   * showing.
   */
  const startRun = async (operation: Operation, request: () => Promise<{ runId: number }>, failure: string) => {
    const code = operation.definition.code;
    const before = runs.statusOf(code);
    setPending((current) => ({ ...current, [code]: { runId: null } }));
    // Full applies to the run it was chosen for.
    setFullChoices((current) => ({ ...current, [code]: false }));
    try {
      const result = await request();
      setPending((current) => ({ ...current, [code]: { runId: result.runId } }));
      setRevision((value) => value + 1);
      if (!operation.exclusive && (before?.activeRuns ?? 0) > 0 && before?.currentRun?.id !== result.runId)
        toast.notify({
          kind: "info",
          message: t("workflowPage.operations.queuedBehind", { id: result.runId }),
          actionLabel: t("workflowPage.viewRun"),
          onAction: () => location.openRun(result.runId),
        });
    } catch (error) {
      setPending((current) => {
        const next = { ...current };
        delete next[code];
        return next;
      });
      toast.notify(toastFromError(error, failure));
    }
  };

  const runOperation = (operation: Operation, full: boolean) => {
    if (operation.kind === "record_scan")
      return startRun(operation, () => api.queueRecordScan(), workflowCopy("recordScanCreateFailed"));
    if (operation.kind === "record_probe")
      return startRun(operation, () => api.queueRecordProbe(), workflowCopy("recordProbeCreateFailed"));
    if (operation.kind === "local_scan")
      return startRun(operation, () => api.runLocalScan(), workflowCopy("localScanCreateFailed"));
    if (operation.kind === "local_media_index")
      return startRun(
        operation,
        () => api.runLocalMediaIndex({ mode: full ? "full" : "incremental" }),
        workflowCopy("localMediaIndexCreateFailed"),
      );
    return startRun(
      operation,
      () => api.runDLsiteSync(metadataRunPayload(metadataRun, full)),
      workflowCopy("metadataSyncCreateFailed"),
    );
  };

  /** Every library operation scans or syncs the library, so starting or scheduling one needs `metadata:sync`. */
  const permitted = !readOnly && canRun && canSyncMetadata;
  /** The Record operations change what Record shows, as Scan on the Record page does. */
  const recordPermitted = !readOnly && auth.hasPermission("library:write");
  const runPermitted = (operation: Operation) => (operation.group === "record" ? recordPermitted : permitted);
  /** Automating an operation also needs `workflows:run`, which every trigger runs under. */
  const triggerPermitted = (operation: Operation) =>
    operation.group === "record" ? recordPermitted && canRun : permitted;

  /**
   * Stale-run recovery is instance maintenance under `sources:write`. Demo lists
   * it for inspection and the server refuses it.
   */
  const recoverListed = canRun && (readOnly || auth.hasPermission("sources:write"));
  const [recovering, setRecovering] = useState(false);
  const recoverStaleRuns = async () => {
    if (readOnly || recovering) return;
    setRecovering(true);
    try {
      const result = await api.recoverStaleWorkflowRuns();
      const requeued = result.requeued ?? 0;
      const failed = result.failed ?? 0;
      toast.notify(
        requeued + failed > 0
          ? { kind: "success", message: t("workflowPage.runs.recoverStaleDone", { requeued, failed }) }
          : { kind: "info", message: t("workflowPage.runs.recoverStaleNone") },
      );
      setRevision((value) => value + 1);
    } catch (error) {
      toast.notify(toastFromError(error, t("workflowPage.runs.recoverStaleFailed")));
    } finally {
      setRecovering(false);
    }
  };

  const toggleTrigger = async (trigger: WorkflowTrigger, enabled: boolean) => {
    setTriggers((current) => current.map((item) => (item.id === trigger.id ? { ...item, enabled } : item)));
    try {
      const saved = await api.updateWorkflowTrigger(trigger.id, {
        workflowDefinitionId: trigger.workflowDefinitionId,
        displayName: trigger.displayName,
        triggerType: trigger.triggerType,
        enabled,
        scheduleJson: trigger.scheduleJson,
        configJson: trigger.configJson,
        nextRunAt: null,
      });
      setTriggers((current) => current.map((item) => (item.id === saved.id ? saved : item)));
      // The operation's next run moves with its triggers.
      setRevision((value) => value + 1);
    } catch (error) {
      setTriggers((current) => current.map((item) => (item.id === trigger.id ? trigger : item)));
      toast.notify(
        toastFromError(
          error,
          workflowCopy("triggerUpdateFailed", { action: enabled ? workflowCopy("enable") : workflowCopy("pause") }),
        ),
      );
    }
  };

  /**
   * The Metadata card's options are what Metadata's triggers run with too, so
   * saving them updates every Metadata trigger that asks DLsite and stores
   * other options.
   */
  const applyMetadataOptionsToTriggers = async (options: MetadataRunOptions) => {
    if (!permitted) return;
    const stale = triggers.filter(
      (trigger) =>
        trigger.workflowCode === "metadata_sync" &&
        triggerTakesMetadataOptions(trigger.workflowCode, trigger.configJson) &&
        !sameMetadataRunOptions(metadataRunOptionsFromConfig(trigger.configJson), options),
    );
    if (stale.length === 0) return;
    try {
      await Promise.all(
        stale.map((trigger) =>
          api.updateWorkflowTrigger(trigger.id, {
            workflowDefinitionId: trigger.workflowDefinitionId,
            displayName: trigger.displayName,
            triggerType: trigger.triggerType,
            enabled: trigger.enabled,
            scheduleJson: trigger.scheduleJson,
            configJson: JSON.stringify(
              operationTriggerConfig(
                trigger.workflowCode,
                trigger.triggerType,
                triggerRunsFull(trigger.workflowCode, trigger),
                trigger.configJson,
                options,
              ),
            ),
            nextRunAt: null,
          }),
        ),
      );
    } catch (error) {
      toast.notify(toastFromError(error, workflowCopy("saveFailed")));
    } finally {
      refresh();
    }
  };

  /** Settings and Cleanup open for the accounts that see them in the navigation. */
  const administrator = auth.demoMode || auth.user?.role === "admin" || auth.user?.role === "super_admin";
  const settingsPath = (settings: FailureSettings) => {
    if (settings === "cleanup")
      return auth.demoMode || auth.hasPermission("downloads:manage") ? cleanupPath("cache") : null;
    if (!administrator) return null;
    if (settings === "proxy") return systemSettingsPath("proxy");
    if (settings === "services") return systemSettingsPath("llm");
    if (settings === "limits") return systemSettingsPath("cache");
    return `${systemSettingsPath("library")}${settings === "sources" ? "#remote-sources" : ""}`;
  };

  const cardName = (operation: Operation) =>
    t(`workflowPage.cards.names.${operation.definition.code}`, { defaultValue: operation.definition.displayName });
  const workflowName = (code: string, fallback: string) =>
    t(`workflowPage.builtInDefinitions.${code}.name`, { defaultValue: fallback });
  const definitionsById = useMemo(
    () => new Map(definitions.map((definition) => [definition.id, definition])),
    [definitions],
  );
  const triggerOwner = (trigger: WorkflowTrigger): NextTriggerOwner => {
    const operation = operations.find((item) => item.definition.id === trigger.workflowDefinitionId);
    if (operation) return { name: cardName(operation), editable: true, path: null };
    const definition = definitionsById.get(trigger.workflowDefinitionId);
    const code = definition?.code ?? trigger.workflowCode;
    const managedPage = pageManagedWorkflows[code];
    return {
      name: workflowName(code, definition?.displayName ?? code),
      editable: false,
      path: managedPage ? managedPage.path : code === "source_presence_check" ? systemSettingsPath("library") : null,
    };
  };
  const dialogOperation = triggerDialog
    ? operations.find((operation) => operation.definition.id === triggerDialog.definitionId)
    : undefined;
  const dialogDefinitionId = dialogOperation?.definition.id;
  const dialogTriggers = useMemo(
    () => triggers.filter((trigger) => trigger.workflowDefinitionId === dialogDefinitionId),
    [triggers, dialogDefinitionId],
  );

  const workflowOptions = definitions
    .map((definition) => ({ code: definition.code, name: workflowName(definition.code, definition.displayName) }))
    .sort((left, right) => left.name.localeCompare(right.name));
  const managed = pageManagedWorkflows[location.workflowCode];

  const renderCard = (operation: Operation) => {
    const { definition } = operation;
    const code = definition.code;
    const status = runs.statusOf(code);
    // A requested run is listed once it is the newest run, even while the card follows an older running one.
    const requested = pending[code];
    const listed = requested?.runId != null && (status?.latestRun?.id ?? 0) >= requested.runId;
    const state = operationState(status, listed ? undefined : requested);
    const locked = operationLocked(operation, state);
    const full = fullChoices[code] ?? false;
    const allowed = runPermitted(operation);
    return (
      <OperationCard
        key={definition.id}
        code={code}
        icon={workflowIcon(code)}
        name={cardName(operation)}
        schedule={workflowTriggerSummary(
          triggers.filter((trigger) => trigger.workflowDefinitionId === definition.id),
          status?.nextRunAt ?? null,
        )}
        state={state}
        moreActive={Math.max(0, (status?.activeRuns ?? 0) - 1)}
        stageCount={status?.stageCount ?? 0}
        locked={locked}
        runAllowed={allowed}
        runBlockedReason={allowed ? undefined : t("permissions.permissionDenied")}
        full={
          operation.full
            ? {
                checked: full,
                hint: t(`workflowPage.cards.fullHint.${code}`),
                onChange: (checked) => setFullChoices((current) => ({ ...current, [code]: checked })),
              }
            : null
        }
        triggers={
          operation.schedulable
            ? {
                label: t("workflowPage.triggers.title", { name: cardName(operation) }),
                onOpen:
                  triggerPermitted(operation) || readOnly
                    ? () => setTriggerDialog({ definitionId: definition.id })
                    : undefined,
              }
            : undefined
        }
        options={
          operation.kind === "metadata_sync"
            ? {
                label: t("workflowPage.cards.metadataOptions"),
                summary: metadataOptionsSummary(),
                onOpen: () => setMetadataOptionsOpen(true),
              }
            : undefined
        }
        onRun={() => void runOperation(operation, full)}
        onOpenRun={(run) => location.openRun(run.id)}
      />
    );
  };

  /** What the Metadata card's runs change from the defaults, in one line. */
  const metadataOptionsSummary = () => metadataRunOptionsSummary(metadataRun, capableSources);

  const operationsTab = (
    // Cards sit three to a row where the tab is wide, and one to a row on a phone.
    <div className="@container/operations grid min-w-0 gap-6">
      {!hasSnapshot && isLoading ? (
        <WorkflowMetadataLoadingState />
      ) : !hasSnapshot && loadError !== null ? (
        <FailureNotice title={workflowCopy("metadataLoadFailed")} error={loadError} onRetry={refresh} />
      ) : operations.length === 0 ? (
        <p className="py-10 text-center text-sm text-muted-foreground">{workflowCopy("definitionEmpty")}</p>
      ) : (
        operationGroups.map((group) => {
          const cards = operations.filter((operation) => operation.group === group);
          if (cards.length === 0) return null;
          return (
            <NowSection key={group} title={t(`workflowPage.operations.groups.${group}`)}>
              <ul className="grid gap-3 pt-3 @2xl/operations:grid-cols-3">{cards.map(renderCard)}</ul>
            </NowSection>
          );
        })
      )}
      <NextTriggers
        triggers={triggers}
        ownerOf={triggerOwner}
        canManage={permitted}
        readOnly={readOnly}
        loading={!hasSnapshot && isLoading}
        onToggle={(trigger, enabled) => void toggleTrigger(trigger, enabled)}
        onEdit={(trigger) => setTriggerDialog({ definitionId: trigger.workflowDefinitionId })}
        onOpenPath={openWorkflowPath}
      />
    </div>
  );

  return (
    <div className={cn(contentPageClassName, "space-y-8")}>
      {readOnly && <DemoReadOnlyNotice />}
      {hasSnapshot && loadError !== null && (
        <FailureNotice size="line" title={workflowCopy("metadataLoadFailed")} error={loadError} onRetry={refresh} />
      )}
      <WorkflowRuns
        tab={location.tab}
        onTabChange={location.setTab}
        running={
          <RunningRuns
            runs={runs.activeRuns}
            total={runs.running}
            selectedRunId={location.runId}
            canSyncMetadata={canSyncMetadata}
            onSelectRun={selectRow}
          />
        }
        operations={operationsTab}
        attentionCount={runs.attention}
        attention={
          <AttentionRuns
            attention={attention}
            readOnly={readOnly}
            canSyncMetadata={canSyncMetadata}
            selectedRunId={location.runId}
            onSelectRun={selectRow}
            onOpenRun={location.openRun}
          />
        }
        attentionActions={
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            {recoverListed && (
              <Button
                size="sm"
                variant="outline"
                title={t("workflowPage.runs.recoverStaleDescription")}
                disabled={readOnly || recovering}
                onClick={() => void recoverStaleRuns()}
              >
                {recovering ? <Loader2 className="h-4 w-4 animate-spin" /> : <RotateCcw className="h-4 w-4" />}
                {t("workflowPage.runs.recoverStale")}
              </Button>
            )}
            <DismissAllButton attention={attention} readOnly={readOnly} />
          </div>
        }
        status={location.status}
        onStatusChange={location.setStatus}
        workflowCode={location.workflowCode}
        workflowOptions={workflowOptions}
        onWorkflowChange={location.setWorkflow}
        query={location.query}
        onQueryChange={location.setQuery}
        note={
          managed ? (
            <div className="flex flex-wrap items-center justify-between gap-3 text-sm text-muted-foreground">
              <p className="min-w-0">{workflowCopy(managed.message)}</p>
              <Button size="sm" variant="outline" onClick={() => openWorkflowPath(managed.path)}>
                <Compass className="h-4 w-4" />
                {workflowCopy("openSubscriptions")}
              </Button>
            </div>
          ) : undefined
        }
        selectedRunId={location.runId}
        runUnplaced={runUnplaced}
        onSelectRun={selectRow}
        onCloseRun={location.closeRun}
        refreshKey={revision}
        staticDemo={auth.demoMode}
        canSyncMetadata={canSyncMetadata}
        mobile={mobile}
        detail={(closeControl) =>
          location.runId ? (
            <>
              {watched.error !== null && (
                <FailureNotice
                  size={openRun ? "line" : "area"}
                  title={workflowCopy("activityLoadFailed")}
                  error={watched.error}
                  onRetry={() => void watched.refresh(true)}
                  className="mb-4"
                />
              )}
              <RunDetail
                key={location.runId}
                run={openRun}
                candidates={openRun ? watched.candidates : []}
                events={openRun ? watched.events : []}
                loading={!openRun && watched.error === null}
                onCandidateUpdate={refreshRun}
                onRunAction={refreshRun}
                canSyncMetadata={canSyncMetadata}
                settingsPath={settingsPath}
                onOpenRun={location.openRun}
                readOnly={readOnly}
                closeControl={closeControl}
              />
            </>
          ) : null
        }
      />
      {metadataOptionsOpen && (
        <MetadataOptionsDialog
          value={metadataRun}
          sources={capableSources}
          sourcesError={metadataSources.error}
          readOnly={readOnly || !permitted}
          onRetrySources={metadataSources.retry}
          onSave={(next) => {
            setMetadataOptions(next);
            writeMetadataRunOptions(next);
            setMetadataOptionsOpen(false);
            void applyMetadataOptionsToTriggers(next);
          }}
          onClose={() => setMetadataOptionsOpen(false)}
        />
      )}
      {dialogOperation && (
        <OperationTriggersDialog
          operation={{ definition: dialogOperation.definition, name: cardName(dialogOperation) }}
          triggers={dialogTriggers}
          canManage={triggerPermitted(dialogOperation)}
          readOnly={readOnly}
          metadataConfigJson={JSON.stringify(metadataRunPayload(metadataRun, false))}
          metadataOptions={metadataRun}
          onChanged={() => {
            refresh();
            setRevision((value) => value + 1);
          }}
          onClose={() => setTriggerDialog(null)}
        />
      )}
    </div>
  );
}
