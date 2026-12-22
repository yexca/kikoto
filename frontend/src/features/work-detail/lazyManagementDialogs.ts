import { lazyDialog } from "@/components/lazyDialog";
import { useIdlePreload } from "@/hooks/useIdlePreload";

// Browsing and playing a work need none of its file, lyrics, and translation
// management, so each of these dialogs loads outside the work detail chunk.
// Import their modules elsewhere in work detail only for types.
const folderEdit = lazyDialog(
  () => import("@/features/work-detail/folder-edit/FolderEditDialog").then((module) => module.FolderEditDialog),
  ({ onClose }) => onClose(),
);
const fetchCompose = lazyDialog(
  () => import("@/features/work-detail/folder-edit/FetchComposeDialog").then((module) => module.FetchComposeDialog),
  ({ onClose }) => onClose(),
);
const lyricsManager = lazyDialog(
  () => import("@/features/work-detail/lyrics/LyricsManagerDialog").then((module) => module.LyricsManagerDialog),
  ({ onClose }) => onClose(),
);
const translateWithAI = lazyDialog(
  () =>
    import("@/features/work-detail/translation/TranslateWithAIDialog").then((module) => module.TranslateWithAIDialog),
  ({ onClose }) => onClose(),
);

export const LazyFolderEditDialog = folderEdit.Dialog;
export const LazyFetchComposeDialog = fetchCompose.Dialog;
export const LazyLyricsManagerDialog = lyricsManager.Dialog;
export const LazyTranslateWithAIDialog = translateWithAI.Dialog;

// Manage files and Fetch into a new folder share most of their code.
function preloadFolderWorkspaces() {
  folderEdit.preload();
  fetchCompose.preload();
}

/**
 * Warms the dialogs the viewer may open while the page is idle, and only once
 * the work and its directory show, so they never compete with opening a work.
 */
export function usePreloadManagementDialogs({
  detailShown,
  folders,
  lyrics,
  translation,
}: {
  detailShown: boolean;
  folders: boolean;
  lyrics: boolean;
  translation: boolean;
}) {
  useIdlePreload(detailShown && folders, preloadFolderWorkspaces);
  useIdlePreload(detailShown && lyrics, lyricsManager.preload);
  useIdlePreload(detailShown && translation, translateWithAI.preload);
}
