import { CheckCircle2, Download, LoaderCircle } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { FailureNotice } from "@/components/failure/FailureNotice";
import { DownloadLocationDialog } from "@/components/offline-downloads/DownloadLocationDialog";
import { WorkCardActionButton } from "@/components/work-card/WorkCardActions";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { useToast, toastFromError } from "@/components/ui/toast";
import { useOfflineWork } from "@/hooks/useOfflineDownloads";
import { api, type WorkDetail } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { naturalNameCompare } from "@/lib/naturalNameOrder";
import {
  enqueueOfflineWork,
  offlineErrorCode,
  readOfflineWork,
  supportsOfflineDownloads,
  type OfflineEnqueueRequest,
  type OfflineFile,
  type OfflineWorkSummary,
} from "@/lib/offlineStore";
import { getStoredServerURL } from "@/lib/serverConfig";
import { audioPlaybackCapabilities } from "@/player/mediaPlayback";
import { useLibraryPlayer } from "@/player/PlayerProvider";

import { defaultDirectoryRoutingRules } from "../directory/directoryModel";
import { formatBytes } from "../media/mediaTreeModel";
import {
  defaultDownloadSelection,
  downloadCandidates,
  downloadRequest,
  preferredDownloadFolder,
  type DownloadCandidate,
} from "./offlineDownloadModel";
import { useOfflineRemap } from "./useOfflineRemap";

const PLAYBACK_CHECKS_AT_ONCE = 4;

/** Whether a work's download is moving now: queued or running, not paused or waiting. */
function offlineDownloadMoving(summary: OfflineWorkSummary | null) {
  return summary?.state === "queued" || summary?.state === "downloading";
}

/**
 * Android downloads on a loaded work: it keeps a downloaded copy's files
 * matched to this server, and offers Download to an account that may play,
 * outside Demo.
 */
export function WorkOfflineAction({ work }: { work: WorkDetail | null }) {
  const auth = useAuth();
  useOfflineRemap(work);
  if (!work || !supportsOfflineDownloads() || auth.demoMode || !auth.hasPermission("playback:use")) return null;
  return <WorkDownloadAction work={work} />;
}

/** The work detail's Download button, quiet like Mark and the rating, and the dialog that picks what to download. */
function WorkDownloadAction({ work }: { work: WorkDetail }) {
  const { t } = useTranslation();
  const player = useLibraryPlayer();
  const playingItem = player.currentTrack?.workId === work.id ? player.currentTrack.mediaItemId : null;
  const summary = useOfflineWork(work.primaryCode);
  const [open, setOpen] = useState(false);
  const active = offlineDownloadMoving(summary);
  const complete = summary?.state === "complete";
  const percent =
    summary && summary.totalBytes
      ? Math.min(100, Math.floor((summary.downloadedBytes / summary.totalBytes) * 100))
      : null;
  // A paused or waiting download names why it is not moving instead of spinning.
  const stateLabel = summary ? t(`offline.states.${summary.state}`) : "";
  const label = !summary
    ? t("offline.download")
    : complete || percent === null
      ? stateLabel
      : t("offline.stateWithPercent", { state: stateLabel, percent });
  const Icon = complete ? CheckCircle2 : active ? LoaderCircle : Download;
  return (
    <>
      <WorkCardActionButton title={label} popup="dialog" expanded={open} onClick={() => setOpen(true)}>
        <Icon
          className={
            complete
              ? "h-4 w-4 text-success"
              : active
                ? "h-4 w-4 text-muted-foreground motion-safe:animate-spin"
                : "h-4 w-4 text-muted-foreground"
          }
        />
      </WorkCardActionButton>
      {open && <DownloadDialog work={work} playingItem={playingItem} onClose={() => setOpen(false)} />}
    </>
  );
}

type DialogData = {
  mediaWorkId: number;
  detail: WorkDetail;
  audio: DownloadCandidate[];
  text: Map<string, DownloadCandidate>;
  /** The audio files this work already has on the device, by tree path, with their download state. */
  downloaded: Map<string, OfflineFile["state"]>;
  /** Every file this work already has on the device. */
  downloadedFiles: OfflineFile[];
  /** The folder the folder rules prefer for playing, as candidates name it. */
  preferredFolder: string | null;
};

function DownloadDialog(props: { work: WorkDetail; playingItem: number | null; onClose: () => void }) {
  const { onClose } = props;
  // The dialog works on the work as it was when it opened.
  const [{ work, playingItem }] = useState(() => ({ work: props.work, playingItem: props.playingItem }));
  const { t } = useTranslation();
  const toast = useToast();
  const [data, setData] = useState<DialogData | null>(null);
  const [loadError, setLoadError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [submitting, setSubmitting] = useState(false);
  // A download with no usable location waits here while the listener chooses one.
  const [needsLocation, setNeedsLocation] = useState<OfflineEnqueueRequest | null>(null);

  useEffect(
    () =>
      startLoad(
        async (signal) => {
          const [media, offline, rules] = await Promise.all([
            api.getWorkMedia(work.id, signal),
            readOfflineWork(work.primaryCode).catch(() => null),
            // The folder rules that pick the folder the work detail opens for playing.
            api
              .getRuntimeSettings(signal)
              .then((settings) => settings.directoryRoutingRules ?? defaultDirectoryRoutingRules)
              .catch(() => defaultDirectoryRoutingRules),
          ]);
          const detail: WorkDetail = { ...work, mediaItems: media.mediaItems };
          const capabilities = audioPlaybackCapabilities();
          const { audio, text } = downloadCandidates(detail, capabilities);
          // The server decides only for a file the name could not settle.
          const unknown = audio.filter((file) => file.playability === "unknown" && file.locationId !== null);
          for (let index = 0; index < unknown.length; index += PLAYBACK_CHECKS_AT_ONCE) {
            await Promise.all(
              unknown.slice(index, index + PLAYBACK_CHECKS_AT_ONCE).map(async (file) => {
                try {
                  const info = await api.getAudioPlaybackInfo(file.locationId!, { capabilities }, signal);
                  file.playability = info.delivery === "direct" ? "direct" : "transcode";
                } catch {
                  // An undecided file stays selectable; the player reports it if it cannot play.
                }
              }),
            );
          }
          const downloaded = new Map(
            (offline?.files ?? [])
              .filter((file) => file.kind === "audio")
              .map((file) => [file.treePath, file.state] as const),
          );
          const preferredFolder = preferredDownloadFolder(detail, rules);
          return {
            mediaWorkId: media.mediaWorkId,
            detail,
            audio,
            text,
            downloaded,
            downloadedFiles: offline?.files ?? [],
            preferredFolder,
          };
        },
        {
          onSuccess: (next) => {
            setData(next);
            const playingFolder = next.audio.find((file) => file.mediaItemId === playingItem)?.folderPath ?? null;
            // A work already on the device starts from its downloaded files and adds nothing by default.
            setSelected(
              next.downloaded.size > 0
                ? new Set()
                : defaultDownloadSelection(next.audio, playingFolder, next.preferredFolder),
            );
          },
          onError: setLoadError,
        },
      ),
    [attempt, playingItem, work],
  );

  const folders = useMemo(() => {
    const groups = new Map<string, DownloadCandidate[]>();
    for (const file of data?.audio ?? []) {
      const group = groups.get(file.folderPath) ?? [];
      group.push(file);
      groups.set(file.folderPath, group);
    }
    return [...groups.entries()]
      .sort(([left], [right]) => naturalNameCompare(left, right))
      .map(([path, files]) => ({ path, files: files.sort((a, b) => naturalNameCompare(a.title, b.title)) }));
  }, [data]);

  const selectable = (file: DownloadCandidate) => file.locationId !== null && !data?.downloaded.has(file.treePath);
  const newFiles = (data?.audio ?? []).filter((file) => selected.has(file.treePath) && selectable(file));
  const sizeKnown = newFiles.every((file) => file.size !== null);
  const totalBytes = newFiles.reduce((sum, file) => sum + (file.size ?? 0), 0);

  const toggle = (paths: string[], checked: boolean) =>
    setSelected((current) => {
      const next = new Set(current);
      for (const path of paths) {
        if (checked) next.add(path);
        else next.delete(path);
      }
      return next;
    });

  const enqueue = async (request: OfflineEnqueueRequest) => {
    setSubmitting(true);
    try {
      await enqueueOfflineWork(request);
      toast.success(t("offline.queued", { code: work.primaryCode }));
      onClose();
    } catch (failure) {
      const code = offlineErrorCode(failure);
      // Nothing was queued: the setup step asks where downloads go, then the same selection continues.
      if (code === "location-required") setNeedsLocation(request);
      else {
        const reported = toastFromError(failure, t("offline.errors.invalid-request"));
        toast.notify(
          code && code !== "invalid-request" ? { ...reported, detail: t(`offline.errors.${code}`) } : reported,
        );
      }
    } finally {
      setSubmitting(false);
    }
  };

  const submit = () => {
    if (!data || newFiles.length === 0) return;
    // Files already on the device stay in the request, so this server's mapping keeps them.
    void enqueue(
      downloadRequest({
        work: data.detail,
        mediaWorkId: data.mediaWorkId,
        serverUrl: getStoredServerURL(),
        audio: data.audio,
        text: data.text,
        selected: new Set([...data.downloaded.keys(), ...newFiles.map((file) => file.treePath)]),
        downloaded: data.downloadedFiles,
      }),
    );
  };

  return (
    <>
      <Dialog
        onClose={onClose}
        size="lg"
        dismissible={!submitting}
        className="max-h-[min(86vh,var(--dialog-max-height))]"
      >
        <DialogHeader title={t("offline.downloadTitle")} onClose={onClose} closeLabel={t("common.close")} />
        <DialogBody className="space-y-4">
          {loadError !== null && (
            <FailureNotice
              title={t("offline.filesUnavailable")}
              error={loadError}
              onRetry={() => {
                setLoadError(null);
                setAttempt((value) => value + 1);
              }}
            />
          )}
          {!data && loadError === null && <p className="text-sm text-muted-foreground">{t("common.loading")}</p>}
          {data && data.audio.length === 0 && (
            <p className="text-sm text-muted-foreground">{t("offline.nothingToDownload")}</p>
          )}
          {folders.map((folder) => {
            const choices = folder.files.filter(selectable);
            const chosen = choices.filter((file) => selected.has(file.treePath)).length;
            return (
              <section key={folder.path} className="space-y-1">
                <label className="flex min-h-10 items-center gap-3 font-medium">
                  <Checkbox
                    checked={choices.length > 0 && chosen === choices.length}
                    indeterminate={chosen > 0 && chosen < choices.length}
                    disabled={choices.length === 0}
                    aria-label={folder.path || t("offline.workFolder")}
                    onCheckedChange={(checked) =>
                      toggle(
                        choices.map((file) => file.treePath),
                        checked,
                      )
                    }
                  />
                  <span className="min-w-0 truncate">{folder.path || t("offline.workFolder")}</span>
                </label>
                <ul className="space-y-0.5 pl-8">
                  {folder.files.map((file) => {
                    const fileState = data?.downloaded.get(file.treePath);
                    const done = fileState !== undefined;
                    // A file already in the download says whether it arrived, waits, or failed.
                    const note =
                      file.locationId === null
                        ? t("offline.notDownloadable")
                        : fileState
                          ? t(`offline.states.${fileState === "pending" ? "queued" : fileState}`)
                          : file.playability === "transcode"
                            ? t("offline.notPlayableOffline")
                            : "";
                    return (
                      <li key={file.treePath}>
                        <label className="flex min-h-10 items-center gap-3 text-sm">
                          <Checkbox
                            checked={done || selected.has(file.treePath)}
                            disabled={!selectable(file)}
                            aria-label={file.title}
                            onCheckedChange={(checked) => toggle([file.treePath], checked)}
                          />
                          <span className="min-w-0 flex-1 truncate">{file.title}</span>
                          {note && <span className="shrink-0 text-xs text-muted-foreground">{note}</span>}
                          {file.size !== null && (
                            <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
                              {formatBytes(file.size)}
                            </span>
                          )}
                        </label>
                      </li>
                    );
                  })}
                </ul>
              </section>
            );
          })}
        </DialogBody>
        <DialogFooter>
          <span className="mr-auto text-sm text-muted-foreground">
            {t("offline.selectedSummary", {
              count: newFiles.length,
              size: sizeKnown ? formatBytes(totalBytes) : t("offline.sizeUnknown"),
            })}
          </span>
          <Button variant="outline" onClick={onClose} disabled={submitting}>
            {t("common.cancel")}
          </Button>
          <Button onClick={submit} disabled={submitting || newFiles.length === 0}>
            <Download className="h-4 w-4" />
            {t("offline.download")}
          </Button>
        </DialogFooter>
      </Dialog>
      {needsLocation && (
        <DownloadLocationDialog
          onClose={() => setNeedsLocation(null)}
          onChosen={() => {
            const request = needsLocation;
            setNeedsLocation(null);
            void enqueue(request);
          }}
        />
      )}
    </>
  );
}
