import { CloudOff, Play, RotateCcw } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { PageHeaderBackAction } from "@/components/pageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useOfflineWork } from "@/hooks/useOfflineDownloads";
import { currentClientStorageScope } from "@/lib/clientStorageScope";
import { startLoad } from "@/lib/effectScope";
import { naturalNameCompare } from "@/lib/naturalNameOrder";
import { offlineCoverURL, readOfflineWork, type OfflineWork } from "@/lib/offlineStore";
import { getStoredServerURL } from "@/lib/serverConfig";
import { pendingWorkCursor } from "@/player/playbackReportOutbox";
import { useLibraryPlayer } from "@/player/PlayerProvider";
import type { PlayerTrack } from "@/player/playerTypes";

import { formatTrackDuration } from "../media/mediaTreeModel";
import { offlineDetailSnapshot, offlineResumePoint, offlineWorkTracks } from "./offlineTracks";

/**
 * The detail of a downloaded work read from this device: its saved snapshot
 * and the files it holds, and nothing that writes. It serves offline mode and
 * a work the server no longer offers this account.
 */
export function OfflineWorkDetail({ primaryCode, onBack }: { primaryCode: string; onBack: () => void }) {
  const { t } = useTranslation();
  const auth = useAuth();
  const player = useLibraryPlayer();
  const summary = useOfflineWork(primaryCode);
  const [work, setWork] = useState<OfflineWork | null>(null);
  const [missing, setMissing] = useState(false);
  const revision = summary
    ? `${summary.state}:${summary.completeFileCount}:${summary.serverUnavailable ?? ""}:${summary.downloadedAt}`
    : "";

  useEffect(
    () =>
      startLoad(() => readOfflineWork(primaryCode), {
        onSuccess: (next) => {
          setWork(next);
          setMissing(next === null);
        },
        onError: () => setMissing(true),
      }),
    [primaryCode, revision],
  );

  const serverUrl = getStoredServerURL();
  const tracks = useMemo(() => (work ? offlineWorkTracks(work, serverUrl) : []), [serverUrl, work]);
  const snapshot = work ? offlineDetailSnapshot(work) : null;
  const folders = useMemo(() => {
    const groups = new Map<string, PlayerTrack[]>();
    for (const track of tracks) groups.set(track.folderPath, [...(groups.get(track.folderPath) ?? []), track]);
    return [...groups.entries()].sort(([left], [right]) => naturalNameCompare(left, right));
  }, [tracks]);

  const resume = async () => {
    if (tracks.length === 0) return;
    const workId = work?.servers?.[serverUrl]?.workId ?? 0;
    const pending =
      workId > 0 && auth.user
        ? await pendingWorkCursor(currentClientStorageScope(auth.user.id), workId).catch(() => null)
        : null;
    const point = offlineResumePoint(tracks, pending, snapshot);
    if (point) player.playQueue(tracks, point.track.locationId, point.positionSeconds);
    else player.playQueue(tracks, tracks[0].locationId);
  };

  if (missing) {
    return (
      <>
        <PageHeaderBackAction label={t("common.back")} onBack={onBack} />
        <Card>
          <CardContent className="p-6 text-sm text-muted-foreground">
            {t("offline.workNotDownloaded", { code: primaryCode })}
          </CardContent>
        </Card>
      </>
    );
  }
  if (!work) {
    return (
      <>
        <PageHeaderBackAction label={t("common.back")} onBack={onBack} />
        <p className="text-sm text-muted-foreground" role="status">
          {t("common.loading")}
        </p>
      </>
    );
  }

  const info = work.work;
  const unavailable = work.serverUnavailable !== null && work.serverUnavailable === serverUrl;
  const playingHere = player.currentTrack?.workCode === work.primaryCode;
  const description = info?.description || snapshot?.description || "";
  return (
    <div className="space-y-5">
      <PageHeaderBackAction label={t("common.back")} onBack={onBack} title={info?.title || work.title} />
      <section className="flex flex-col gap-5 sm:flex-row">
        <div className="aspect-[4/3] w-full shrink-0 overflow-hidden rounded-lg bg-muted sm:w-72">
          {work.hasCover && (
            <img src={offlineCoverURL(work.primaryCode)} alt="" className="h-full w-full object-cover" />
          )}
        </div>
        <div className="min-w-0 flex-1 space-y-3">
          <p className="text-sm text-muted-foreground">{work.primaryCode}</p>
          <h2 className="text-xl font-semibold leading-snug">{info?.title || work.title}</h2>
          {(info?.circle || work.circle) && <p className="text-sm">{info?.circle || work.circle}</p>}
          {info?.voiceActors?.length ? (
            <p className="text-sm text-muted-foreground">{info.voiceActors.join(" / ")}</p>
          ) : null}
          <div className="flex flex-wrap gap-1.5">
            <Badge variant="success">{t("offline.downloaded")}</Badge>
            {unavailable && (
              <Badge variant="warning" className="gap-1">
                <CloudOff className="h-3 w-3" aria-hidden="true" />
                {t("offline.unavailableOnServer")}
              </Badge>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button className="gap-2" disabled={tracks.length === 0} onClick={() => void resume()}>
              <RotateCcw className="h-4 w-4" />
              {t("detailActions.resume")}
            </Button>
            <Button
              variant="outline"
              className="gap-2"
              disabled={tracks.length === 0}
              onClick={() => player.playQueue(tracks, tracks[0].locationId, 0)}
            >
              <Play className="h-4 w-4" />
              {t("detailActions.play")}
            </Button>
          </div>
          {!tracks.some((track) => track.progressRecordable) && tracks.length > 0 && (
            <p className="text-xs text-muted-foreground">{t("offline.progressNotRecorded")}</p>
          )}
        </div>
      </section>
      <Card>
        <CardContent className="space-y-4 p-4">
          {tracks.length === 0 && <p className="text-sm text-muted-foreground">{t("offline.noCompleteFiles")}</p>}
          {folders.map(([folder, folderTracks]) => (
            <section key={folder} className="space-y-1">
              {folder && <h3 className="truncate text-sm font-medium text-muted-foreground">{folder}</h3>}
              <ul>
                {folderTracks.map((track) => {
                  const current = player.currentPlaybackKey === track.playbackKey && playingHere;
                  return (
                    <li key={track.playbackKey}>
                      <button
                        type="button"
                        className="flex min-h-11 w-full items-center gap-3 rounded-md px-2 text-left text-sm hover:bg-muted"
                        aria-current={current || undefined}
                        onClick={() => player.playQueue(folderTracks, track.locationId)}
                      >
                        <Play className={current ? "h-4 w-4 text-primary" : "h-4 w-4 text-muted-foreground"} />
                        <span className={current ? "min-w-0 flex-1 truncate text-primary" : "min-w-0 flex-1 truncate"}>
                          {track.title}
                        </span>
                        <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
                          {formatTrackDuration(track.durationSeconds ?? null)}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            </section>
          ))}
        </CardContent>
      </Card>
      {description && (
        <Card>
          <CardContent className="whitespace-pre-line p-4 text-sm text-muted-foreground">{description}</CardContent>
        </Card>
      )}
    </div>
  );
}
