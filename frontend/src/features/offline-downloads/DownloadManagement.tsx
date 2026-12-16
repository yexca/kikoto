import { Pause, Play, Trash2, X } from "lucide-react";
import { useCallback, useEffect, useId, useState } from "react";
import { useTranslation } from "react-i18next";

import {
  FolderNoticeDialog,
  offlineLocationChoices,
  offlineLocationKey,
  useOfflineLocationFailure,
  useOfflineLocationLabel,
} from "@/components/offline-downloads/DownloadLocationDialog";
import { SettingsRow, SettingsSection } from "@/components/settings/SettingsSection";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { NativeSelect } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useToast } from "@/components/ui/toast";
import { useOfflineDownloads, useOfflineSwitch } from "@/hooks/useOfflineDownloads";
import { createEffectScope } from "@/lib/effectScope";
import { setManualOffline } from "@/lib/offlineEntry";
import {
  offlineLocations,
  offlineOptions,
  offlineUsage,
  pauseOfflineWork,
  pickOfflineTree,
  removeOfflineWork,
  resumeOfflineWork,
  setOfflineLocation,
  setOfflineOptions,
  type OfflineLocation,
  type OfflineLocations,
  type OfflineOptions,
  type OfflineUsage,
  type OfflineWorkSummary,
} from "@/lib/offlineStore";

import { formatOfflineBytes, offlineProgressPercent, offlineWorksElsewhere } from "./offlineLibraryModel";
import { OfflineMoveAllDialog, OfflineMoveButton, OfflineMoveDialog, OfflineMoveStatus } from "./OfflineMoveControls";

const PICK_FOLDER = "pick";
const NOT_SET = "";

/**
 * Settings' Download management: where new downloads go, whether a chosen
 * folder hides them from media apps, Wi-Fi only, offline mode by hand,
 * reading downloads while online, space used, the downloaded works and their
 * moves, and the queue. Changes apply at once and belong to this device.
 */
export function DownloadManagement({ onOpenWork }: { onOpenWork: (primaryCode: string) => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { works } = useOfflineDownloads();
  const offlineSwitch = useOfflineSwitch();
  const locationLabel = useOfflineLocationLabel();
  const fail = useOfflineLocationFailure();
  const [locations, setLocations] = useState<OfflineLocations | null>(null);
  const [options, setOptions] = useState<OfflineOptions | null>(null);
  const [usage, setUsage] = useState<OfflineUsage | null>(null);
  const [folderNoticeOpen, setFolderNoticeOpen] = useState(false);
  const [removing, setRemoving] = useState<OfflineWorkSummary | null>(null);
  const [moving, setMoving] = useState<OfflineWorkSummary | null>(null);
  const [moveAll, setMoveAll] = useState<{
    target: OfflineLocation;
    movable: OfflineWorkSummary[];
    blocked: number;
  } | null>(null);
  const [revision, setRevision] = useState(0);
  const locationId = useId();
  const hideId = useId();
  const wifiId = useId();
  const manualId = useId();
  const readLocalId = useId();
  const reload = useCallback(() => setRevision((value) => value + 1), []);
  const completeCount = works.filter((work) => work.state === "complete").length;
  const moveCount = works.filter((work) => work.move).length;

  useEffect(() => {
    const scope = createEffectScope();
    scope.load(() => offlineLocations(), { onSuccess: setLocations });
    scope.load(() => offlineOptions(), { onSuccess: setOptions });
    scope.load(() => offlineUsage(), { onSuccess: setUsage });
    return scope.cancel;
  }, [revision, completeCount, moveCount, works.length]);

  // A new location with downloads kept elsewhere asks whether to move them there.
  const locationChosen = (target: OfflineLocation) => {
    reload();
    const { movable, blocked } = offlineWorksElsewhere(works, target);
    if (movable.length > 0) setMoveAll({ target, movable, blocked: blocked.length });
  };

  const changeLocation = async (value: string) => {
    if (!locations || value === NOT_SET) return;
    if (value === PICK_FOLDER) {
      setFolderNoticeOpen(true);
      return;
    }
    const next = offlineLocationChoices(locations).find((choice) => offlineLocationKey(choice) === value);
    if (!next) return;
    try {
      await setOfflineLocation(next);
      locationChosen(next);
    } catch (error) {
      fail(error);
    }
  };

  const pickFolder = async () => {
    setFolderNoticeOpen(false);
    try {
      const tree = await pickOfflineTree();
      if (!tree) return;
      await setOfflineLocation(tree);
      locationChosen(tree);
    } catch (error) {
      fail(error, true);
    }
  };

  const updateOptions = async (change: Partial<OfflineOptions>) => {
    if (!options) return;
    setOptions({ ...options, ...change });
    try {
      await setOfflineOptions(change);
    } catch (error) {
      setOptions(options);
      fail(error);
    }
  };

  // Offline mode turns on by hand only where it could open on its own.
  const changeManualOffline = async (on: boolean) => {
    try {
      if (!(await setManualOffline(on))) toast.error(t("offline.manualOfflineUnavailable"));
      reload();
    } catch {
      toast.error(t("offline.manualOfflineFailed"));
    }
  };

  const run = async (action: () => Promise<void>) => {
    try {
      await action();
      reload();
    } catch (error) {
      fail(error);
    }
  };

  const current = locations?.current ?? null;
  const queue = works.filter((work) => work.state !== "complete");
  const byUsage = [...works].sort(
    (left, right) =>
      (usage?.byWork[right.primaryCode] ?? right.downloadedBytes) -
      (usage?.byWork[left.primaryCode] ?? left.downloadedBytes),
  );
  const currentKey = current ? offlineLocationKey(current) : NOT_SET;
  const currentListed = Boolean(
    current &&
    locations &&
    offlineLocationChoices(locations).some((choice) => offlineLocationKey(choice) === currentKey),
  );

  return (
    <SettingsSection id="settings-section-downloads" title={t("offline.management")}>
      <SettingsRow htmlFor={locationId} title={t("offline.storageLocation")}>
        <NativeSelect
          id={locationId}
          className="w-full sm:w-64"
          disabled={!locations}
          value={locations ? currentKey : NOT_SET}
          onChange={(event) => void changeLocation(event.target.value)}
        >
          {!locations && <option value={NOT_SET}>{t("common.loading")}</option>}
          {locations && (
            <>
              {!current && (
                <option value={NOT_SET} disabled>
                  {t("offline.location.notSet")}
                </option>
              )}
              {/* A chosen location that cannot be used now still shows as chosen, and says so. */}
              {current && (!currentListed || !locations.currentAvailable) && (
                <option value={currentKey} disabled>
                  {t("offline.location.unavailable", { location: locationLabel(current) })}
                </option>
              )}
              {offlineLocationChoices(locations)
                .filter((choice) => locations.currentAvailable || offlineLocationKey(choice) !== currentKey)
                .map((choice) => (
                  <option key={offlineLocationKey(choice)} value={offlineLocationKey(choice)}>
                    {locationLabel(choice)}
                  </option>
                ))}
              <option value={PICK_FOLDER}>{t("offline.location.pick")}</option>
            </>
          )}
        </NativeSelect>
      </SettingsRow>
      {current?.kind === "tree" && locations?.hideFromMediaSupported !== false && (
        <SettingsRow htmlFor={hideId} title={t("offline.hideFromMedia")} description={t("offline.folderVisible")}>
          <Switch
            id={hideId}
            aria-label={t("offline.hideFromMedia")}
            checked={options?.hideFromMedia ?? true}
            disabled={!options}
            onCheckedChange={(hideFromMedia) => void updateOptions({ hideFromMedia })}
          />
        </SettingsRow>
      )}
      <SettingsRow htmlFor={wifiId} title={t("offline.wifiOnly")}>
        <Switch
          id={wifiId}
          aria-label={t("offline.wifiOnly")}
          checked={options?.wifiOnly ?? false}
          disabled={!options}
          onCheckedChange={(wifiOnly) => void updateOptions({ wifiOnly })}
        />
      </SettingsRow>
      <SettingsRow
        htmlFor={manualId}
        title={t("offline.manualOffline")}
        description={t("offline.manualOfflineDescription")}
      >
        <Switch
          id={manualId}
          aria-label={t("offline.manualOffline")}
          checked={offlineSwitch.manualOffline}
          disabled={!offlineSwitch.manualOffline && works.length === 0}
          onCheckedChange={(on) => void changeManualOffline(on)}
        />
      </SettingsRow>
      <SettingsRow htmlFor={readLocalId} title={t("offline.readLocal")}>
        <Switch
          id={readLocalId}
          aria-label={t("offline.readLocal")}
          checked={options?.readLocal ?? true}
          disabled={!options}
          onCheckedChange={(readLocal) => void updateOptions({ readLocal })}
        />
      </SettingsRow>
      <SettingsRow title={t("offline.usage")}>
        <span className="text-sm tabular-nums text-muted-foreground">
          {usage
            ? usage.free === null
              ? t("offline.usedOnly", { used: formatOfflineBytes(usage.total) })
              : t("offline.usedAndFree", {
                  used: formatOfflineBytes(usage.total),
                  free: formatOfflineBytes(usage.free),
                })
            : t("common.loading")}
        </span>
      </SettingsRow>

      {queue.length > 0 && (
        <div className="space-y-2 py-2">
          <h3 className="text-sm font-medium">{t("offline.queue")}</h3>
          <ul className="divide-y rounded-md border">
            {queue.map((work) => {
              const percent = offlineProgressPercent(work);
              const paused = work.state === "paused" || work.state === "failed";
              return (
                <li key={work.primaryCode} className="flex items-center gap-2 px-3 py-2">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm">{work.title || work.primaryCode}</p>
                    <p className="text-xs text-muted-foreground">
                      {t(`offline.states.${work.state}`)}
                      {percent !== null && ` · ${percent}%`}
                      {work.error && ` · ${t(`offline.errors.${work.error}`)}`}
                    </p>
                    {percent !== null && (
                      <div className="mt-1 h-1 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                        <div className="h-full bg-primary" style={{ width: `${percent}%` }} />
                      </div>
                    )}
                  </div>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={paused ? t("offline.resume") : t("offline.pause")}
                    title={paused ? t("offline.resume") : t("offline.pause")}
                    onClick={() =>
                      void run(() =>
                        paused ? resumeOfflineWork(work.primaryCode) : pauseOfflineWork(work.primaryCode),
                      )
                    }
                  >
                    {paused ? <Play className="h-4 w-4" /> : <Pause className="h-4 w-4" />}
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("offline.cancel")}
                    title={t("offline.cancel")}
                    onClick={() => setRemoving(work)}
                  >
                    <X className="h-4 w-4" />
                  </Button>
                </li>
              );
            })}
          </ul>
        </div>
      )}

      <div className="space-y-2 py-2">
        <h3 className="text-sm font-medium">{t("offline.downloadedWorks")}</h3>
        {byUsage.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("offline.noDownloads")}</p>
        ) : (
          <ul className="divide-y rounded-md border">
            {byUsage.map((work) => (
              <li key={work.primaryCode} className="px-3 py-2">
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    className="min-w-0 flex-1 text-left"
                    onClick={() => onOpenWork(work.primaryCode)}
                  >
                    <p className="truncate text-sm">{work.title || work.primaryCode}</p>
                    <p className="truncate text-xs text-muted-foreground">
                      {work.primaryCode} · {formatOfflineBytes(usage?.byWork[work.primaryCode] ?? work.downloadedBytes)}{" "}
                      · {locationLabel(work.location)}
                      {work.serverUnavailable && ` · ${t("offline.unavailableOnServer")}`}
                    </p>
                  </button>
                  <OfflineMoveButton work={work} onMove={() => setMoving(work)} />
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("offline.deleteWork", { title: work.title || work.primaryCode })}
                    title={t("offline.delete")}
                    disabled={work.move?.state === "moving"}
                    onClick={() => setRemoving(work)}
                  >
                    <Trash2 className="h-4 w-4" />
                  </Button>
                </div>
                <OfflineMoveStatus work={work} onChanged={reload} />
              </li>
            ))}
          </ul>
        )}
      </div>

      {folderNoticeOpen && (
        <FolderNoticeDialog onCancel={() => setFolderNoticeOpen(false)} onPick={() => void pickFolder()} />
      )}
      {moving && (
        <OfflineMoveDialog work={moving} locations={locations} onClose={() => setMoving(null)} onMoved={reload} />
      )}
      {moveAll && (
        <OfflineMoveAllDialog
          target={moveAll.target}
          movable={moveAll.movable}
          blocked={moveAll.blocked}
          onClose={() => setMoveAll(null)}
          onMoved={reload}
        />
      )}
      {removing && (
        <Dialog onClose={() => setRemoving(null)} size="sm" role="alertdialog">
          <DialogHeader title={t("offline.deleteTitle")} />
          <DialogBody className="text-sm">
            <p>{t("offline.deleteMessage", { title: removing.title || removing.primaryCode })}</p>
          </DialogBody>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRemoving(null)}>
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                const code = removing.primaryCode;
                setRemoving(null);
                void run(() => removeOfflineWork(code));
              }}
            >
              <Trash2 className="h-4 w-4" />
              {t("offline.delete")}
            </Button>
          </DialogFooter>
        </Dialog>
      )}
    </SettingsSection>
  );
}
