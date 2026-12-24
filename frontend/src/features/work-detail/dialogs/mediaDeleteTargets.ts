import type { DeleteReviewItem } from "@/components/delete-review";
import type { TreeNode, TreeTrack } from "@/features/work-detail/media/mediaTreeModel";
import type { MediaCleanupMode, MediaDeleteTarget } from "@/features/work-detail/workflows/useMediaCleanupWorkflow";
import { naturalNameCompare } from "@/lib/naturalNameOrder";

export function directoryManageTargets(
  root: TreeNode,
  options: { allowCacheDelete?: boolean; allowLocalDelete?: boolean },
) {
  return sortedFilesDeep(root).flatMap((file) => mediaDeleteTargetsForFile(file, options));
}

export function mediaDeleteTargetsForFile(
  file: TreeTrack,
  options: { allowCacheDelete?: boolean; allowLocalDelete?: boolean },
) {
  const targets: MediaDeleteTarget[] = [];
  if (options.allowCacheDelete && file.cacheAvailable && file.cacheLocationId !== null) {
    targets.push({
      kind: "cache",
      locationId: file.cacheLocationId,
      workId: 0,
      title: file.title,
      path: file.cachePath,
      sizeBytes: file.sizeBytes,
    });
  }
  if (options.allowLocalDelete && file.localAvailable && file.localLocationId !== null) {
    targets.push({
      kind: "local",
      locationId: file.localLocationId,
      workId: 0,
      title: file.title,
      path: file.localPath,
      sizeBytes: file.sizeBytes,
    });
  }
  return targets;
}

/**
 * What deleting a work's folder deletes: its files, then the folder itself,
 * which the server removes only once it is empty. Forgetting the work also
 * takes the cached copies of its files. Without a local file inside the folder
 * there is nothing to name the folder by.
 */
export function deleteFolderTargets(
  root: TreeNode,
  folder: { id: number; rootPath: string },
  workId: number,
  mode: MediaCleanupMode,
): MediaDeleteTarget[] {
  const files = directoryManageTargets(root, {
    allowCacheDelete: mode === "files_and_forget_work",
    allowLocalDelete: true,
  }).map((target) => ({
    ...target,
    workId,
  }));
  const representative = sortedFilesDeep(root).find(
    (file) => file.localAvailable && file.localLocationId !== null && file.localFolderId === folder.id,
  );
  if (!representative?.localLocationId) return [];
  return [
    ...files,
    {
      kind: "local_root",
      locationId: representative.localLocationId,
      folderId: folder.id,
      expectedPath: folder.rootPath,
      title: folder.rootPath,
      path: folder.rootPath,
      sizeBytes: null,
      workId,
    },
  ];
}

/**
 * The files a deletion lists. They say whether they are cached or local only
 * when both are deleted, and paths below `rootPath` leave it out.
 */
export function mediaDeleteReviewItems(
  targets: readonly MediaDeleteTarget[],
  kindLabel: (target: MediaDeleteTarget) => string,
  rootPath = "",
): DeleteReviewItem[] {
  const mixed = new Set(targets.map((target) => target.kind)).size > 1;
  const prefix = rootPath ? `${rootPath}/` : "";
  return targets.map((target) => ({
    ...(mixed ? { label: kindLabel(target) } : {}),
    path:
      prefix && target.kind === "local" && target.path.startsWith(prefix)
        ? target.path.slice(prefix.length)
        : target.path,
  }));
}

export function mediaDeleteTargetKey(target: MediaDeleteTarget) {
  return `${target.kind}:${target.folderId ?? target.locationId}`;
}

export function sortedFilesDeep(node: TreeNode) {
  const files = [...node.files];
  for (const child of node.children.values()) {
    files.push(...sortedFilesDeep(child));
  }
  return files.sort((a, b) => naturalNameCompare(a.sourcePath || a.title, b.sourcePath || b.title));
}
