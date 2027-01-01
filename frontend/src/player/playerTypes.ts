import type { MediaProgress } from "@/lib/api";
import type { LyricsChoice } from "./lyricsMatching";

export type PlayMode = "order" | "loop" | "single";

export type DockMode = "full" | "compact" | "mini";

export type PlayerTrack = {
  queueItemId?: string;
  mediaItemId: number;
  locationId: number;
  /** The file's real name, which also decides lyrics matching. */
  title: string;
  /** The name the directory showed for the file when it was queued, when that differs from the real one. */
  displayTitle?: string;
  kind: "audio" | "video";
  /** The file's path in its source, which finds the subtitle files beside a video. */
  sourcePath?: string;
  folderPath: string;
  locationType: string;
  streamUrl: string;
  sizeBytes: number | null;
  durationSeconds?: number | null;
  availability: string;
  workId: number;
  workCode: string;
  workTitle: string;
  coverUrl: string;
  circle: string;
  /** The work's credited voice actors, which the player shows as the artist. */
  voiceActors?: string[];
  progress: MediaProgress | null;
  progressRecordable: boolean;
  lyricsLocationId: number | null;
  lyricsTitle: string;
  lyricsChoices?: LyricsChoice[];
  autoLyricsLocationId?: number | null;
  preferredLyricsMediaItemId?: number | null;
  /** Whether a lyrics choice is saved for the listener; only a library audio file keeps one. */
  lyricsPreferencePersistable?: boolean;
  /** The listener's lyrics timing offset in milliseconds; positive shows each line later. */
  lyricsOffsetMs?: number;
  remoteSourceId?: number;
  remoteWorkCode?: string;
  remotePath?: string;
  playbackKey?: string;
  locations?: PlayerTrackLocation[];
  /** The listener picked the current location in the player, so a restored queue keeps it over a local copy. */
  locationChosen?: boolean;
  /** The app page the track was queued from; the player leads back to it. */
  originPage?: string;
  /** The work detail location the track was queued from, when it was queued from one. */
  originWorkLocation?: string;
  /** A Record file rather than a work file; its progress is saved to the Record library. */
  record?: PlayerTrackRecord;
};

/** The Record file a track plays and the folder that holds it. */
export type PlayerTrackRecord = {
  assetId: number;
  folderId: number;
};

/** Where a queue starts, for a caller with more to say than a position. */
export type QueueStart = {
  positionSeconds: number;
  /** False leaves the queue paused at the position. */
  playing?: boolean;
  /** A video player is already playing this sound, so the speaker needs no confirmation. */
  sounding?: boolean;
  /** A video player shrank into the Compact bar, which opens the video again. */
  collapsedVideo?: boolean;
};

/** A queue, its current item, and where playback stood in it, for restoreQueue. */
export type QueueSnapshot = {
  queue: PlayerTrack[];
  currentIndex: number;
  positionSeconds: number;
  collapsedVideo: CollapsedVideo | null;
};

/** A queue a video player shrank into, with the queue it replaced. */
export type CollapsedVideo = { before: QueueSnapshot | null };

export type LyricsPreferenceTarget = {
  mediaItemId: number;
  /** The media kind of the track the lyrics accompany. */
  kind?: string;
  playbackKey?: string;
  lyricsChoices?: LyricsChoice[];
  autoLyricsLocationId?: number | null;
  preferredLyricsMediaItemId?: number | null;
  lyricsPreferencePersistable?: boolean;
  progressRecordable?: boolean;
};

export type PlayerTrackLocation = {
  locationId: number;
  locationType: string;
  streamUrl: string;
  sourceId: number;
  sourceName: string;
  availability: string;
};

/**
 * How the audio player plays a file the server reads: as the server decides
 * from the file and the browser, always converted, or always the file itself.
 */
export type PlaybackMode = "auto" | "compatible" | "direct";

/** What a playback mode other than "auto" applies to; only "always" is kept across sessions. */
export type PlaybackModeScope = "track" | "queue" | "always";

export type SleepTimerState = {
  mode: "deadline";
  deadline: number;
  finishCurrentTrack: boolean;
  waitingForTrackEnd: boolean;
} | null;
