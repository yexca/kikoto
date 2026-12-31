import { AlertTriangle, CheckCircle2, Loader2, Redo2, Undo2 } from "lucide-react";
import { useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { useTranslation } from "react-i18next";

import { DemoPreviewNotice } from "@/components/DemoReadOnlyNotice";
import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";
import { Dialog, DialogHeader } from "@/components/ui/dialog";
import { FileManagerPanes } from "@/features/work-detail/folder-edit/FileManagerPanes";
import { PaneSwitch } from "@/features/work-detail/folder-edit/FolderEditPanes";
import { CURRENT_FOLDER_RESOURCE, type FolderEditResource } from "@/features/work-detail/folder-edit/folderEditModel";
import {
  FolderWorkspaceNavigationContext,
  folderWorkspaceHasPlaces,
  type FolderWorkspace,
  type FolderWorkspaceManage,
  type FolderWorkspaceNavigation,
} from "@/features/work-detail/folder-edit/folderWorkspace";
import {
  ResourceColumn,
  ResultColumn,
  SelectionColumn,
  type ResultColumnView,
} from "@/features/work-detail/folder-edit/FolderWorkspaceColumns";
import { cn } from "@/lib/tailwindClassNames";

type EditPane = "sources" | "select" | "result" | "delete" | "identical";

/** The workspace width from which Manage files shows its places side by side, like a file manager. */
const WIDE_WORKSPACE_PX = 1200;

/**
 * Builds one folder in three columns: where files can come from, the files of
 * the chosen place with the role each takes, and the folder as it will be.
 * With `manage`, a fourth view lists what the edit deletes once there is any,
 * the places stay away while the edited folder is the only one, the actions
 * for the whole folder are in a menu beside the title, and a wide workspace
 * shows its places side by side instead.
 */
export function FolderWorkspaceView({
  workspace,
  title,
  description,
  icon,
  marker,
  hints,
  banner,
  notice,
  emptyResult,
  statusIdle,
  statusReady,
  applyingLabel,
  applyLabel,
  initialPane = "sources",
  manage,
  onClose,
  onApply,
}: {
  workspace: FolderWorkspace;
  title: string;
  description?: string;
  icon: ReactNode;
  marker: string;
  /** What selecting a file of a place does, where the place's own mark does not say it. */
  hints?: (resource: FolderEditResource) => string | undefined;
  /** Shown below the title in every view, for what a viewer should know before choosing files. */
  banner?: ReactNode;
  /** Shown above the final folder, such as a folder that needs review. */
  notice?: ReactNode;
  emptyResult: string;
  statusIdle: string;
  statusReady: string;
  applyingLabel: string;
  applyLabel: string;
  initialPane?: EditPane;
  manage?: FolderWorkspaceManage;
  onClose: () => void;
  onApply: () => void;
}) {
  const { t } = useTranslation();
  const [chosenPane, setPane] = useState<EditPane>(initialPane === "delete" ? "result" : initialPane);
  const [resultView, setResultView] = useState<ResultColumnView>(initialPane === "delete" ? "delete" : "folder");
  const body = useRef<HTMLDivElement | null>(null);
  const width = useElementWidth(body);
  const wide = Boolean(manage) && width >= WIDE_WORKSPACE_PX;
  const reviewing = Boolean(manage?.identical?.review);
  const places = !manage || folderWorkspaceHasPlaces(workspace);
  const pane = chosenPane === "sources" && !places ? "select" : chosenPane;
  // Manage files counts only what the edit changes or found, so an untouched folder shows no numbers.
  const paneCounts: Record<EditPane, number | undefined> = {
    sources: manage ? undefined : workspace.resources.length,
    select: manage ? workspace.additionCount || undefined : workspace.additionCount,
    result: manage
      ? undefined
      : workspace.result.filter((entry) => entry.state !== "remove" && entry.state !== "excluded").length,
    delete: manage?.pending.files || undefined,
    identical: manage?.identical?.count,
  };
  // What the edit deletes and the identical files are views of the final folder's column.
  const view = pane === "result" && !(resultView === "identical" && !reviewing) ? resultView : "folder";
  const shownPane: EditPane = pane === "result" && view !== "folder" ? view : pane;
  const panes: EditPane[] = [
    ...(places ? (["sources"] as const) : []),
    "select",
    "result",
    // It stays while it is shown, so keeping its last file does not switch the view.
    ...(manage && (manage.pending.groups.length > 0 || shownPane === "delete") ? (["delete"] as const) : []),
    ...(reviewing ? (["identical"] as const) : []),
  ];
  const showPane = (next: EditPane) => {
    const asView = next === "delete" || next === "identical" || next === "result";
    setPane(asView ? "result" : next);
    if (asView) setResultView(next === "result" ? "folder" : next);
  };
  const showFolder = () => {
    const folder = workspace.resources.find((resource) => resource.id === CURRENT_FOLDER_RESOURCE);
    if (folder) workspace.selectResource(folder);
    setPane("select");
  };
  // In a narrow workspace the review is a view of its own, and a file is not shown in its place.
  const navigation = useMemo<FolderWorkspaceNavigation>(
    () => ({
      showIdenticalReview: () => {
        setPane("result");
        setResultView("identical");
      },
    }),
    [],
  );
  return (
    <Dialog
      onClose={onClose}
      size="workspace"
      dismissible={!workspace.applying}
      marker={marker}
      className="bg-background"
    >
      <DialogHeader
        title={title}
        description={description}
        icon={icon}
        actions={!wide && manage?.titleMenu?.(showFolder)}
        onClose={onClose}
        closeLabel={t("content.close")}
      />
      {workspace.demo && (
        <div className="shrink-0 border-b px-4 py-2">
          <DemoPreviewNotice surface="folderEdit" />
        </div>
      )}
      {banner}
      {!wide && manage?.folderPicker && <div className="shrink-0 border-b px-3 py-2">{manage.folderPicker}</div>}
      {!wide && (
        <PaneSwitch
          panes={panes.map((value) => ({
            value,
            label:
              value === "delete"
                ? t("fileWorkspace.pending.short")
                : value === "identical"
                  ? t("fileWorkspace.identical.pane")
                  : t(`folderEdit.pane.${value}`),
            count: paneCounts[value],
          }))}
          value={shownPane}
          onChange={showPane}
        />
      )}
      <FolderWorkspaceNavigationContext.Provider value={navigation}>
        <div ref={body} className="flex min-h-0 flex-1 flex-col">
          {wide && manage ? (
            <FileManagerPanes workspace={workspace} manage={manage} notice={notice} emptyResult={emptyResult} />
          ) : (
            <div
              className={cn(
                "flex min-h-0 flex-1 flex-col lg:grid",
                places
                  ? "lg:grid-cols-[17rem_minmax(0,1fr)_minmax(0,25rem)]"
                  : "lg:grid-cols-[minmax(0,1fr)_minmax(0,25rem)]",
              )}
            >
              {places && (
                <ResourceColumn
                  workspace={workspace}
                  active={pane === "sources"}
                  onSelect={(resource) => {
                    workspace.selectResource(resource);
                    setPane("select");
                  }}
                />
              )}
              <SelectionColumn
                workspace={workspace}
                resource={workspace.activeResource}
                hint={hints?.(workspace.activeResource)}
                active={pane === "select"}
                manage={manage}
              />
              <ResultColumn
                workspace={workspace}
                notice={notice}
                emptyResult={emptyResult}
                active={pane === "result"}
                manage={manage}
                view={manage ? view : "folder"}
                onViewChange={setResultView}
              />
            </div>
          )}
        </div>
      </FolderWorkspaceNavigationContext.Provider>
      <WorkspaceFooter
        workspace={workspace}
        statusIdle={statusIdle}
        statusReady={statusReady}
        applyingLabel={applyingLabel}
        applyLabel={applyLabel}
        // The menu closes on Check sources, so a narrow workspace says here that it runs.
        checkingSources={!wide && Boolean(manage) && !places && Boolean(workspace.remoteCheck?.checking)}
        compact={Boolean(manage)}
        onReviewConflicts={() => showPane("result")}
        onApply={onApply}
      />
    </Dialog>
  );
}

/** Follows an element's width, so a layout can depend on the room its container has. */
function useElementWidth(ref: RefObject<HTMLElement | null>) {
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    setWidth(element.getBoundingClientRect().width);
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    observer.observe(element);
    return () => observer.disconnect();
  }, [ref]);
  return width;
}

function WorkspaceFooter({
  workspace,
  statusIdle,
  statusReady,
  applyingLabel,
  applyLabel,
  checkingSources,
  compact,
  onReviewConflicts,
  onApply,
}: {
  workspace: FolderWorkspace;
  statusIdle: string;
  statusReady: string;
  applyingLabel: string;
  applyLabel: string;
  checkingSources: boolean;
  /** Keeps to one row on a phone: the status wraps, and Undo is an icon that shows once it applies. */
  compact: boolean;
  onReviewConflicts: () => void;
  onApply: () => void;
}) {
  const { t } = useTranslation();
  const { readiness, undo } = workspace;
  const collision = workspace.arrange?.collision ?? null;
  const line = compact ? "line-clamp-2 min-w-0 break-words sm:line-clamp-1" : "truncate";
  return (
    <div
      className={cn(
        "flex shrink-0 items-center gap-x-3 gap-y-2 border-t bg-muted/35 px-3 py-2.5 sm:px-5",
        !compact && "flex-wrap",
      )}
    >
      <div
        aria-live="polite"
        className={cn(
          "flex min-h-8 min-w-0 items-center gap-2",
          compact ? "flex-1 text-xs sm:text-sm" : "basis-full text-sm sm:basis-0 sm:flex-1",
        )}
      >
        {collision !== null ? (
          <>
            <AlertTriangle className="h-4 w-4 shrink-0 text-error" />
            <span className={cn(line, "text-error-foreground")} title={collision}>
              {t("folderEdit.collision", { path: collision })}
            </span>
          </>
        ) : workspace.planError !== null ? (
          <FailureNotice
            className="flex-1 py-1"
            size="line"
            title={t("folderEdit.planFailed")}
            error={workspace.planError}
            onRetry={workspace.retryPlan}
          />
        ) : readiness === "refreshing" || workspace.applying ? (
          <>
            <Loader2 className="h-4 w-4 shrink-0 animate-spin text-muted-foreground" />
            <span className={cn(line, "text-muted-foreground")}>
              {workspace.applying ? applyingLabel : t("remoteFetch.refreshingPreview")}
            </span>
          </>
        ) : readiness === "blocked" ? (
          <>
            <AlertTriangle className="h-4 w-4 shrink-0 text-error" />
            <span className={cn(line, "text-error-foreground")}>
              {t("folderEdit.statusBlocked", { count: workspace.conflictCount })}
            </span>
            <Button variant="ghost" size="sm" className="shrink-0 px-2 lg:hidden" onClick={onReviewConflicts}>
              {t("remoteFetch.review")}
            </Button>
          </>
        ) : readiness === "ready" ? (
          <>
            <CheckCircle2 className="h-4 w-4 shrink-0 text-success" />
            <span className={line}>{statusReady}</span>
          </>
        ) : checkingSources ? (
          <>
            <Loader2 className="h-4 w-4 shrink-0 animate-spin text-muted-foreground" />
            <span className={cn(line, "text-muted-foreground")}>{t("folderEdit.checkingRemote")}</span>
          </>
        ) : undo?.canRestore ? (
          <>
            <span className={cn(line, "text-muted-foreground")}>{t("fileWorkspace.undone")}</span>
            <Button variant="ghost" size="sm" className="shrink-0 px-2" onClick={undo.restore}>
              <Redo2 className="h-4 w-4" />
              {t("fileWorkspace.restore")}
            </Button>
          </>
        ) : (
          <span className={cn(line, "text-muted-foreground")}>{statusIdle}</span>
        )}
      </div>
      <div className="ml-auto flex shrink-0 gap-2">
        {undo && (
          <Button
            variant="ghost"
            className={cn(
              compact && "max-sm:w-[var(--control-icon-size)] max-sm:px-0",
              compact && !undo.canUndo && "max-sm:hidden",
            )}
            disabled={!undo.canUndo || workspace.applying}
            title={t("fileWorkspace.undoAllHint")}
            onClick={undo.undoAll}
          >
            <Undo2 className="h-4 w-4" />
            <span className={cn(compact && "max-sm:sr-only")}>{t("fileWorkspace.undoAll")}</span>
          </Button>
        )}
        <Button
          onClick={onApply}
          disabled={
            workspace.demo ||
            readiness !== "ready" ||
            workspace.applying ||
            workspace.planError !== null ||
            collision !== null
          }
        >
          <CheckCircle2 className="h-4 w-4" />
          {applyLabel}
        </Button>
      </div>
    </div>
  );
}
