import { useState } from "react";
import { useTranslation } from "react-i18next";

import { DeleteReviewDialog } from "@/components/delete-review";
import { toastFromError, useToast } from "@/components/ui/toast";
import { api, ApiError, type RecordAsset, type RecordFolder } from "@/lib/api";
import { usePlayer } from "@/player/PlayerProvider";

/** A Record file or folder whose deletion is under review. */
export type RecordDeleteTarget = { kind: "file"; asset: RecordAsset } | { kind: "folder"; folder: RecordFolder };

const refusalKeys: Record<string, string> = {
  record_asset_not_deletable: "records.delete.notDeletable",
  record_folder_not_deletable: "records.delete.folderNotDeletable",
  record_root_unavailable: "records.delete.rootUnavailable",
  record_item_changed: "records.delete.changed",
  record_asset_not_found: "records.delete.changed",
  record_folder_not_found: "records.delete.changed",
};

/**
 * Asks before one Record file or folder moves to the trash in the record root.
 * A folder goes with everything in it. The files can be moved back, so the
 * checkbox accepts what cannot: everyone's progress on them. What was deleted
 * leaves the global player's queue. Only the path inside the record root is
 * shown.
 */
export function RecordDeleteDialog({
  target,
  demo = false,
  onCancel,
  onDeleted,
}: {
  target: RecordDeleteTarget;
  /** Demo walks through the review and deletes nothing. */
  demo?: boolean;
  onCancel: () => void;
  onDeleted: (target: RecordDeleteTarget) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const player = usePlayer();
  const [deleting, setDeleting] = useState(false);
  const folder = target.kind === "folder";
  const name = folder ? target.folder.name : target.asset.name;
  const path = folder
    ? (target.folder.relativePath ?? target.folder.name)
    : (target.asset.relativePath ?? target.asset.name);

  const confirm = async () => {
    if (demo) {
      toast.warning(t("permissions.demoReadOnly"));
      onCancel();
      return;
    }
    setDeleting(true);
    let removed: ReadonlySet<number>;
    try {
      // The path shown is the path confirmed, so a stale page cannot delete what took the id since.
      if (folder) removed = new Set((await api.deleteRecordFolder(target.folder.id, path)).assetIds);
      else {
        await api.deleteRecordAsset(target.asset.id, path);
        removed = new Set([target.asset.id]);
      }
    } catch (error) {
      setDeleting(false);
      const key = error instanceof ApiError ? refusalKeys[error.code] : undefined;
      const failure = toastFromError(error, t("records.delete.failed", { name }));
      toast.notify(key ? { ...failure, detail: t(key) } : failure);
      return;
    }
    player.removeQueueItems(
      player.queue.flatMap((track) =>
        track.record && removed.has(track.record.assetId) && track.queueItemId ? [track.queueItemId] : [],
      ),
    );
    toast.success(t("records.delete.done", { name }));
    onDeleted(target);
  };

  return (
    <DeleteReviewDialog
      title={t("records.delete.reviewTitle")}
      description={t(folder ? "records.delete.folderReviewDescription" : "records.delete.reviewDescription")}
      items={[{ path, folder }]}
      acknowledgement={t("records.delete.acknowledge")}
      confirmLabel={t("records.delete.confirm")}
      deleting={deleting}
      onCancel={onCancel}
      onConfirm={() => void confirm()}
    />
  );
}
