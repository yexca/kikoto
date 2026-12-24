import { useMemo, useRef } from "react";
import { flushSync } from "react-dom";
import { useTranslation } from "react-i18next";

import { toastFromError, useToast } from "@/components/ui/toast";
import { useStableCallback } from "@/hooks/useStableCallback";
import { api, type RecordFavorites } from "@/lib/api";

/** The ids of the open folder's favorite children; a folder and a file may share a number. */
export type RecordFavoriteIds = { folders: ReadonlySet<number>; files: ReadonlySet<number> };

/** Applies an update that may take away the control in focus, which then moves to the next one still there. */
function updateKeepingFocus(update: () => void) {
  const focused = document.activeElement;
  const controls = Array.from(document.querySelectorAll("button"));
  flushSync(update);
  if (!focused || focused.isConnected) return;
  const after = controls.slice(controls.findIndex((control) => control === focused) + 1);
  after.find((control) => control.isConnected && !control.disabled)?.focus({ preventScroll: true });
}

/**
 * Which of the open folder's children the viewer marked, and marking them.
 * The listing carries every favorite of the folder, so the marks on its tiles
 * and rows follow that list alone. `listedFolderId` is the open folder as the
 * server names it, 0 for the root, and `show` takes the list a change answers
 * with.
 */
export function useRecordFavorites({
  folderId,
  listedFolderId,
  favorites,
  show,
}: {
  folderId: number;
  listedFolderId: number;
  favorites: RecordFavorites | null;
  show: (folderId: number, favorites: RecordFavorites) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const ids = useMemo<RecordFavoriteIds>(() => {
    const files = favorites ? [...favorites.videos, ...favorites.photos, ...favorites.files] : [];
    return {
      folders: new Set(favorites?.folders.map((folder) => folder.id)),
      files: new Set(files.map((file) => file.id)),
    };
  }, [favorites]);

  // One change at a time, so the last answer is the latest list.
  const changes = useRef<Promise<void>>(Promise.resolve());
  const toggle = useStableCallback((kind: "file" | "folder", id: number) => {
    const favorite = !(kind === "folder" ? ids.folders : ids.files).has(id);
    changes.current = changes.current.then(async () => {
      try {
        const answer = await api.setRecordFavorite(kind, id, favorite);
        if (answer.folderId === listedFolderId) updateKeepingFocus(() => show(folderId, answer.favorites));
      } catch (error) {
        toast.notify(toastFromError(error, t("records.favorite.failed")));
      }
    });
  });
  return { ids, toggle };
}
