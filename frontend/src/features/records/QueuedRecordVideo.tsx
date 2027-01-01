import { useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import type { RecordAsset, RecordFavorites, RecordProgress } from "@/lib/api";
import { usePlayer } from "@/player/PlayerProvider";
import type { PlayerTrack, PlayerTrackRecord } from "@/player/playerTypes";
import { RECORD_PROGRESS_SAVED_EVENT, type RecordProgressSavedDetail } from "@/player/recordTrackProgress";
import type { ReturnedVideo } from "@/player/video/useVideoSound";
import type { VideoStageStart } from "@/player/video/VideoStage";

import { RecordDeleteDialog } from "./RecordDeleteDialog";
import { RecordSectionMore } from "./RecordGrid";
import { RecordInfoDialog } from "./RecordInfoDialog";
import { RecordMediaPlayer } from "./RecordMediaPlayer";
import { recordPlayerTrack, recordTrackLocationId } from "./recordPlayerTrack";
import { recordPlaylistItem } from "./recordPlaylist";
import { useRecordFavorites } from "./useRecordFavorites";
import { useRecordSiblings, useRecordTree } from "./useRecordLibrary";
import { useRecordProgress } from "./useRecordProgress";

/** Dispatched on `window` after a video opened from the global player changed a file of its folder. */
export const RECORD_FOLDER_CHANGED_EVENT = "kikoto:record-folder-changed";

const noVideos: readonly RecordAsset[] = [];

/** What the queue knows of a video, shown until the server describes it. */
function assetFromTrack(track: PlayerTrack, { assetId, folderId }: PlayerTrackRecord): RecordAsset {
  return {
    id: assetId,
    folderId,
    name: track.title,
    kind: "video",
    mimeType: "",
    sizeBytes: track.sizeBytes ?? undefined,
    durationSeconds: track.durationSeconds ?? undefined,
    availability: "available",
    streamUrl: track.streamUrl,
    thumbnailUrl: track.coverUrl || undefined,
  };
}

/**
 * The Record video of a queued track, opened from the global player over
 * whichever page shows. It goes on from where the sound stands, and has its
 * folder's videos, favorites, details, and deletion as on the Record page.
 */
export function QueuedRecordVideo({
  track,
  start,
  onClose,
}: {
  track: PlayerTrack;
  start: VideoStageStart;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const auth = useAuth();
  const player = usePlayer();
  const [opened] = useState<RecordAsset | null>(() => (track.record ? assetFromTrack(track, track.record) : null));
  const [asset, setAsset] = useState(opened);
  const [returned, setReturned] = useState<ReturnedVideo>({ start });
  const folderId = opened?.folderId ?? 0;
  const { tree, version, loadMore, showFavorites, reload } = useRecordTree(folderId, null, opened !== null);
  const placement = useRecordSiblings(asset?.id ?? null, version);
  const listing = tree.status === "ready" ? tree : null;
  const section = listing?.sections.videos ?? null;
  const videos = section?.items ?? noVideos;
  const { progress, remember } = useRecordProgress(folderId, videos);
  const favorites = listing?.favorites ?? null;
  const { ids: favoriteIds, toggle: toggleFavorite } = useRecordFavorites({
    folderId,
    listedFolderId: folderId,
    favorites,
    show: (changedFolderId: number, changed: RecordFavorites) => {
      showFavorites(changedFolderId, changed);
      window.dispatchEvent(new Event(RECORD_FOLDER_CHANGED_EVENT));
    },
  });
  const [inspecting, setInspecting] = useState(false);
  const [deleting, setDeleting] = useState(false);

  if (!asset) return null;
  const placed = placement?.siblings?.asset.id === asset.id ? placement.siblings : null;
  const shown = placed?.asset ?? asset;
  const demo = auth.demoMode;
  const canFavorite = !demo && favorites !== null && auth.hasPermission("favorites:write");
  const canDelete = demo || auth.hasPermission("downloads:manage");

  const step = (id: number) => {
    const target = [placed?.previous, placed?.next, ...videos].find((video) => video?.id === id);
    if (!target) return;
    setReturned({ start: null });
    setAsset(target);
  };
  const queuedTrack = player.queue.find((item) => item.record?.assetId === asset.id);

  return (
    <>
      <RecordMediaPlayer
        asset={shown}
        subtitle={shown.subtitle}
        index={placed?.index ?? null}
        total={placed?.total ?? section?.total ?? 1}
        previousId={placed?.previous?.id ?? null}
        nextId={placed?.next?.id ?? null}
        playlist={
          section && videos.length > 1
            ? {
                items: videos.map((video) => recordPlaylistItem(video, progress.get(video.id) ?? video.progress, t)),
                current: String(asset.id),
                onSelect: (key) => step(Number(key)),
                more: section.next ? (
                  <RecordSectionMore
                    loading={section.loading}
                    error={section.error}
                    onMore={() => loadMore("videos")}
                  />
                ) : null,
              }
            : undefined
        }
        knownProgress={progress.get(asset.id) ?? asset.progress}
        canSaveProgress={!demo && auth.hasPermission("playback:use")}
        favorite={favoriteIds.files.has(asset.id)}
        onFavorite={canFavorite ? () => toggleFavorite("file", asset.id) : undefined}
        onStep={step}
        onListen={(from) =>
          player.playQueue(
            // A video the queue does not hold plays alone.
            queuedTrack ? player.queue : [recordPlayerTrack(shown, track.workTitle, shown.progress)],
            recordTrackLocationId(asset.id),
            from,
          )
        }
        returned={returned}
        onInfo={() => setInspecting(true)}
        onDelete={canDelete ? () => setDeleting(true) : undefined}
        onClose={onClose}
        onProgressSaved={(id: number, value: RecordProgress) => {
          remember(id, value);
          window.dispatchEvent(
            new CustomEvent<RecordProgressSavedDetail>(RECORD_PROGRESS_SAVED_EVENT, {
              detail: { assetId: id, progress: value },
            }),
          );
        }}
      />
      {inspecting && <RecordInfoDialog target={{ kind: "file", asset: shown }} onClose={() => setInspecting(false)} />}
      {deleting && (
        <RecordDeleteDialog
          target={{ kind: "file", asset: shown }}
          demo={demo}
          onCancel={() => setDeleting(false)}
          onDeleted={() => {
            setDeleting(false);
            window.dispatchEvent(new Event(RECORD_FOLDER_CHANGED_EVENT));
            const next = placed?.next ?? placed?.previous;
            if (next) {
              step(next.id);
              reload();
            } else {
              onClose();
            }
          }}
        />
      )}
    </>
  );
}
