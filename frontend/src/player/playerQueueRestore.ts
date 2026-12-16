import type {
  PlaybackQueueResolution,
  PlaybackQueueResolveItem,
  PlaybackQueueResolvedItem,
  PlaybackQueueWork,
  WorkDetail,
} from "@/lib/api";
import { readOfflineWork } from "@/lib/offlineStore";
import { getStoredServerURL } from "@/lib/serverConfig";
import { resolvedTrackLyrics } from "./playbackQueueTracks";
import { pendingWorkCursor } from "./playbackReportOutbox";
import { restoredCursorStartPosition } from "./playbackStart";
import type { PlayerTrack } from "./playerTypes";
import { applyTrackLocation } from "./trackLocations";

/** The most items, and distinct works, one resolve request names; the server refuses more. */
const PLAYBACK_QUEUE_RESOLVE_LIMIT = 1000;
const PLAYBACK_QUEUE_RESOLVE_WORK_LIMIT = 100;

/** Splits queue positions, in order, into parts within both request limits. */
function resolveParts(tracks: PlayerTrack[], positions: number[]) {
  const parts: number[][] = [];
  let part: number[] = [];
  let works = new Set<number>();
  for (const index of positions) {
    const workId = tracks[index].workId;
    const newWork = !works.has(workId);
    if (part.length === PLAYBACK_QUEUE_RESOLVE_LIMIT || (newWork && works.size === PLAYBACK_QUEUE_RESOLVE_WORK_LIMIT)) {
      parts.push(part);
      part = [];
      works = new Set();
    }
    part.push(index);
    works.add(workId);
  }
  if (part.length > 0) parts.push(part);
  return parts;
}

export type ResolvePlaybackQueue = (
  items: PlaybackQueueResolveItem[],
  options?: { titlesOnly?: boolean },
) => Promise<PlaybackQueueResolution>;

/** Whether a queued track is a library work file the server can resolve. */
export function resolvableQueueTrack(track: PlayerTrack) {
  return track.workId > 0 && track.mediaItemId > 0 && !track.record;
}

/**
 * Resolves queued tracks in as few requests as the server's limit allows and
 * returns each track's resolution, in queue order, keyed by its position.
 */
export async function resolveQueueTracks(
  tracks: PlayerTrack[],
  resolve: ResolvePlaybackQueue,
  options: { titlesOnly?: boolean } = {},
) {
  const positions = tracks.flatMap((track, index) => (resolvableQueueTrack(track) ? [index] : []));
  const resolved = new Map<number, PlaybackQueueResolvedItem>();
  const works = new Map<number, PlaybackQueueWork>();
  for (const part of resolveParts(tracks, positions)) {
    const response = await resolve(
      part.map((index) => {
        const track = tracks[index];
        return {
          mediaItemId: track.mediaItemId,
          workId: track.workId,
          locationId: track.locationId,
          ...(track.locationChosen ? { locationChosen: true } : {}),
        };
      }),
      options,
    );
    part.forEach((index, offset) => {
      const item = response.items[offset];
      if (item) resolved.set(index, item);
    });
    for (const work of response.works) works.set(work.id, work);
  }
  return { resolved, works };
}

/**
 * Keeps the item the listener is already playing on the location it plays
 * from, when that location is still available, so a refreshed queue does not
 * reload it from another location and restart it from the beginning.
 */
export function keepPlayingTrackLocation(tracks: PlayerTrack[], playing: PlayerTrack | undefined): PlayerTrack[] {
  if (!playing?.queueItemId) return tracks;
  return tracks.map((track) => {
    if (track.queueItemId !== playing.queueItemId || track.locationId === playing.locationId) return track;
    const location = track.locations?.find((candidate) => candidate.locationId === playing.locationId);
    if (!location) return track;
    const kept = applyTrackLocation(track, location);
    return track.locationChosen ? { ...kept, locationChosen: true } : kept;
  });
}

/** The availability a restored track carries while offline mode cannot play it. */
export const OFFLINE_UNAVAILABLE = "offline-unavailable";

/**
 * Restores a queue from this device's downloads while the server cannot be
 * reached: a track whose file is downloaded plays it, and every other track
 * stays in the queue marked unavailable, so the queue comes back whole online.
 */
export function restoreQueueFromDownloads(
  tracks: PlayerTrack[],
  downloadedURL: (track: PlayerTrack) => string | null,
  downloadedCover: (track: PlayerTrack) => string | null = () => null,
): PlayerTrack[] {
  return tracks.map((track) => {
    if (track.record || !downloadedURL(track)) return { ...track, availability: OFFLINE_UNAVAILABLE };
    // The saved cover is the server's; a downloaded one still shows, also on the media notification.
    const coverUrl = downloadedCover(track);
    return { ...track, availability: "available", coverUrl: coverUrl ?? track.coverUrl };
  });
}

// Queue storage deliberately omits progress. Only the selected file needs a
// local lookup, and a newer work cursor on a different item supersedes the snapshot.
async function offlineStartPosition(track: PlayerTrack, scope: string) {
  const pending = await pendingWorkCursor(scope, track.workId).catch(() => null);
  if (pending) {
    return pending.mediaItemId === track.mediaItemId ? restoredCursorStartPosition(pending) : 0;
  }
  const work = await readOfflineWork(track.workCode).catch(() => null);
  const detail = work?.detail as Partial<WorkDetail> | null;
  if (work?.servers?.[getStoredServerURL()]?.workId !== track.workId || detail?.id !== track.workId) return 0;
  if (!Array.isArray(detail.mediaItems)) return 0;
  const item = detail.mediaItems.find((candidate) => candidate.id === track.mediaItemId);
  return restoredCursorStartPosition(item?.progress);
}

/** Choose the queue item and its cursor together, including an offline fallback. */
export async function restoredQueueStart(
  tracks: PlayerTrack[],
  queueItemId: string | undefined,
  offlineScope: string | null,
) {
  let track = tracks.find((item) => item.queueItemId === queueItemId);
  if (offlineScope && track?.availability === OFFLINE_UNAVAILABLE) {
    track = tracks.find((item) => item.availability !== OFFLINE_UNAVAILABLE);
  }
  if (!track?.queueItemId) return null;
  const positionSeconds =
    offlineScope && !track.progress
      ? await offlineStartPosition(track, offlineScope)
      : restoredCursorStartPosition(track.progress);
  return { queueItemId: track.queueItemId, positionSeconds };
}

/**
 * Refreshes a restored queue against the library in one request. A playable
 * item takes its current locations, names, lyrics, and work information and
 * moves to the location the server chooses: its best one, unless the listener
 * picked its location in the player or it already plays from one as good. An
 * item that is missing or cannot play now leaves the queue. When the library
 * cannot be reached, the queue stays as it was saved.
 */
export async function revalidatePersistedQueue(
  tracks: PlayerTrack[],
  resolve: ResolvePlaybackQueue,
): Promise<PlayerTrack[]> {
  let resolution: Awaited<ReturnType<typeof resolveQueueTracks>>;
  try {
    resolution = await resolveQueueTracks(tracks, resolve);
  } catch {
    return tracks;
  }
  const { resolved, works } = resolution;
  return tracks.flatMap((track, index) => {
    const item = resolved.get(index);
    if (!item) return [track];
    if (item.status !== "playable" || !item.track) return [];
    const server = item.track;
    const location = server.locations.find((candidate) => candidate.locationId === server.locationId);
    if (!location) return [];
    const work = works.get(track.workId);
    const updated: PlayerTrack = {
      ...track,
      kind: server.kind === "video" ? "video" : "audio",
      durationSeconds: server.durationSeconds ?? track.durationSeconds,
      sizeBytes: server.sizeBytes ?? track.sizeBytes,
      progress: server.progress,
      locations: server.locations,
      workCode: work?.primaryCode || track.workCode,
      workTitle: work?.title || track.workTitle,
      coverUrl: work?.coverUrl || track.coverUrl,
      circle: work?.circle || track.circle,
      voiceActors: work?.voiceActors ?? track.voiceActors,
      displayTitle: server.displayTitle,
      ...resolvedTrackLyrics(server, track.lyricsLocationId),
      lyricsPreferencePersistable: server.lyricsPreferencePersistable,
    };
    const moved = applyTrackLocation(updated, location);
    return [
      track.locationChosen && location.locationId === track.locationId ? { ...moved, locationChosen: true } : moved,
    ];
  });
}
