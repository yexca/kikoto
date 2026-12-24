import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { DeleteReviewDialog } from "@/components/delete-review";
import { mediaDeleteReviewItems } from "@/features/work-detail/dialogs/mediaDeleteTargets";
import { mediaDeleteTargetKindLabel } from "@/features/work-detail/dialogs/mediaFilePresentation";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import type { MediaCleanupMode, MediaDeleteTarget } from "@/features/work-detail/workflows/useMediaCleanupWorkflow";
import { cn } from "@/lib/tailwindClassNames";

/** Deleting a whole local folder of a work. */
export type FolderDeletion = {
  /** Everything deleted with the folder; forgetting the work also takes its cached copies. */
  targets: (mode: MediaCleanupMode) => MediaDeleteTarget[];
  /** Whether the viewer may forget the work with the folder, which must be its only one. */
  canForget: boolean;
  deleting: boolean;
  onConfirm: (targets: MediaDeleteTarget[], mode: MediaCleanupMode) => void;
};

const modes = ["files_only", "files_and_forget_work"] as const satisfies readonly MediaCleanupMode[];

/**
 * Asks before a work's folder is deleted, and whether the work stays in the
 * library or is forgotten with it. Keeping the work is the default, since a
 * forgotten work takes every user's records with it.
 */
export function DeleteFolderDialog({
  rootPath,
  deletion,
  onClose,
}: {
  rootPath: string;
  deletion: FolderDeletion;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<MediaCleanupMode>("files_only");
  // What was listed when the dialog opened is what is deleted.
  const [targets] = useState(() => ({
    files_only: deletion.targets("files_only"),
    files_and_forget_work: deletion.canForget ? deletion.targets("files_and_forget_work") : [],
  }));
  const files = useMemo(() => targets[mode].filter((target) => target.kind !== "local_root"), [mode, targets]);
  const sizeBytes = files.reduce((sum, file) => sum + (file.sizeBytes ?? 0), 0);
  const forget = mode === "files_and_forget_work";
  return (
    <DeleteReviewDialog
      title={t("fileWorkspace.deleteFolder.title")}
      description={deletion.canForget ? undefined : t("libraryDetail.deleteKeepsWork")}
      folder={{
        name: rootPath,
        detail: t("fileWorkspace.pending.total", { count: files.length, size: formatBytes(sizeBytes) }),
      }}
      items={mediaDeleteReviewItems(files, mediaDeleteTargetKindLabel, rootPath)}
      scope={mode}
      confirmLabel={t(forget ? "fileWorkspace.deleteFolder.confirmForget" : "fileWorkspace.deleteFolder.action")}
      deleting={deletion.deleting}
      onCancel={onClose}
      onConfirm={() => {
        onClose();
        deletion.onConfirm(targets[mode], mode);
      }}
    >
      {deletion.canForget && (
        <fieldset className="space-y-2">
          <legend className="sr-only">{t("fileWorkspace.deleteFolder.work")}</legend>
          {modes.map((option) => (
            <label
              key={option}
              className={cn(
                "flex cursor-pointer items-start gap-2.5 rounded-md border px-3 py-2.5",
                option === mode ? "border-primary/60 bg-primary/5" : "hover:bg-muted/60",
              )}
            >
              <input
                type="radio"
                name="delete-folder-work"
                className="mt-0.5 h-4 w-4 shrink-0 accent-primary"
                checked={option === mode}
                onChange={() => setMode(option)}
              />
              <span className="min-w-0">
                <span className="block font-medium">
                  {t(option === "files_only" ? "fileWorkspace.deleteFolder.keep" : "fileWorkspace.deleteFolder.forget")}
                </span>
                <span className="mt-0.5 block text-xs leading-5 text-muted-foreground">
                  {t(
                    option === "files_only"
                      ? "fileWorkspace.deleteFolder.keepDetail"
                      : "fileWorkspace.deleteFolder.forgetDetail",
                  )}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
      )}
    </DeleteReviewDialog>
  );
}
