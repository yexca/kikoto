import { FolderInput, X } from "lucide-react";
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";

import {
  offlineLocationChoices,
  offlineLocationKey,
  useOfflineLocationLabel,
} from "@/components/offline-downloads/DownloadLocationDialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { NativeSelect } from "@/components/ui/input";
import { useToast } from "@/components/ui/toast";
import {
  cancelOfflineMove,
  moveOfflineWork,
  offlineErrorCode,
  type OfflineLocation,
  type OfflineLocations,
  type OfflineWorkSummary,
} from "@/lib/offlineStore";

import { offlineMoveBlock, sameOfflineLocation } from "./offlineLibraryModel";

/** Shows a refused move or cancel with the contract's code. */
function useMoveFailure() {
  const { t } = useTranslation();
  const toast = useToast();
  return (error: unknown) => {
    const code = offlineErrorCode(error);
    toast.error(code ? t(`offline.errors.${code}`) : t("offline.saveFailed"));
  };
}

/** A downloaded work's move as its row shows it: waiting, copying with progress, or failed, with its cancel. */
export function OfflineMoveStatus({ work, onChanged }: { work: OfflineWorkSummary; onChanged: () => void }) {
  const { t } = useTranslation();
  const label = useOfflineLocationLabel();
  const fail = useMoveFailure();
  const move = work.move;
  if (!move) return null;
  const percent =
    move.totalBytes > 0 ? Math.max(0, Math.min(100, Math.floor((move.copiedBytes / move.totalBytes) * 100))) : null;
  const cancel = async () => {
    try {
      await cancelOfflineMove(work.primaryCode);
      onChanged();
    } catch (error) {
      fail(error);
    }
  };
  const failed = move.state === "failed";
  return (
    <div className="mt-1 flex items-center gap-2">
      <div className="min-w-0 flex-1">
        <p className="truncate text-xs text-muted-foreground">
          {t(`offline.moveStates.${move.state}`, { location: label(move.location) })}
          {!failed && percent !== null && ` · ${percent}%`}
          {failed && move.error && ` · ${t(`offline.errors.${move.error}`)}`}
        </p>
        {!failed && percent !== null && (
          <div className="mt-1 h-1 overflow-hidden rounded-full bg-muted" aria-hidden="true">
            <div className="h-full bg-primary" style={{ width: `${percent}%` }} />
          </div>
        )}
      </div>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={failed ? t("offline.dismissMove") : t("offline.cancelMove")}
        title={failed ? t("offline.dismissMove") : t("offline.cancelMove")}
        onClick={() => void cancel()}
      >
        <X className="h-4 w-4" />
      </Button>
    </div>
  );
}

/** The Move button of a downloaded work; it names why a work cannot move instead of hiding. */
export function OfflineMoveButton({ work, onMove }: { work: OfflineWorkSummary; onMove: () => void }) {
  const { t } = useTranslation();
  const title = work.title || work.primaryCode;
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={t("offline.moveWork", { title })}
      title={t("offline.move")}
      disabled={offlineMoveBlock(work) === "moving"}
      onClick={onMove}
    >
      <FolderInput className="h-4 w-4" />
    </Button>
  );
}

/** Moves one downloaded work to any configured location other than its own. */
export function OfflineMoveDialog({
  work,
  locations,
  onClose,
  onMoved,
}: {
  work: OfflineWorkSummary;
  locations: OfflineLocations | null;
  onClose: () => void;
  onMoved: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const label = useOfflineLocationLabel();
  const fail = useMoveFailure();
  const selectId = useId();
  const targets = locations
    ? offlineLocationChoices(locations).filter((location) => !sameOfflineLocation(location, work.location))
    : [];
  const [target, setTarget] = useState<string>("");
  const chosen: OfflineLocation | undefined =
    targets.find((location) => offlineLocationKey(location) === target) ?? targets[0];
  const block = offlineMoveBlock(work);
  const [moving, setMoving] = useState(false);
  const reason =
    block === "downloading"
      ? t("offline.moveBlockedDownloading")
      : block === "unavailable"
        ? t("offline.moveBlockedUnavailable")
        : block === "moving"
          ? t("offline.moveBlockedMoving")
          : locations && targets.length === 0
            ? t("offline.moveNoOtherLocation")
            : "";

  const submit = async () => {
    if (!chosen) return;
    setMoving(true);
    try {
      await moveOfflineWork(work.primaryCode, chosen);
      toast.success(t("offline.moveQueued", { code: work.primaryCode }));
      onMoved();
      onClose();
    } catch (error) {
      fail(error);
    } finally {
      setMoving(false);
    }
  };

  return (
    <Dialog onClose={onClose} size="sm" dismissible={!moving}>
      <DialogHeader title={t("offline.moveTitle")} onClose={onClose} closeLabel={t("common.close")} />
      <DialogBody className="space-y-3 text-sm">
        <p className="truncate">
          {work.title || work.primaryCode} · {label(work.location)}
        </p>
        {reason ? (
          <p className="text-muted-foreground">{reason}</p>
        ) : (
          <label className="block space-y-1" htmlFor={selectId}>
            <span className="font-medium">{t("offline.moveTo")}</span>
            <NativeSelect
              id={selectId}
              className="w-full"
              disabled={!locations || moving}
              value={chosen ? offlineLocationKey(chosen) : ""}
              onChange={(event) => setTarget(event.target.value)}
            >
              {!locations && <option value="">{t("common.loading")}</option>}
              {targets.map((location) => (
                <option key={offlineLocationKey(location)} value={offlineLocationKey(location)}>
                  {label(location)}
                </option>
              ))}
            </NativeSelect>
          </label>
        )}
      </DialogBody>
      <DialogFooter>
        <Button variant="outline" onClick={onClose} disabled={moving}>
          {t("common.cancel")}
        </Button>
        <Button onClick={() => void submit()} disabled={Boolean(reason) || !chosen || moving}>
          <FolderInput className="h-4 w-4" />
          {t("offline.move")}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/**
 * After the download location changed while downloads are kept elsewhere: asks
 * whether to move them all. Works that cannot move now are left and counted.
 */
export function OfflineMoveAllDialog({
  target,
  movable,
  blocked,
  onClose,
  onMoved,
}: {
  target: OfflineLocation;
  movable: OfflineWorkSummary[];
  blocked: number;
  onClose: () => void;
  onMoved: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const label = useOfflineLocationLabel();
  const [moving, setMoving] = useState(false);

  const moveAll = async () => {
    setMoving(true);
    let started = 0;
    let refused = blocked;
    for (const work of movable) {
      try {
        await moveOfflineWork(work.primaryCode, target);
        started += 1;
      } catch {
        refused += 1;
      }
    }
    setMoving(false);
    if (started > 0) toast.success(t("offline.moveAllStarted", { count: started }));
    if (refused > 0) toast.error(t("offline.moveAllSkipped", { count: refused }));
    onMoved();
    onClose();
  };

  return (
    <Dialog onClose={onClose} size="sm" role="alertdialog" dismissible={!moving}>
      <DialogHeader title={t("offline.moveAllTitle")} />
      <DialogBody className="space-y-2 text-sm">
        <p>{t("offline.moveAllMessage", { count: movable.length, location: label(target) })}</p>
        {blocked > 0 && <p className="text-muted-foreground">{t("offline.moveAllBlocked", { count: blocked })}</p>}
      </DialogBody>
      <DialogFooter>
        <Button variant="outline" onClick={onClose} disabled={moving}>
          {t("offline.keepWhereTheyAre")}
        </Button>
        <Button onClick={() => void moveAll()} disabled={moving}>
          <FolderInput className="h-4 w-4" />
          {t("offline.moveAll")}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
