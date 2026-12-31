import { AlertTriangle, CheckCircle2, HardDriveDownload, Info, Loader2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import { FamilyLocalEditionsNotice } from "@/features/work-detail/workflows/FamilyLocalEditionsNotice";
import {
  RemoteFetchArchiveRoots,
  RemoteFetchEditionList,
  RemoteFetchExtensionToggles,
  RemoteFetchRootConflictAlert,
  RemoteFetchTargetSelect,
  SectionLabel,
  type RemoteFetchViewProps,
} from "@/features/work-detail/workflows/RemoteFetchParts";
import {
  buildRemoteFetchLocalTree,
  FetchPaneEmpty,
  RemoteFetchLocalTreeNode,
  RemoteFetchResultTree,
  RemoteSelectionNode,
} from "@/features/work-detail/workflows/RemoteFetchWorkspaceTrees";
import type { RemoteFetchPreparation, RemoteWorkSavePlan } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

type SourcePane = "remote" | "local";

/** The Fetch dialog from the desktop breakpoint: editions, files, and the final folder side by side. */
export function RemoteFetchWideView({ onClose, ...view }: RemoteFetchViewProps & { onClose: () => void }) {
  const { t } = useTranslation();
  const { plan, preparation, disabled } = view;
  const [chosenPane, setChosenPane] = useState<SourcePane>("remote");
  const hasLocalFiles = Boolean(plan?.localFiles.length);
  const pane: SourcePane = hasLocalFiles ? chosenPane : "remote";
  return (
    <>
      <FamilyLocalEditionsNotice
        className="mx-5 my-3 shrink-0"
        preparation={preparation}
        editionCode={view.selectedEditionCode}
      />
      <div className="grid min-h-0 flex-1 grid-cols-[16.5rem_minmax(0,1fr)_minmax(0,25rem)] border-t">
        <aside aria-label={t("remoteFetch.edition")} className="app-scroll min-h-0 overflow-auto border-r bg-muted/30">
          {preparation && (
            <div className="p-4">
              <SectionLabel className="mb-2">{t("remoteFetch.edition")}</SectionLabel>
              <RemoteFetchEditionList
                preparation={preparation}
                viewingEditionCode={view.activeEditionCode || plan?.primaryCode || ""}
                selectedEditionCode={view.selectedEditionCode}
                checkingEditionCode={view.checkingEditionCode}
                sourceId={view.sourceId}
                disabled={disabled}
                onSelect={(code) => void view.onSelectEdition(code)}
              />
            </div>
          )}
          <RemoteFetchPlanSummary plan={plan} preparation={preparation} selectedBytes={view.selectedBytes} />
        </aside>
        <section className="flex min-h-0 flex-col border-r bg-card">
          {hasLocalFiles && (
            <SourcePaneTabs
              active={pane}
              remoteCount={view.selectedPaths.size}
              localCount={view.selectedLocalPaths.size}
              onChange={setChosenPane}
            />
          )}
          {pane === "local" && plan ? (
            <RemoteFetchLocalPane
              plan={plan}
              selectedPaths={view.selectedLocalPaths}
              disabled={disabled}
              onChange={view.onLocalChange}
            />
          ) : (
            <RemoteFetchRemotePane view={view} showHeading={!hasLocalFiles} />
          )}
        </section>
        <RemoteFetchResultPane view={view} />
      </div>
      <RemoteFetchFooter view={view} onClose={onClose} />
    </>
  );
}

function RemoteFetchPlanSummary({
  plan,
  preparation,
  selectedBytes,
}: {
  plan?: RemoteWorkSavePlan | null;
  preparation?: RemoteFetchPreparation | null;
  selectedBytes: number | null;
}) {
  const { t } = useTranslation();
  const metadataStatus = preparation?.metadataStatus ?? "complete";
  const warning = preparation?.warnings[0];
  const rows: { label: string; value: number; tone?: "error" }[] = plan
    ? [
        { label: t("remoteFetch.summaryDownload"), value: plan.summary.cacheDownload },
        { label: t("remoteFetch.summaryCached"), value: plan.summary.cacheHit },
        { label: t("remoteFetch.summaryExisting"), value: plan.summary.skipExisting },
        { label: t("remoteFetch.summaryConflicts"), value: plan.summary.conflict, tone: "error" },
      ]
    : [];
  return (
    <div className="border-t px-4 py-4">
      <SectionLabel className="mb-2">{t("remoteFetch.summary")}</SectionLabel>
      {plan ? (
        <dl className="space-y-1.5 text-sm">
          <div className="flex items-baseline justify-between gap-3">
            <dt className="text-muted-foreground">{t("remoteFetch.summaryTotal")}</dt>
            <dd className="font-medium tabular-nums">{plan.summary.total}</dd>
          </div>
          {rows.map((row) => (
            <div key={row.label} className="flex items-baseline justify-between gap-3">
              <dt className="text-muted-foreground">{row.label}</dt>
              <dd
                className={cn(
                  "tabular-nums",
                  row.value === 0 && "text-muted-foreground/60",
                  row.tone === "error" && row.value > 0 && "font-medium text-error-foreground",
                )}
              >
                {row.value}
              </dd>
            </div>
          ))}
          {selectedBytes !== null && (
            <div className="flex items-baseline justify-between gap-3 border-t pt-1.5">
              <dt className="text-muted-foreground">{t("remoteFetch.summarySize")}</dt>
              <dd className="tabular-nums">{formatBytes(selectedBytes)}</dd>
            </div>
          )}
        </dl>
      ) : (
        <p className="text-xs text-muted-foreground">{t("remoteFetch.refreshComparison")}</p>
      )}
      {preparation && (metadataStatus !== "complete" || warning) && (
        <div className="mt-4 flex gap-2 rounded-md border bg-muted/50 px-2.5 py-2 text-xs text-foreground">
          <Info className="mt-px h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          <div className="min-w-0">
            <div className="font-medium">{t(`remoteFetch.metadataState.${metadataStatus}`)}</div>
            {warning && <div className="mt-0.5 opacity-80">{warning}</div>}
          </div>
        </div>
      )}
    </div>
  );
}

function SourcePaneTabs({
  active,
  remoteCount,
  localCount,
  onChange,
}: {
  active: SourcePane;
  remoteCount: number;
  localCount: number;
  onChange: (pane: SourcePane) => void;
}) {
  const { t } = useTranslation();
  const panes = [
    { pane: "remote" as const, label: t("remoteFetch.remoteFiles"), count: remoteCount },
    { pane: "local" as const, label: t("remoteFetch.localFiles"), count: localCount },
  ];
  return (
    <div className="flex shrink-0 border-b bg-background px-4 py-2">
      <div className="flex min-w-0 gap-1 rounded-lg bg-muted p-1">
        {panes.map(({ pane, label, count }) => (
          <button
            key={pane}
            type="button"
            aria-pressed={active === pane}
            onClick={() => onChange(pane)}
            className={cn(
              "inline-flex min-h-8 min-w-0 items-center justify-center gap-1.5 rounded-md px-3 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              active === pane
                ? "bg-background text-foreground shadow-sm"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            <span className="truncate">{label}</span>
            <span
              aria-hidden="true"
              className={cn(
                "rounded-full px-1.5 text-3xs tabular-nums",
                active === pane ? "bg-muted" : "bg-background/60",
              )}
            >
              {count}
            </span>
          </button>
        ))}
      </div>
    </div>
  );
}

function RemoteFetchRemotePane({ view, showHeading }: { view: RemoteFetchViewProps; showHeading: boolean }) {
  const { t } = useTranslation();
  const { allPaths, selectedPaths, selectedBytes, disabled, onChange } = view;
  return (
    <>
      <div className="flex shrink-0 flex-col gap-2 border-b px-4 py-2.5">
        <div className="flex items-center justify-between gap-3">
          <div className="min-w-0">
            {showHeading && <div className="text-sm font-medium">{t("remoteFetch.remoteFiles")}</div>}
            <div className="truncate text-xs tabular-nums text-muted-foreground">
              {t("remoteFetch.selectionSummary", { selected: selectedPaths.size, total: allPaths.length })}
              {selectedBytes !== null && selectedPaths.size > 0 && <> · {formatBytes(selectedBytes)}</>}
            </div>
          </div>
          <div className="-mr-2 flex shrink-0 gap-1">
            <Button variant="ghost" size="sm" disabled={disabled} onClick={() => onChange(new Set(allPaths))}>
              {t("remoteFetch.all")}
            </Button>
            <Button variant="ghost" size="sm" disabled={disabled} onClick={() => onChange(new Set())}>
              {t("remoteFetch.none")}
            </Button>
          </div>
        </div>
        <RemoteFetchExtensionToggles
          className="flex-wrap"
          allPaths={allPaths}
          selectedPaths={selectedPaths}
          disabled={disabled}
          onChange={onChange}
        />
      </div>
      <div className="app-scroll min-h-0 flex-1 overflow-auto overscroll-contain px-2 py-2">
        <RemoteSelectionNode
          node={view.root}
          depth={0}
          selectedPaths={selectedPaths}
          planByPath={view.planByPath}
          disabled={disabled}
          onChange={onChange}
          isRoot
        />
      </div>
    </>
  );
}

function RemoteFetchLocalPane({
  plan,
  selectedPaths,
  disabled,
  onChange,
}: {
  plan: RemoteWorkSavePlan;
  selectedPaths: Set<string>;
  disabled: boolean;
  onChange: (paths: Set<string>) => void;
}) {
  const { t } = useTranslation();
  const localTree = useMemo(() => buildRemoteFetchLocalTree(plan), [plan]);
  const allLocalPaths = plan.localFiles.map((file) => file.path);
  return (
    <>
      <div className="flex shrink-0 items-start justify-between gap-3 border-b px-4 py-2.5">
        <p className="text-xs text-muted-foreground">{t("remoteFetch.localHint")}</p>
        <div className="flex shrink-0 gap-1">
          <Button variant="ghost" size="sm" disabled={disabled} onClick={() => onChange(new Set(allLocalPaths))}>
            {t("remoteFetch.all")}
          </Button>
          <Button variant="ghost" size="sm" disabled={disabled} onClick={() => onChange(new Set())}>
            {t("remoteFetch.none")}
          </Button>
        </div>
      </div>
      <div className="app-scroll min-h-0 flex-1 overflow-auto overscroll-contain px-2 py-2">
        <RemoteFetchLocalTreeNode
          node={localTree}
          depth={0}
          selectedLocalPaths={selectedPaths}
          disabled={disabled}
          onChange={onChange}
          isRoot
        />
      </div>
    </>
  );
}

function RemoteFetchResultPane({ view }: { view: RemoteFetchViewProps }) {
  const { t } = useTranslation();
  const { plan } = view;
  const message = view.readiness === "blocked" && !plan?.fetchRoot.conflict ? view.message : "";
  return (
    <section aria-label={t("remoteFetch.afterFetch")} className="flex min-h-0 flex-col bg-card">
      <div className="shrink-0 space-y-2.5 border-b px-4 py-2.5">
        <div className="flex items-center justify-between gap-2">
          <div className="text-sm font-medium">{t("remoteFetch.afterFetch")}</div>
          <span className="text-xs tabular-nums text-muted-foreground">
            {t("remoteFetch.files", { count: plan?.items.length ?? 0 })}
          </span>
        </div>
        {plan && (
          <RemoteFetchTargetSelect
            plan={plan}
            preparation={view.preparation}
            activeEditionCode={view.activeEditionCode}
            targetRoot={view.targetRoot}
            disabled={view.disabled}
            onTargetRootChange={view.onTargetRootChange}
          />
        )}
        <RemoteFetchRootConflictAlert plan={plan} />
        <RemoteFetchArchiveRoots plan={plan} />
        {message && <FailureNotice size="line" title={message} kind="failed" />}
      </div>
      <div className="app-scroll min-h-0 flex-1 overflow-auto overscroll-contain px-2 py-2">
        {plan ? (
          <RemoteFetchResultTree plan={plan} decisions={view.decisions} onDecisionChange={view.onDecisionChange} />
        ) : (
          <FetchPaneEmpty label={t("remoteFetch.refreshComparison")} />
        )}
      </div>
    </section>
  );
}

function RemoteFetchFooter({ view, onClose }: { view: RemoteFetchViewProps; onClose: () => void }) {
  const { t } = useTranslation();
  const { readiness } = view;
  return (
    <div className="flex shrink-0 items-center gap-3 border-t bg-muted/35 px-5 py-2.5">
      <div aria-live="polite" className="flex min-h-8 min-w-0 flex-1 items-center gap-2 text-sm">
        <FooterStatus view={view} />
      </div>
      <div className="flex gap-2">
        <Button variant="outline" onClick={onClose} disabled={view.disabled}>
          {t("remoteFetch.cancel")}
        </Button>
        <Button onClick={view.onSave} disabled={readiness !== "ready"} aria-busy={readiness === "publishing"}>
          <HardDriveDownload className="h-4 w-4" />
          {readiness === "read_only" ? t("remoteFetch.previewOnly") : t("remoteFetch.publishFetch")}
        </Button>
      </div>
    </div>
  );
}

function FooterStatus({ view }: { view: RemoteFetchViewProps }) {
  const { t } = useTranslation();
  const { plan, readiness } = view;
  if (readiness === "failed") {
    return (
      <FailureNotice
        className="flex-1"
        size="line"
        title={t("remoteFetch.planFailed")}
        error={view.planError}
        onRetry={view.onRetryPlan}
      />
    );
  }
  if (readiness === "empty") {
    return <span className="truncate text-muted-foreground">{t("remoteFetch.chooseFiles")}</span>;
  }
  if (readiness === "checking" || readiness === "publishing") {
    return (
      <>
        <Loader2 className="h-4 w-4 shrink-0 animate-spin text-muted-foreground" />
        <span className="truncate text-muted-foreground">
          {readiness === "checking" ? t("remoteFetch.checkingPlan") : t("fetchCompose.applying")}
        </span>
      </>
    );
  }
  if (!plan) return null;
  if (readiness === "blocked") {
    return (
      <>
        <AlertTriangle className="h-4 w-4 shrink-0 text-error" />
        <span className="truncate text-error-foreground">
          {t("remoteFetch.statusBlocked", { count: Math.max(plan.summary.conflict, plan.fetchRoot.conflict ? 1 : 0) })}
        </span>
      </>
    );
  }
  return (
    <>
      <CheckCircle2 className="h-4 w-4 shrink-0 text-success" />
      <span className="truncate">
        {readiness === "read_only"
          ? t("remoteFetch.statusPreviewOnly", { count: plan.summary.promote })
          : t("remoteFetch.statusReady", { count: plan.summary.promote })}
      </span>
    </>
  );
}
