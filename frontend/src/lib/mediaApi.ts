import type { MediaPlaybackLocation } from "@/lib/playbackQueueApi";
import {
  deleteJSON,
  fetchAPI,
  getJSON,
  getText,
  postJSON,
  postJSONBody,
  putJSONBody,
  sendJSONBody,
} from "@/lib/apiTransport";

export type MediaProgressUpdate = {
  workId: number;
  mediaWorkId: number;
  mediaItemId: number;
  fileSourceId: number | null;
  locationId: number | null;
  locationType: string;
  positionSeconds: number;
  durationSeconds: number | null;
  completed: boolean;
  lastPlayedAt: string | null;
  /** From a progress write: false when a later checkpoint kept the cursor, so the write was not recorded. */
  stored?: boolean;
};

export type MediaItem = {
  id: number;
  parentId: number | null;
  kind: string;
  title: string;
  discNo: number | null;
  trackNo: number | null;
  durationSeconds: number | null;
  hasAudio?: boolean | null;
  sizeBytes: number | null;
  fingerprint: string;
  progress: MediaProgress | null;
  preferredLyricsMediaItemId?: number | null;
  /** This viewer's lyrics timing offset in milliseconds; positive shows each line later. Absent means 0. */
  lyricsOffsetMs?: number;
  /** The first of `lyricsAssignments`: the library lyrics this viewer's playback uses. */
  assignedLyricsMediaItemId?: number | null;
  /**
   * The library-level lyrics files shared by every user unless they choose
   * another, one per language, in the order this viewer's playback tries them.
   */
  lyricsAssignments?: MediaLyricsAssignment[];
  locations: MediaFileLocation[];
  /** The locations the item can play from now, in the server's playback priority. */
  playbackLocations?: MediaPlaybackLocation[];
  /** The models that wrote a lyrics file Kikoto published from speech recognition or translation. */
  aiLyrics?: LyricsAIModels;
};

export type LyricsAIModels = { asrModel?: string; llmModel?: string };

/** A track's library lyrics file in one language; the empty language applies to every language. */
export type MediaLyricsAssignment = {
  language: string;
  lyricsMediaItemId: number;
};

export type LyricsAssignmentChange = {
  audioMediaItemId: number;
  /** The language the lyrics are in; empty applies to every language. */
  language: string;
  /** Null removes this language's lyrics, so playback falls back to another language or name matching. */
  lyricsMediaItemId: number | null;
};

export type MediaProgress = {
  positionSeconds: number;
  durationSeconds: number | null;
  completed: boolean;
  lastPlayedAt: string | null;
};

export type MediaFileLocation = {
  id: number;
  fileSourceId: number;
  fileSourceCode: string;
  fileSourceName: string;
  locationType: string;
  path: string;
  /**
   * The path with the display names the viewer's metadata languages give its
   * file and folders, segment for segment; only on a local location with such a name.
   */
  displayPath?: string;
  /** The work folder that holds a local location, as the server matches it; absent where none does. */
  folderId?: number;
  /** The location's path below its work folder, present with `folderId`. */
  relativePath?: string;
  streamUrl: string;
  downloadUrl: string;
  remoteHash: string;
  sizeBytes: number | null;
  durationSeconds: number | null;
  availability: string;
  lastCheckedAt: string | null;
  /** The measured loudness of the file the location holds, once playback has measured it. */
  loudness?: MediaLoudness;
  /** The lyrics an audio or video location can play, ranked by the server; the first is the automatic choice. */
  lyricsChoices?: MediaLyricsChoice[];
  /** The lyrics file name matching picks for an audio or video location, which applies where no assignment does. */
  lyricsMatchMediaItemId?: number;
};

/** Why a lyrics file is a choice of a track: a library assignment, or the way name matching picked it. */
export type LyricsChoiceReason = "assigned" | "exact_sidecar" | "same_stem" | "normalized_name" | "shared_folder";

/** One lyrics file a track location can play, read from its local location. */
export type MediaLyricsChoice = {
  lyricsMediaItemId: number;
  locationId: number;
  reason: LyricsChoiceReason;
  /** The declared language of an assigned file; absent for a name match or a file assigned to every language. */
  language?: string;
};

/** EBU R 128 integrated loudness and the peak level of one file. */
export type MediaLoudness = {
  integratedLufs: number;
  peakDbfs: number;
  /** "true" for a true peak, "sample" when only the sample peak could be measured. */
  peakKind: "true" | "sample";
};

/** A local file or folder of a work that a display name can name, with its names by metadata language. */
export type FileDisplayNameEntry = {
  /** Present for a file. */
  mediaItemId?: number;
  /** The file or folder below the work folder. */
  path: string;
  names: Record<string, string>;
  /** Languages whose name was accepted from an LLM translation. */
  llmLanguages?: string[];
};

export type FileDisplayNames = {
  workId: number;
  mediaWorkId: number;
  folders: FileDisplayNameEntry[];
  files: FileDisplayNameEntry[];
};

/** Names in one metadata language; an empty name removes that language's name. */
export type FileDisplayNamesChange = {
  language: string;
  files: { mediaItemId: number; name: string }[];
  folders: { path: string; name: string }[];
};

export type MediaTextPreview = {
  path: string;
  content: string;
};

/**
 * A lyrics or subtitle file as the server reads it: LRC, WebVTT, SRT, and ASS
 * become timed lines, in start order. `text` is the file's own text and is
 * present only when it holds no timed line.
 */
export type TimedLyricsResult = {
  timed: boolean;
  lines: { time: number; text: string; attribution?: boolean }[];
  /** The song tags of an LRC header: title, artist, album, author, and creator. */
  tags: { key: string; value: string }[];
  /** Only a few lines carry LRC timestamps, so a viewer shows the file as plain text. */
  sparse: boolean;
  text?: string;
};

/** The longest text a viewer previews, the same bound the server reads a preview within. */
const TEXT_PREVIEW_MAX_LENGTH = 512 * 1024;

/** A text route answers in these formats when asked with `format`. */
function withTextFormat(url: string, format: "lyrics" | "webvtt") {
  return `${url}${url.includes("?") ? "&" : "?"}format=${format}`;
}

export type MediaCacheResult = {
  runId: number;
  jobId: number;
  locationId: number;
  cachePath: string;
  status: string;
  alreadyDone: boolean;
};

export type CacheWorkOverview = {
  groupKey: string;
  workId: number;
  workCode: string;
  sourceId: number;
  sourceCode: string;
  sourceName: string;
  files: number;
  bytes: number;
  referencedFiles: number;
  referencedBytes: number;
  orphanFiles: number;
  orphanBytes: number;
  emptyDirectories: number;
  tracked: boolean;
  local: boolean;
};

export type CacheOverview = {
  scannedAt: string;
  mediaFiles: number;
  mediaBytes: number;
  referencedFiles: number;
  referencedBytes: number;
  orphanFiles: number;
  orphanBytes: number;
  protectedFiles: number;
  missingReferences: number;
  emptyDirectories: number;
  works: CacheWorkOverview[];
  transcode: TranscodeCacheOverview;
};

export type TranscodeCacheOverview = {
  files: number;
  bytes: number;
  limitBytes: number;
  scannedAt: string;
};

export type TranscodeCacheClearResult = {
  deletedFiles: number;
  freedBytes: number;
};

/** An audio stream of a video file. */
export type VideoAudioTrack = {
  /** The stream's index in the file, which playback info requests name. */
  streamIndex: number;
  codec: string;
  channels?: number;
  /** An ISO 639 code; absent when the file does not say. */
  language?: string;
  title?: string;
  /** The file's default flag. */
  default: boolean;
};

export type VideoPlaybackInfo = {
  delivery: "direct" | "hls";
  /** How the server converts the video; absent from servers that do not say. */
  conversion?: "none" | "remux" | "transcode";
  url: string;
  durationSeconds: number;
  seekable: boolean;
  /** The audio streams of the file; absent for a video without audio. */
  audioTracks?: VideoAudioTrack[];
  /** The stream index of the audio track that plays. */
  audioStream?: number;
  /** Embedded text subtitle streams; absent when the video has none or the server does not list them. */
  subtitles?: VideoEmbeddedSubtitle[];
};

/** What a playback info request asks for instead of the server's choice: a conversion or the file itself. */
export type PlaybackForce = "transcode" | "direct" | null;

/**
 * How the audio player plays one location: "direct" is the file itself, "hls" a
 * playlist the server converts as it is played, and "prepared" one complete
 * conversion for a browser without HLS playback.
 */
export type AudioPlaybackInfo = {
  delivery: "direct" | "hls" | "prepared";
  conversion?: "none" | "transcode";
  url: string;
  durationSeconds: number;
  seekable: boolean;
};

/** An embedded text subtitle stream, served as WebVTT from `url`. */
export type VideoEmbeddedSubtitle = {
  stream: number;
  codec: string;
  language?: string;
  title?: string;
  default: boolean;
  forced: boolean;
  url: string;
};

export type CacheMaintenanceResult = {
  runId: number;
  jobId: number;
  status: "queued" | "running" | "succeeded" | "failed";
  queued: number;
};

export type MediaCleanupTarget = {
  kind: "cache" | "local" | "local_root";
  locationId: number;
  folderId?: number;
  expectedPath?: string;
};

/** A local file that holds the same bytes as the other files of its group. */
export type DuplicateFile = {
  locationId: number;
  mediaItemId: number;
  workId: number;
  workCode: string;
  /** The file's path relative to the library. */
  path: string;
};

export type DuplicateFileGroup = {
  sizeBytes: number;
  files: DuplicateFile[];
};

export type DuplicateFilesResult = {
  /** False while files that could be identical are still unchecked; repeat the request to continue. */
  complete: boolean;
  checkedFiles: number;
  pendingFiles: number;
  pendingBytes: number;
  groups: DuplicateFileGroup[];
};

export type MediaCleanupMode = "files_only" | "files_and_forget_work";

export type MediaCleanupResult = {
  runId: number;
  jobId: number;
  status: "queued" | "running" | "succeeded" | "partial" | "failed";
  queued: number;
};

export const mediaApi = {
  /**
   * Whether a work image thumbnail at `path` that failed to load may still
   * come. A HEAD request runs the server's checks without making one; a client
   * error such as 404 means it never will, anything else is worth another try.
   */
  mediaThumbnailMayLoad: async (path: string, signal?: AbortSignal) => {
    const { status } = await fetchAPI(path, { method: "HEAD", signal });
    return status < 400 || status >= 500 || status === 408 || status === 429;
  },
  getMediaText: (locationId: number, signal?: AbortSignal) =>
    getJSON<MediaTextPreview>(`/api/media/${locationId}/text`, signal),
  /**
   * Reads a text file named by the server's text URL, such as a remote source's,
   * as plain text within the preview bound.
   */
  getTextPreview: (url: string, signal?: AbortSignal) => getText(url, signal, { maxLength: TEXT_PREVIEW_MAX_LENGTH }),
  /** Reads a lyrics file of a work as timed lines; every kind of location is read where its bytes are. */
  getMediaLyrics: (locationId: number, signal?: AbortSignal) =>
    getJSON<TimedLyricsResult>(`/api/media/${locationId}/text?format=lyrics`, signal),
  /** Reads a subtitle file of a work as WebVTT for a `<track>` element. */
  getMediaSubtitle: (locationId: number, signal?: AbortSignal) =>
    getText(`/api/media/${locationId}/text?format=webvtt`, signal),
  /** Reads a remote source's text file, named by the server's text URL, as timed lines. */
  getTextUrlLyrics: (url: string, signal?: AbortSignal) =>
    getJSON<TimedLyricsResult>(withTextFormat(url, "lyrics"), signal),
  /** Reads a remote source's subtitle file, named by the server's text URL, as WebVTT. */
  getTextUrlSubtitle: (url: string, signal?: AbortSignal) => getText(withTextFormat(url, "webvtt"), signal),
  /** Reads text the client already holds, such as a translation or a transcription, as timed lines. */
  parseLyrics: (text: string, signal?: AbortSignal) =>
    postJSONBody<TimedLyricsResult>("/api/lyrics/parse", { text }, signal),
  /** Reads an embedded subtitle stream as WebVTT from the URL playback info lists. */
  getVideoSubtitle: (url: string, signal?: AbortSignal) => getText(url, signal),
  /** Compares the local files of a work's family by content; one request does a bounded share of the work. */
  findWorkDuplicateFiles: (workId: number) =>
    postJSON<DuplicateFilesResult>(`/api/works/${workId}/local-files/duplicates`),
  /**
   * `force` asks for a conversion (compatibility playback) or the file itself
   * (direct playback) instead of the server's choice. `audioStream` names an
   * audio track by its stream index; without it the default track plays.
   */
  getVideoPlaybackInfo: (
    locationId: number,
    capabilities: string[],
    force: PlaybackForce = null,
    signal?: AbortSignal,
    audioStream: number | null = null,
  ) => {
    const query = new URLSearchParams();
    if (capabilities.length > 0) query.set("capabilities", capabilities.join(","));
    if (force === "transcode") query.set("forceTranscode", "1");
    if (force === "direct") query.set("forceDirect", "1");
    if (audioStream !== null) query.set("audioStream", String(audioStream));
    const suffix = query.size > 0 ? `?${query.toString()}` : "";
    return getJSON<VideoPlaybackInfo>(`/api/media/${locationId}/playback${suffix}`, signal);
  },
  /**
   * How the audio player plays a library location, decided on the server from
   * the probed file and the declared capabilities. A location of a video plays
   * only its audio. `forceTranscode` is compatibility playback.
   */
  getAudioPlaybackInfo: (
    locationId: number,
    options: { capabilities: string[]; forceTranscode?: boolean },
    signal?: AbortSignal,
  ) => {
    const query = new URLSearchParams({ profile: "audio" });
    if (options.capabilities.length > 0) query.set("capabilities", options.capabilities.join(","));
    if (options.forceTranscode) query.set("forceTranscode", "1");
    return getJSON<AudioPlaybackInfo>(`/api/media/${locationId}/playback?${query.toString()}`, signal);
  },
  setMediaLyricsPreference: (audioMediaItemId: number, lyricsMediaItemId: number) =>
    putJSONBody<{ audioMediaItemId: number; lyricsMediaItemId: number }>(
      `/api/media/${audioMediaItemId}/lyrics-preference`,
      { lyricsMediaItemId },
    ),
  clearMediaLyricsPreference: (audioMediaItemId: number) =>
    deleteJSON<{ audioMediaItemId: number; lyricsMediaItemId: null }>(
      `/api/media/${audioMediaItemId}/lyrics-preference`,
    ),
  /** Stores this viewer's lyrics timing offset; 0 removes it and the lyrics choice is kept. */
  setMediaLyricsOffset: (audioMediaItemId: number, lyricsOffsetMs: number) =>
    putJSONBody<{ audioMediaItemId: number; lyricsMediaItemId: number | null; lyricsOffsetMs: number }>(
      `/api/media/${audioMediaItemId}/lyrics-preference`,
      { lyricsOffsetMs },
    ),
  /** Returns a local location's loudness, measuring it on the server first when needed. */
  getMediaLoudness: (locationId: number, signal?: AbortSignal) =>
    getJSON<MediaLoudness>(`/api/media/${locationId}/loudness`, signal),
  setWorkLyricsAssignments: (workId: number, assignments: LyricsAssignmentChange[]) =>
    putJSONBody<{ workId: number; assignments: LyricsAssignmentChange[] }>(`/api/works/${workId}/lyrics-assignments`, {
      assignments,
    }),
  getWorkFileDisplayNames: (workId: number, signal?: AbortSignal) =>
    getJSON<FileDisplayNames>(`/api/works/${workId}/file-display-names`, signal),
  setWorkFileDisplayNames: (workId: number, change: FileDisplayNamesChange) =>
    putJSONBody<FileDisplayNames>(`/api/works/${workId}/file-display-names`, change),
  cacheMediaLocation: (locationId: number) => postJSON<MediaCacheResult>(`/api/media/${locationId}/cache`),
  getCacheOverview: () => getJSON<CacheOverview>("/api/cache/overview"),
  clearTranscodeCache: () => deleteJSON<TranscodeCacheClearResult>("/api/cache/transcodes"),
  cleanupCache: (payload: { mode: "orphans"; groupKeys: string[] } | { mode: "works"; workIds: number[] }) =>
    postJSONBody<CacheMaintenanceResult>("/api/cache/cleanup", payload),
  deleteMediaCacheLocation: (locationId: number) => deleteJSON<MediaCleanupResult>(`/api/media/${locationId}/cache`),
  deleteMediaLocalLocation: (locationId: number) => deleteJSON<MediaCleanupResult>(`/api/media/${locationId}/local`),
  cleanupMediaLocations: (targets: MediaCleanupTarget[], mode: MediaCleanupMode = "files_only") =>
    postJSONBody<MediaCleanupResult>("/api/media/cleanup", { targets, mode }),
  updateMediaProgress: (
    id: number,
    payload: { locationId: number; positionSeconds: number; durationSeconds: number | null; completed: boolean },
    signal?: AbortSignal,
  ) => sendJSONBody<MediaProgressUpdate>("PATCH", `/api/media-items/${id}/progress`, payload, { signal }),
};
