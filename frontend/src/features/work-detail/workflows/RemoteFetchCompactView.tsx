import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  FolderDown,
  HardDrive,
  HardDriveDownload,
  Languages,
  Loader2,
  X,
} from "lucide-react";
import { useId, useMemo, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { MobileSheet, MobileSheetBody, MobileSheetHeader } from "@/components/ui/mobile-sheet";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import { FamilyLocalEditionsNotice } from "@/features/work-detail/workflows/FamilyLocalEditionsNotice";
import { RemoteFetchConflictReview } from "@/features/work-detail/workflows/RemoteFetchConflictReview";
import {
  RemoteFetchArchiveRoots,
  RemoteFetchEditionList,
  RemoteFetchExtensionToggles,
  RemoteFetchRootConflictAlert,
  RemoteFetchTargetSelect,
  type RemoteFetchViewProps,
} from "@/features/work-detail/workflows/RemoteFetchParts";
import { remoteFetchConflictItems } from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";
import {
  buildRemoteFetchLocalTree,
  languageLabel,
  RemoteFetchLocalTreeNode,
  RemoteFetchResultTree,
  RemoteSelectionNode,
  translationKindLabel,
} from "@/features/work-detail/workflows/RemoteFetchWorkspaceTrees";
import type { RemoteWorkSavePlan } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

export type RemoteFetchSheet = "edition" | "destination";

const rowClassName =
  "flex min-h-11 w-full items-center gap-2.5 text-left text-sm transition-colors active:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring disabled:pointer-events-none";

/**
 * The Fetch dialog below the desktop breakpoint: one page with the files to
 * fetch and one button. What a plain Fetch does not need (another edition, the
 * final folder) waits in a sheet, and what blocks it shows above the files.
 */
export function RemoteFetchCompactView({
  sheet,
  onSheetChange,
  ...view
}: RemoteFetchViewProps & {
  /** The open sheet, held by the dialog so Escape and Back close it first. */
  sheet: RemoteFetchSheet | null;
  onSheetChange: (sheet: RemoteFetchSheet | null) => void;
}) {
  const { t } = useTranslation();
  const { plan, preparation, readiness, disabled } = view;
  const blockers = useRef<HTMLDivElement | null>(null);
  const planCurrent = readiness !== "checking" && readiness !== "failed" && readiness !== "empty";
  const openConflicts = remoteFetchConflictItems(plan, view.decisions, planCurrent).filter(({ open }) => open).length;
  const reviewBlockers = () => {
    blockers.current?.scrollIntoView({ block: "start" });
    blockers.current?.focus({ preventScroll: true });
  };
  const selectEdition = async (code: string) => {
    if (await view.onSelectEdition(code)) onSheetChange(null);
  };
  return (
    <>
      <div className="app-scroll min-h-0 flex-1 overflow-auto overscroll-contain bg-card">
        <div ref={blockers} tabIndex={-1} className="space-y-3 focus:outline-none has-[>*]:border-b has-[>*]:p-3">
          <FamilyLocalEditionsNotice preparation={preparation} editionCode={view.selectedEditionCode} />
          <RemoteFetchRootConflictAlert plan={plan} />
          <RemoteFetchConflictReview
            plan={plan}
            planCurrent={planCurrent}
            decisions={view.decisions}
            disabled={disabled}
            onDecisionChange={view.onDecisionChange}
          />
        </div>
        <EditionRow view={view} onOpen={() => onSheetChange("edition")} />
        <SelectionToolbar view={view} />
        <div className="px-1.5 py-1">
          <RemoteSelectionNode
            node={view.root}
            depth={0}
            selectedPaths={view.selectedPaths}
            planByPath={view.planByPath}
            disabled={disabled}
            touch
            onChange={view.onChange}
            isRoot
          />
        </div>
        {plan && plan.localFiles.length > 0 && <LocalFilesGroup view={view} plan={plan} />}
      </div>
      <div className="shrink-0 border-t bg-muted/35">
        {view.planError !== null && (
          <FailureNotice
            className="mx-3 mt-2.5"
            size="line"
            title={t("remoteFetch.planFailed")}
            error={view.planError}
            onRetry={view.onRetryPlan}
          />
        )}
        <DestinationRow plan={plan} onOpen={() => onSheetChange("destination")} />
        <div className="px-3 pb-3">
          <SubmitButton view={view} openConflicts={openConflicts} onReview={reviewBlockers} />
        </div>
      </div>
      <Sheet
        open={sheet === "edition"}
        title={t("remoteFetch.edition")}
        onClose={() => onSheetChange(null)}
        className="p-3"
      >
        {preparation && (
          <RemoteFetchEditionList
            preparation={preparation}
            viewingEditionCode={view.activeEditionCode || plan?.primaryCode || ""}
            selectedEditionCode={view.selectedEditionCode}
            checkingEditionCode={view.checkingEditionCode}
            sourceId={view.sourceId}
            disabled={disabled}
            onSelect={(code) => void selectEdition(code)}
          />
        )}
      </Sheet>
      <Sheet
        open={sheet === "destination"}
        title={t("remoteFetch.afterFetch")}
        onClose={() => onSheetChange(null)}
        className="space-y-3 p-3"
      >
        {plan && (
          <>
            <RemoteFetchTargetSelect
              plan={plan}
              preparation={preparation}
              activeEditionCode={view.activeEditionCode}
              targetRoot={view.targetRoot}
              disabled={disabled}
              fieldSize="lg"
              onTargetRootChange={view.onTargetRootChange}
            />
            <RemoteFetchArchiveRoots plan={plan} />
            <RemoteFetchResultTree plan={plan} decisions={view.decisions} onDecisionChange={view.onDecisionChange} />
          </>
        )}
      </Sheet>
    </>
  );
}

function Sheet({
  open,
  title,
  className,
  children,
  onClose,
}: {
  open: boolean;
  title: string;
  className?: string;
  children: ReactNode;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <MobileSheet
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
      ariaLabel={title}
    >
      <MobileSheetHeader>
        <h3 className="text-base font-semibold">{title}</h3>
        <Button variant="ghost" size="icon" aria-label={t("common.close")} onClick={onClose}>
          <X className="h-4 w-4" />
        </Button>
      </MobileSheetHeader>
      <MobileSheetBody className={className}>{children}</MobileSheetBody>
    </MobileSheet>
  );
}

/** The edition the Fetch downloads; a work with a single edition has nothing to choose. */
function EditionRow({ view, onOpen }: { view: RemoteFetchViewProps; onOpen: () => void }) {
  const { t } = useTranslation();
  const editions = view.preparation?.editions ?? [];
  if (editions.length < 2) return null;
  const edition = editions.find(
    (candidate) => candidate.primaryCode.toUpperCase() === view.selectedEditionCode.toUpperCase(),
  );
  return (
    <button
      type="button"
      className={cn(rowClassName, "border-b px-3")}
      aria-haspopup="dialog"
      disabled={view.disabled}
      onClick={onOpen}
    >
      <Languages className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="min-w-0 flex-1 truncate font-medium">
        {edition
          ? `${languageLabel(edition.metadataLanguage || edition.editionLabel, t)} · ${translationKindLabel(edition.translationKind, t)}`
          : view.selectedEditionCode}
      </span>
      <span className="shrink-0 text-xs text-muted-foreground">
        {t("remoteFetch.editionCount", { count: editions.length })}
      </span>
      <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
    </button>
  );
}

/** Selects everything or a file type; it stays in reach while the files scroll. */
function SelectionToolbar({ view }: { view: RemoteFetchViewProps }) {
  const { t } = useTranslation();
  const { allPaths, selectedPaths, selectedBytes, disabled } = view;
  const all = allPaths.length > 0 && selectedPaths.size === allPaths.length;
  return (
    <div className="sticky top-0 z-10 border-b bg-card">
      <label className="flex min-h-11 cursor-pointer items-center gap-3 px-3.5 text-sm">
        <Checkbox
          checked={all}
          indeterminate={selectedPaths.size > 0 && !all}
          disabled={disabled}
          onCheckedChange={() => view.onChange(all ? new Set() : new Set(allPaths))}
          aria-label={t("remoteFetch.selectAll")}
        />
        <span className="min-w-0 flex-1 truncate tabular-nums">
          {t("remoteFetch.selectionSummary", { selected: selectedPaths.size, total: allPaths.length })}
        </span>
        {selectedBytes !== null && selectedPaths.size > 0 && (
          <span className="shrink-0 text-xs tabular-nums text-muted-foreground">{formatBytes(selectedBytes)}</span>
        )}
      </label>
      <RemoteFetchExtensionToggles
        className="app-scroll overflow-x-auto overflow-y-hidden px-3 pb-2.5"
        allPaths={allPaths}
        selectedPaths={selectedPaths}
        disabled={disabled}
        onChange={view.onChange}
      />
    </div>
  );
}

/** The edition's own local files, which a Fetch can copy into the new folder. */
function LocalFilesGroup({ view, plan }: { view: RemoteFetchViewProps; plan: RemoteWorkSavePlan }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(view.selectedLocalPaths.size > 0);
  const contentId = useId();
  const tree = useMemo(() => buildRemoteFetchLocalTree(plan), [plan]);
  return (
    <section className="border-t">
      <button
        type="button"
        className={cn(rowClassName, "px-3.5")}
        aria-expanded={open}
        aria-controls={open ? contentId : undefined}
        onClick={() => setOpen((value) => !value)}
      >
        <HardDrive className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate">{t("remoteFetch.copyLocalFiles")}</span>
        <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
          {view.selectedLocalPaths.size}/{plan.localFiles.length}
        </span>
        <ChevronDown
          className={cn(
            "h-4 w-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
            open && "rotate-180",
          )}
          aria-hidden="true"
        />
      </button>
      {open && (
        <div id={contentId} className="px-1.5 pb-2">
          <p className="px-2 pb-1 text-xs text-muted-foreground">{t("remoteFetch.localHint")}</p>
          <RemoteFetchLocalTreeNode
            node={tree}
            depth={0}
            selectedLocalPaths={view.selectedLocalPaths}
            disabled={view.disabled}
            touch
            onChange={view.onLocalChange}
            isRoot
          />
        </div>
      )}
    </section>
  );
}

/** Where the files go, with the end of the path always in view; it opens the final folder. */
function DestinationRow({ plan, onOpen }: { plan: RemoteWorkSavePlan | null; onOpen: () => void }) {
  const { t } = useTranslation();
  if (!plan) return <div className="min-h-11" />;
  const slash = plan.saveRoot.lastIndexOf("/");
  const existing = plan.summary.skipExisting;
  return (
    <button
      type="button"
      className={cn(rowClassName, "px-3")}
      aria-haspopup="dialog"
      aria-label={`${t("remoteFetch.publishTarget")}: ${plan.saveRoot}`}
      onClick={onOpen}
    >
      <FolderDown className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="flex min-w-0 flex-1 font-mono text-xs text-muted-foreground">
        <span className="truncate">{plan.saveRoot.slice(0, Math.max(0, slash))}</span>
        <span className="shrink-0">{plan.saveRoot.slice(Math.max(0, slash))}</span>
      </span>
      {existing > 0 && (
        <span className="shrink-0 text-xs text-muted-foreground">
          {t("remoteFetch.skipsExisting", { count: existing })}
        </span>
      )}
      <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
    </button>
  );
}

/** The one command, whose words also say what the Fetch waits for. */
function SubmitButton({
  view,
  openConflicts,
  onReview,
}: {
  view: RemoteFetchViewProps;
  openConflicts: number;
  onReview: () => void;
}) {
  const { t } = useTranslation();
  const { plan, readiness } = view;
  if (readiness === "blocked") {
    return (
      <Button variant="outline" className="h-11 w-full border-error-border text-error-foreground" onClick={onReview}>
        <AlertTriangle className="h-4 w-4" aria-hidden="true" />
        {openConflicts > 0
          ? t("remoteFetch.settleFirst", { count: openConflicts })
          : t("remoteFetch.fetchFolderReview")}
      </Button>
    );
  }
  const promoted = plan?.summary.promote ?? 0;
  const label = {
    publishing: t("fetchCompose.applying"),
    checking: t("remoteFetch.checkingPlan"),
    empty: t("remoteFetch.chooseFiles"),
    failed: t("remoteFetch.publishFetch"),
    read_only: t("remoteFetch.previewOnly"),
    ready: promoted > 0 ? t("remoteFetch.fetchFiles", { count: promoted }) : t("remoteFetch.publishFetch"),
  }[readiness];
  const working = readiness === "publishing" || readiness === "checking";
  return (
    <Button className="h-11 w-full" disabled={readiness !== "ready"} aria-busy={working} onClick={view.onSave}>
      {working ? (
        <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
      ) : (
        <HardDriveDownload className="h-4 w-4" aria-hidden="true" />
      )}
      <span aria-live="polite">{label}</span>
    </Button>
  );
}
