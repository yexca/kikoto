import type { MediaItem, MediaProgress, WorkDetail } from "@/lib/api";
import { naturalNameCompare } from "@/lib/naturalNameOrder";
import {
  offlineCoverURL,
  offlineFileURL,
  offlineLyricsURL,
  type OfflineFile,
  type OfflineWork,
} from "@/lib/offlineStore";
import type { LyricsChoice } from "@/player/lyricsMatching";
import { playbackKeyForLocation } from "@/player/playbackIdentity";
import { restoredCursorStartPosition } from "@/player/playbackStart";
import type { PlayerTrack } from "@/player/playerTypes";

import { baseName, parentFolder } from "../folder-edit/folderEditLayout";

/**
 * A stable negative id for a downloaded file the current server has no
 * mapping for, so it can sit in the queue without naming any server item.
 */
export function unmappedOfflineId(primaryCode: string, treePath: string) {
  let hash = 0;
  for (const char of `${primaryCode}/${treePath}`) hash = (Math.imul(hash, 31) + char.codePointAt(0)!) | 0;
  return -((hash >>> 1) + 1);
}

/** The work detail the device saved when it last opened the work online, when it kept one. */
export function offlineDetailSnapshot(work: OfflineWork): WorkDetail | null {
  const detail = work.detail as Partial<WorkDetail> | null;
  return detail && typeof detail === "object" && typeof detail.primaryCode === "string" ? (detail as WorkDetail) : null;
}

/** The complete audio files of a download in the order the media tree lists them. */
export function offlineAudioFiles(work: OfflineWork) {
  return work.files
    .filter((file) => file.kind === "audio" && file.state === "complete")
    .sort((left, right) => naturalNameCompare(left.treePath, right.treePath));
}

/**
 * Player tracks for a download. With a mapping on the current server a track
 * carries that server's work, item, and location, so its progress is
 * recorded; without one it still plays, but records nothing.
 */
export function offlineWorkTracks(work: OfflineWork, serverUrl: string): PlayerTrack[] {
  const mapping = serverUrl ? work.servers?.[serverUrl] : undefined;
  const snapshot = offlineDetailSnapshot(work);
  const items = new Map<number, MediaItem>((snapshot?.mediaItems ?? []).map((item) => [item.id, item]));
  const files = new Map<string, OfflineFile>(work.files.map((file) => [file.treePath, file]));
  const coverUrl = work.hasCover ? offlineCoverURL(work.primaryCode) : "";
  return offlineAudioFiles(work).map((file) => {
    const ids = mapping?.files?.[file.treePath];
    const recordable = Boolean(ids && mapping && mapping.workId > 0);
    const fallbackId = unmappedOfflineId(work.primaryCode, file.treePath);
    const mediaItemId = ids?.mediaItemId ?? fallbackId;
    const locationId = ids?.locationId ?? fallbackId;
    const lyricsChoices: LyricsChoice[] = (file.lyrics ?? []).flatMap((path) => {
      const lyrics = files.get(path);
      if (!lyrics || lyrics.state !== "complete" || !lyrics.hasParsedLyrics) return [];
      const lyricsIds = mapping?.files?.[path];
      const lyricsFallback = unmappedOfflineId(work.primaryCode, path);
      return [
        {
          mediaItemId: lyricsIds?.mediaItemId ?? lyricsFallback,
          locationId: lyricsIds?.locationId ?? lyricsFallback,
          title: baseName(path),
          path,
          displayPath: path,
          reason: "exact_sidecar",
          url: offlineLyricsURL(work.primaryCode, path),
        },
      ];
    });
    const lyrics = lyricsChoices[0] ?? null;
    const progress: MediaProgress | null = recordable ? (items.get(mediaItemId)?.progress ?? null) : null;
    return {
      mediaItemId,
      locationId,
      title: baseName(file.treePath),
      kind: "audio",
      folderPath: parentFolder(file.treePath),
      locationType: "offline",
      streamUrl: offlineFileURL(work.primaryCode, file.treePath),
      sizeBytes: file.size,
      durationSeconds: items.get(mediaItemId)?.durationSeconds ?? null,
      availability: "available",
      workId: recordable ? mapping!.workId : 0,
      workCode: work.primaryCode,
      workTitle: work.work?.title || work.title,
      coverUrl,
      circle: work.work?.circle || work.circle,
      voiceActors: work.work?.voiceActors ?? [],
      progress,
      progressRecordable: recordable,
      lyricsLocationId: lyrics?.locationId ?? null,
      lyricsTitle: lyrics?.title ?? "",
      lyricsChoices,
      autoLyricsLocationId: lyrics?.locationId ?? null,
      preferredLyricsMediaItemId: null,
      lyricsPreferencePersistable: false,
      lyricsOffsetMs: items.get(mediaItemId)?.lyricsOffsetMs ?? 0,
      playbackKey: ids ? playbackKeyForLocation(ids.locationId) : `offline:${work.primaryCode}:${file.treePath}`,
      locations: [],
    };
  });
}

export type OfflineResumePoint = {
  mediaItemId: number;
  locationId: number | null;
  positionSeconds: number;
  completed: boolean;
};

/**
 * Where Resume starts offline: the newest unsent cursor this device holds for
 * the work, otherwise the progress the detail snapshot recorded. A finished
 * track starts again from its beginning, as a restored queue does.
 */
export function offlineResumePoint(
  tracks: PlayerTrack[],
  pendingCursor: OfflineResumePoint | null,
  snapshot: WorkDetail | null,
): { track: PlayerTrack; positionSeconds: number } | null {
  const find = (point: { mediaItemId: number; locationId: number | null }) =>
    tracks.find((track) => track.mediaItemId === point.mediaItemId) ??
    (point.locationId === null ? undefined : tracks.find((track) => track.locationId === point.locationId));
  if (pendingCursor) {
    const track = find(pendingCursor);
    if (track) return { track, positionSeconds: restoredCursorStartPosition(pendingCursor) };
  }
  let latest: { track: PlayerTrack; positionSeconds: number; at: number } | null = null;
  for (const item of snapshot?.mediaItems ?? []) {
    const progress = item.progress;
    if (!progress || progress.completed) continue;
    const track = tracks.find((candidate) => candidate.mediaItemId === item.id);
    if (!track) continue;
    const at = progress.lastPlayedAt ? Date.parse(progress.lastPlayedAt) : 0;
    if (!latest || at > latest.at) latest = { track, positionSeconds: restoredCursorStartPosition(progress), at };
  }
  return latest ? { track: latest.track, positionSeconds: latest.positionSeconds } : null;
}
