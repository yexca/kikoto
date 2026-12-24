import { useTranslation } from "react-i18next";

import { DeleteReviewDialog } from "@/components/delete-review";
import { mediaDeleteReviewItems } from "@/features/work-detail/dialogs/mediaDeleteTargets";
import { mediaDeleteTargetKindLabel } from "@/features/work-detail/dialogs/mediaFilePresentation";
import type { MediaDeleteTarget } from "@/features/work-detail/workflows/useMediaCleanupWorkflow";

/** Asks before the chosen files of a work are deleted; the work itself stays as it is. */
export function ConfirmMediaBatchDeleteDialog({
  targets,
  deleting,
  onCancel,
  onConfirm,
}: {
  targets: MediaDeleteTarget[];
  deleting: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const { t } = useTranslation();
  return (
    <DeleteReviewDialog
      title={t("libraryDetail.deleteFilesTitle", { count: targets.length })}
      description={t("libraryDetail.deleteKeepsWork")}
      items={mediaDeleteReviewItems(targets, mediaDeleteTargetKindLabel)}
      confirmLabel={t("libraryDetail.deleteFiles")}
      deleting={deleting}
      onCancel={onCancel}
      onConfirm={onConfirm}
    />
  );
}
