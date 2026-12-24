import { Cloud, CopyCheck, FolderCog, RefreshCw, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { LibraryOfflineNotice } from "@/components/library-offline/LibraryOfflineNotice";
import { ActionMenu, type ActionMenuItem } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogHeader } from "@/components/ui/dialog";
import { FloatingSelect } from "@/components/ui/floating-select";
import { ConfirmMediaBatchDeleteDialog } from "@/features/work-detail/dialogs/ConfirmMediaBatchDeleteDialog";
import { DeleteFolderDialog, type FolderDeletion } from "@/features/work-detail/folder-edit/DeleteFolderDialog";
import type { PendingDeletion } from "@/features/work-detail/folder-edit/fileWorkspaceModel";
import {
  CURRENT_FOLDER_RESOURCE,
  currentFileKey,
  folderEditResourceItemKey,
  localFolderFiles,
  withFolderEditPaths,
  type FolderEditResultEntry,
  type FolderEditTarget,
} from "@/features/work-detail/folder-edit/folderEditModel";
import { FolderEditMergeConfirmDialog } from "@/features/work-detail/folder-edit/FolderEditMergeConfirmDialog";
import {
  folderWorkspaceHasPlaces,
  type FolderWorkspaceManage,
} from "@/features/work-detail/folder-edit/folderWorkspace";
import { useCanCheckSources } from "@/features/work-detail/folder-edit/FolderWorkspaceColumns";
import { FolderLyricsNote, ManagedLyricsTag } from "@/features/work-detail/folder-edit/FolderWorkspaceTools";
import { FolderWorkspaceView } from "@/features/work-detail/folder-edit/FolderWorkspaceView";
import { IdenticalFolderCount } from "@/features/work-detail/folder-edit/IdenticalFiles";
import {
  useFolderEditWorkspace,
  type FolderEditInitialRemote,
} from "@/features/work-detail/folder-edit/useFolderEditWorkspace";
import { useIdenticalFiles } from "@/features/work-detail/folder-edit/useIdenticalFiles";
import { managedLyricsLanguage } from "@/features/work-detail/lyrics/managedLyricsModel";
import { isLyricsFilePath } from "@/features/work-detail/lyrics/remoteLyricsModel";
import type { MediaDeleteTarget } from "@/features/work-detail/workflows/useMediaCleanupWorkflow";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";
import type { MediaItem, WorkFolderEditResult } from "@/lib/api";
import { isLocalOffline } from "@/lib/localAvailability";
import { lyricsRootFolderName } from "@/lib/lyricsLanguage";
import { cn } from "@/lib/tailwindClassNames";

const noSelection: ReadonlySet<string> = new Set();

/** The work's folders, and what Manage files does to the work as a whole. */
export type FolderEditFolders = {
  /** The work's local folders when it has several; the workspace edits one at a time. */
  folders: { id: number; rootPath: string; availability?: string }[];
  onSelectFolder: (folderId: number) => void;
  /** Deletes the edited folder as a whole, with the work kept or forgotten. */
  deleteFolder?: FolderDeletion;
  /** Opens Manage lyrics on the lyrics Kikoto manages in this folder. */
  onManageLyrics?: () => void;
  /** Opens Manage lyrics on this folder's other lyrics, to make them lyrics of a language. */
  onManageFolderLyrics?: () => void;
  canCheckDuplicates: boolean;
  /** Indexes the edited folder again, for files changed outside Kikoto; the page reloads the work after it. */
  refresh?: { refreshing: boolean; onRefresh: () => void };
};

/**
 * Manage files of one local folder of a work: where files can come from, the
 * files of the chosen place, the folder as it will be, and everything the edit
 * deletes. The folder is the only place the edit changes; clearing a file of
 * it deletes the file when the edit is applied.
 */
export function FolderEditDialog({
  workId,
  folder,
  currentItems,
  initialRemote,
  localOnly = false,
  manage,
  onClose,
  onApplied,
}: {
  workId: number;
  folder: { id: number; rootPath: string; availability?: string };
  currentItems: MediaItem[];
  initialRemote?: FolderEditInitialRemote | null;
  /** Lists only local places, for a custom work that no remote source has. */
  localOnly?: boolean;
  manage: FolderEditFolders;
  onClose: () => void;
  onApplied: (result: WorkFolderEditResult) => void;
}) {
  const { t } = useTranslation();
  // A folder on an offline storage pool cannot be read, refreshed, or changed until its disk is back.
  if (isLocalOffline(folder.availability)) {
    return (
      <Dialog onClose={onClose} size="workspace" marker="folder-edit">
        <DialogHeader
          title={t("libraryDetail.manageFiles")}
          icon={<FolderCog className="h-4 w-4" />}
          onClose={onClose}
          closeLabel={t("content.close")}
        />
        {manage.folders.length > 1 && (
          <div className="shrink-0 border-b px-3 py-2 sm:px-5">
            <FolderPicker folder={folder} manage={manage} disabled={false} />
          </div>
        )}
        <DialogBody>
          <LibraryOfflineNotice detail={t("libraryOffline.editBlocked")} />
        </DialogBody>
      </Dialog>
    );
  }
  return (
    <FolderEditWorkspaceDialog
      workId={workId}
      folder={folder}
      currentItems={currentItems}
      initialRemote={initialRemote}
      localOnly={localOnly}
      manage={manage}
      onClose={onClose}
      onApplied={onApplied}
    />
  );
}

function FolderEditWorkspaceDialog({
  workId,
  folder,
  currentItems,
  initialRemote,
  localOnly,
  manage,
  onClose,
  onApplied,
}: {
  workId: number;
  folder: { id: number; rootPath: string; availability?: string };
  currentItems: MediaItem[];
  initialRemote?: FolderEditInitialRemote | null;
  localOnly: boolean;
  manage: FolderEditFolders;
  onClose: () => void;
  onApplied: (result: WorkFolderEditResult) => void;
}) {
  const { t } = useTranslation();
  const auth = useAuth();
  const target = useMemo<FolderEditTarget>(
    () => ({ workId, folderId: folder.id, rootPath: folder.rootPath }),
    [folder.id, folder.rootPath, workId],
  );
  const workspace = useFolderEditWorkspace({
    target,
    currentItems,
    initialRemote,
    localOnly,
    demo: auth.demoMode,
    onApplied,
  });
  // The folder is deleted by its files, so an empty one offers nothing to delete.
  const hasFiles = useMemo(() => localFolderFiles(currentItems, folder.id).length > 0, [currentItems, folder.id]);
  const [confirmation, setConfirmation] = useState<MediaDeleteTarget[] | null>(null);
  const [reviewingMerge, setReviewingMerge] = useState(false);
  const removalTargets = useMemo<MediaDeleteTarget[]>(
    () =>
      workspace.removedFiles
        .filter((file) => file.locationId !== null)
        .map((file) => ({
          kind: "local",
          locationId: file.locationId!,
          workId,
          title: file.name,
          path: `${target.rootPath.replace(/\/+$/, "")}/${file.path}`,
          sizeBytes: file.sizeBytes,
        })),
    [target.rootPath, workId, workspace.removedFiles],
  );
  const merging = (workspace.request.mergeFolderIds?.length ?? 0) > 0;
  // A merge deletes folders, so it always takes its own review; the review
  // also counts the files the edit removes from this folder.
  const startApply = () => {
    if (merging) setReviewingMerge(true);
    else if (removalTargets.length > 0) setConfirmation(removalTargets);
    else void workspace.apply();
  };
  const moveCount = workspace.request.moves?.length ?? 0;
  const statusReady = [
    t("folderEdit.statusReady", { add: workspace.addCount, remove: workspace.removeCount }),
    ...(moveCount > 0 ? [t("folderEdit.statusMove", { count: moveCount })] : []),
    ...(merging ? [t("folderEdit.statusMerge", { count: workspace.request.mergeFolderIds?.length ?? 0 })] : []),
  ].join(" · ");

  const kept = workspace.selection[CURRENT_FOLDER_RESOURCE] ?? noSelection;
  const setKept = (paths: readonly string[], keep: boolean) =>
    workspace.setSelected(CURRENT_FOLDER_RESOURCE, withFolderEditPaths(kept, paths, keep));
  // While the folder is read again, the workspace holds still as it does while an edit is applied.
  const refreshing = manage.refresh?.refreshing ?? false;
  const shownWorkspace = refreshing ? { ...workspace, applying: true } : workspace;
  const identical = useIdenticalFiles({
    workId,
    files: workspace.currentFiles,
    resources: workspace.resources,
    kept,
    setKept: (next) => workspace.setSelected(CURRENT_FOLDER_RESOURCE, next),
    disabled: shownWorkspace.applying,
  });
  const folderLyricsCount = useMemo(
    () =>
      workspace.currentFiles.filter((file) => isLyricsFilePath(file.path) && managedLyricsLanguage(file.path) === null)
        .length,
    [workspace.currentFiles],
  );
  const keep = (item: PendingDeletion) => {
    if (item.kind === "cleared") setKept([item.path], true);
    else if (item.kind === "replaced")
      workspace.setDecision({
        itemKey: item.incoming.itemKey,
        sourceId: 0,
        resolution: "keep_local",
        targetPath: item.incoming.targetPath,
      });
    else workspace.merge?.setMerged(item.resource, false);
  };
  // A file of this folder is deleted with the edit; a file the edit adds is simply not added.
  const discard = (entry: FolderEditResultEntry) => {
    const own = currentFileKey("");
    if (entry.key.startsWith(own)) {
      setKept([entry.key.slice(own.length)], false);
      return;
    }
    for (const resource of workspace.resources) {
      const state = workspace.files[resource.id];
      if (resource.kind === "current" || state?.status !== "ready") continue;
      const file = state.files.find((candidate) => folderEditResourceItemKey(resource, candidate.path) === entry.key);
      if (!file) continue;
      const selected = workspace.selection[resource.id] ?? noSelection;
      workspace.setSelected(resource.id, withFolderEditPaths(selected, [file.path], false));
      return;
    }
  };
  const busy = shownWorkspace.applying;
  const changed = workspace.undo?.canUndo ?? false;
  const canFindIdentical = Boolean(manage.canCheckDuplicates) && workspace.currentFiles.length > 0;
  const canCheckSources = useCanCheckSources(shownWorkspace);
  const remoteCheck = workspace.remoteCheck;
  // What a wide workspace shows as buttons in This folder's head.
  const folderActions = (showFolder: () => void): ActionMenuItem[] => [
    ...(canFindIdentical
      ? [
          {
            key: "identical",
            label: t(identical.check.again ? "fileWorkspace.identical.findAgain" : "fileWorkspace.identical.find"),
            hint: identical.check.again ? undefined : t("fileWorkspace.identical.intro.time"),
            icon: <CopyCheck className="h-4 w-4" />,
            disabled: busy || identical.check.running,
            onSelect: () => {
              // The files' own view shows the progress and what the check found.
              showFolder();
              identical.check.start();
            },
          },
        ]
      : []),
    ...(manage.refresh
      ? [
          {
            key: "refresh",
            label: t("fileWorkspace.refresh"),
            hint: changed ? t("fileWorkspace.refreshBlocked") : undefined,
            icon: <RefreshCw className="h-4 w-4" />,
            disabled: busy || changed,
            onSelect: manage.refresh.onRefresh,
          },
        ]
      : []),
    // The places' own view holds the check while there are any.
    ...(remoteCheck && canCheckSources && !folderWorkspaceHasPlaces(workspace)
      ? [
          {
            key: "check-sources",
            label: t(remoteCheck.checking ? "folderEdit.checkingRemote" : "folderEdit.checkRemote"),
            icon: <Cloud className="h-4 w-4" />,
            disabled: busy || remoteCheck.checking || workspace.sourcesStatus === "loading",
            onSelect: remoteCheck.check,
          },
        ]
      : []),
  ];
  const manageExtras: FolderWorkspaceManage = {
    titleMenu: (showFolder) => (
      <FolderMenu
        actions={folderActions(showFolder)}
        rootPath={folder.rootPath}
        deletion={manage.deleteFolder}
        disabled={busy || !hasFiles}
      />
    ),
    folderPicker:
      manage.folders.length > 1 ? <FolderPicker folder={folder} manage={manage} disabled={busy} /> : undefined,
    refresh: manage.refresh ? <RefreshFolder refresh={manage.refresh} disabled={busy} changed={changed} /> : undefined,
    menu: <FolderMenu rootPath={folder.rootPath} deletion={manage.deleteFolder} disabled={busy || !hasFiles} />,
    thisFolderTools:
      manage.onManageFolderLyrics && folderLyricsCount > 0 ? (
        <FolderLyricsNote count={folderLyricsCount} onOpen={manage.onManageFolderLyrics} />
      ) : undefined,
    identical: canFindIdentical ? identical : undefined,
    folderNote: (path, files) => {
      const count = identical.count > 0 ? files.filter((file) => identical.paths.has(file)).length : 0;
      if (path !== lyricsRootFolderName && count === 0) return null;
      return (
        <>
          {count > 0 && <IdenticalFolderCount count={count} />}
          {path === lyricsRootFolderName && <ManagedLyricsTag onManageLyrics={manage.onManageLyrics} />}
        </>
      );
    },
    pending: workspace.pendingDeletions,
    onKeep: keep,
    onDiscard: discard,
  };

  return (
    <>
      <FolderWorkspaceView
        workspace={shownWorkspace}
        title={t("libraryDetail.manageFiles")}
        icon={<FolderCog className="h-4 w-4" />}
        marker="folder-edit"
        emptyResult={t("folderEdit.emptyResult")}
        statusIdle={t("folderEdit.statusIdle")}
        statusReady={statusReady}
        applyingLabel={refreshing ? t("fileWorkspace.refreshing") : t("folderEdit.applying")}
        applyLabel={t("folderEdit.apply")}
        initialPane="select"
        manage={manageExtras}
        onClose={onClose}
        onApply={startApply}
      />
      {reviewingMerge && (
        <FolderEditMergeConfirmDialog
          workId={workId}
          request={workspace.request}
          merges={workspace.mergePlan}
          removeCount={removalTargets.length}
          applying={workspace.applying}
          onCancel={() => setReviewingMerge(false)}
          onConfirm={(reviewed) => {
            setReviewingMerge(false);
            void workspace.apply(reviewed);
          }}
        />
      )}
      {confirmation && (
        <ConfirmMediaBatchDeleteDialog
          targets={confirmation}
          deleting={workspace.applying}
          onCancel={() => setConfirmation(null)}
          onConfirm={() => {
            setConfirmation(null);
            void workspace.apply();
          }}
        />
      )}
    </>
  );
}

/** Reads the folder from disk again, once the edit has no changes, so it never replaces files a change refers to. */
function RefreshFolder({
  refresh,
  disabled,
  changed,
}: {
  refresh: NonNullable<FolderEditFolders["refresh"]>;
  disabled: boolean;
  /** Whether the edit has changes that are not applied. */
  changed: boolean;
}) {
  const { t } = useTranslation();
  return (
    <Button
      variant="ghost"
      size="sm"
      className="text-muted-foreground"
      disabled={disabled || changed}
      title={changed ? t("fileWorkspace.refreshBlocked") : t("fileWorkspace.refreshHint")}
      onClick={refresh.onRefresh}
    >
      <RefreshCw className={cn("h-4 w-4", refresh.refreshing && "animate-spin")} />
      {t("fileWorkspace.refresh")}
    </Button>
  );
}

function folderOptions(manage: FolderEditFolders, t: (key: string) => string) {
  return manage.folders.map((candidate) => ({
    value: String(candidate.id),
    label: isLocalOffline(candidate.availability)
      ? `${t("libraryOffline.badge")} · ${candidate.rootPath}`
      : candidate.rootPath,
  }));
}

/** Switches Manage files to another of the work's folders. */
function FolderPicker({
  folder,
  manage,
  disabled,
}: {
  folder: { id: number };
  manage: FolderEditFolders;
  disabled: boolean;
}) {
  const { t } = useTranslation();
  return (
    <FloatingSelect
      value={String(folder.id)}
      options={folderOptions(manage, t)}
      onValueChange={(value) => manage.onSelectFolder(Number(value))}
      ariaLabel={t("libraryDetail.manageFolder")}
      disabled={disabled}
      className="h-8 w-full min-w-0 bg-background font-mono text-xs"
    />
  );
}

/**
 * The folder's overflow menu: `actions`, and deleting the folder as a whole,
 * which has its own confirmation and is kept apart from the edit's own file
 * changes.
 */
function FolderMenu({
  actions = [],
  rootPath,
  deletion,
  disabled,
}: {
  actions?: ActionMenuItem[];
  rootPath: string;
  deletion: FolderDeletion | undefined;
  disabled: boolean;
}) {
  const { t } = useTranslation();
  const sheet = useMobileNavigationLayout();
  const [deleting, setDeleting] = useState(false);
  if (actions.length === 0 && !deletion) return null;
  return (
    <>
      <ActionMenu
        quiet
        sheet={sheet}
        align="end"
        label={t("fileWorkspace.moreActions")}
        buttonLabel=""
        buttonLabelClassName="hidden"
        triggerClassName="touch-target h-8 w-8 text-muted-foreground"
        items={[
          ...actions,
          ...(deletion
            ? [
                {
                  key: "delete-folder",
                  label: t("fileWorkspace.deleteFolder.action"),
                  icon: <Trash2 className="h-4 w-4" />,
                  destructive: true,
                  disabled: disabled || deletion.deleting,
                  onSelect: () => setDeleting(true),
                },
              ]
            : []),
        ]}
      />
      {deletion &&
        deleting &&
        // Portaled: the workspace panel's backdrop-filter would otherwise contain and clip this fixed overlay.
        createPortal(
          <DeleteFolderDialog rootPath={rootPath} deletion={deletion} onClose={() => setDeleting(false)} />,
          document.body,
        )}
    </>
  );
}
