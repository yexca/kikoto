import { FolderOpen, HardDrive } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { useToast } from "@/components/ui/toast";
import { startLoad } from "@/lib/effectScope";
import {
  offlineErrorCode,
  offlineLocations,
  pickOfflineTree,
  setOfflineLocation,
  type OfflineLocation,
  type OfflineLocations,
} from "@/lib/offlineStore";
import { isIOSApp } from "@/lib/serverConfig";

/** Identifies a download location in a list or a select. */
export function offlineLocationKey(location: OfflineLocation) {
  return location.kind === "tree" ? `tree:${location.uri}` : location.kind;
}

/** The locations downloads can go to now: app storage, the SD card when there is one, and folders in use. */
export function offlineLocationChoices(locations: OfflineLocations): OfflineLocation[] {
  return [{ kind: "private" }, ...(locations.sdcardAvailable ? [{ kind: "sdcard" } as const] : []), ...locations.trees];
}

/** Names a download location as the listener sees it. */
export function useOfflineLocationLabel() {
  const { t } = useTranslation();
  return (location: OfflineLocation) =>
    location.kind === "tree" ? location.label || t("offline.location.tree") : t(`offline.location.${location.kind}`);
}

/** Shows a failed location change: a picked folder another provider holds, or the contract's code. */
export function useOfflineLocationFailure() {
  const { t } = useTranslation();
  const toast = useToast();
  return (error: unknown, picking = false) => {
    const code = offlineErrorCode(error);
    // The picker refuses a folder that a cloud or other provider holds.
    if (picking && code === "invalid-request") toast.error(t("offline.folderNotLocal"));
    else toast.error(code ? t(`offline.errors.${code}`) : t("offline.saveFailed"));
  };
}

/**
 * Before a chosen folder is picked: its files are visible to other apps and
 * outlive the app, and the picker should get a subfolder on this device.
 */
export function FolderNoticeDialog({
  onCancel,
  onPick,
  nested = false,
}: {
  onCancel: () => void;
  onPick: () => void;
  nested?: boolean;
}) {
  const { t } = useTranslation();
  const ios = isIOSApp();
  return (
    <Dialog onClose={onCancel} size="sm" role="alertdialog" layer={nested ? "overlay-top" : "overlay"}>
      <DialogHeader title={t("offline.location.pick")} />
      <DialogBody className="space-y-2 text-sm">
        <p>{t(ios ? "offline.iosFolderVisible" : "offline.folderVisible")}</p>
        <p className="text-muted-foreground">{t(ios ? "offline.iosFolderPickHint" : "offline.folderPickHint")}</p>
      </DialogBody>
      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          {t("common.cancel")}
        </Button>
        <Button onClick={onPick}>
          <FolderOpen className="h-4 w-4" />
          {t("offline.chooseFolder")}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/**
 * The setup step a download meets when no usable location is chosen: app
 * storage, the SD card when one is detected, a folder already in use, or a
 * new folder. The choice is saved before `onChosen` runs, so the caller can
 * continue with what it was doing.
 */
export function DownloadLocationDialog({
  onChosen,
  onClose,
}: {
  onChosen: (location: OfflineLocation) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const label = useOfflineLocationLabel();
  const fail = useOfflineLocationFailure();
  const [locations, setLocations] = useState<OfflineLocations | null>(null);
  const [noticeOpen, setNoticeOpen] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => startLoad(() => offlineLocations(), { onSuccess: setLocations }), []);

  const choose = async (location: OfflineLocation, picking = false) => {
    setSaving(true);
    try {
      await setOfflineLocation(location);
      onChosen(location);
    } catch (error) {
      fail(error, picking);
    } finally {
      setSaving(false);
    }
  };

  const pickFolder = async () => {
    setNoticeOpen(false);
    try {
      const tree = await pickOfflineTree();
      if (tree) await choose(tree, true);
    } catch (error) {
      fail(error, true);
    }
  };

  return (
    <>
      <Dialog onClose={onClose} size="sm" layer="overlay-nested" dismissible={!saving}>
        <DialogHeader title={t("offline.chooseLocationTitle")} onClose={onClose} closeLabel={t("common.close")} />
        <DialogBody>
          {!locations ? (
            <p className="text-sm text-muted-foreground">{t("common.loading")}</p>
          ) : (
            <ul className="space-y-1">
              {offlineLocationChoices(locations).map((location) => (
                <li key={offlineLocationKey(location)}>
                  <Button
                    variant="outline"
                    className="min-h-11 w-full justify-start"
                    disabled={saving}
                    onClick={() => void choose(location)}
                  >
                    <HardDrive className="h-4 w-4" />
                    <span className="min-w-0 truncate">{label(location)}</span>
                  </Button>
                </li>
              ))}
              <li>
                <Button
                  variant="outline"
                  className="min-h-11 w-full justify-start"
                  disabled={saving}
                  onClick={() => setNoticeOpen(true)}
                >
                  <FolderOpen className="h-4 w-4" />
                  {t("offline.location.pick")}
                </Button>
              </li>
            </ul>
          )}
        </DialogBody>
      </Dialog>
      {noticeOpen && (
        <FolderNoticeDialog nested onCancel={() => setNoticeOpen(false)} onPick={() => void pickFolder()} />
      )}
    </>
  );
}
