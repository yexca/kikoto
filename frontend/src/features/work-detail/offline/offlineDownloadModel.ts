import type { DirectoryRoutingRule, MediaFileLocation, MediaItem, WorkDetail } from "@/lib/api";
import type {
  OfflineEnqueueRequest,
  OfflineFile,
  OfflineFileRequest,
  OfflineServerMapping,
  OfflineWorkInfo,
} from "@/lib/offlineStore";

import { nodeAtPath, recommendedDirectoryPath } from "../directory/directoryModel";
import { buildTree, flattenTreeFiles, type TreeTrack } from "../media/mediaTreeModel";

/**
 * How an audio file plays from this device: "direct" as the element decodes
 * it, "transcode" where only the server could convert it, and "unknown" until
 * the server's playback decision says.
 */
export type OfflinePlayability = "direct" | "transcode" | "unknown";

/** One file of a work the download dialog can offer. */
export type DownloadCandidate = {
  /** The path the work detail's media tree shows, with the file's real name. */
  treePath: string;
  folderPath: string;
  title: string;
  kind: "audio" | "text";
  mediaItemId: number;
  /** The local or cache location the bytes come from; null when only a remote stream has them. */
  locationId: number | null;
  size: number | null;
  playability: OfflinePlayability;
  /** The tree paths of an audio file's downloadable lyrics, in the order playback tries them. */
  lyrics: string[];
};

const storedTypes = new Set(["local", "cache"]);

function storedLocation(item: MediaItem | undefined, preferredId: number, fallbacks: (number | null)[]) {
  const locations = item?.locations ?? [];
  const usable = (location: MediaFileLocation | undefined) =>
    location && storedTypes.has(location.locationType) && location.availability === "available" ? location : null;
  for (const id of [preferredId, ...fallbacks]) {
    if (id === null) continue;
    const location = usable(locations.find((candidate) => candidate.id === id));
    if (location) return location;
  }
  return locations.find((location) => usable(location)) ?? null;
}

// Extensions whose codec the element's declared capabilities settle. An
// empty list never decodes in a browser; a missing extension asks the server.
const extensionCapabilities: Record<string, string[]> = {
  ".mp3": ["audio-mp3"],
  ".flac": ["audio-flac"],
  ".wav": ["audio-wav"],
  ".opus": ["audio-ogg-opus"],
  ".wma": [],
  ".ape": [],
  ".dsf": [],
  ".dff": [],
  ".tta": [],
  ".wv": [],
  ".aif": [],
  ".aiff": [],
  ".ac3": [],
};

/** Decides from the name alone whether this device plays an audio file directly, where it can. */
export function audioPlayabilityByName(name: string, capabilities: readonly string[]): OfflinePlayability {
  const dot = name.lastIndexOf(".");
  const extension = dot >= 0 ? name.slice(dot).toLowerCase() : "";
  const keys = extensionCapabilities[extension];
  if (!keys) return "unknown";
  return keys.some((key) => capabilities.includes(key)) ? "direct" : "transcode";
}

function treeFileOf(files: TreeTrack[], locationId: number) {
  return files.find(
    (file) =>
      file.locationId === locationId || file.localLocationId === locationId || file.cacheLocationId === locationId,
  );
}

/**
 * The audio files of a work and the lyrics and subtitle files they play with,
 * each under the path the media tree shows it at: below the work folder, behind
 * the folder's label when the work has several, or the cache path for a
 * cached file.
 */
export function downloadCandidates(work: Pick<WorkDetail, "mediaItems">, capabilities: readonly string[]) {
  const files = flattenTreeFiles(buildTree(work.mediaItems, null));
  const items = new Map(work.mediaItems.map((item) => [item.id, item]));
  const candidate = (file: TreeTrack, kind: "audio" | "text"): DownloadCandidate => {
    const location = storedLocation(items.get(file.mediaItemId), file.locationId, [
      file.localLocationId,
      file.cacheLocationId,
    ]);
    return {
      treePath: file.sourcePath,
      folderPath: file.folderPath,
      title: file.title,
      kind,
      mediaItemId: file.mediaItemId,
      locationId: location?.id ?? null,
      size: location ? location.sizeBytes : file.sizeBytes,
      playability: kind === "audio" ? audioPlayabilityByName(file.title, capabilities) : "direct",
      lyrics: [],
    };
  };
  const audio: DownloadCandidate[] = [];
  const text = new Map<string, DownloadCandidate>();
  for (const file of files) {
    if (file.kind !== "audio") continue;
    const entry = candidate(file, "audio");
    for (const choice of file.lyricsChoices ?? []) {
      const lyricsFile = treeFileOf(files, choice.locationId);
      if (!lyricsFile) continue;
      const lyrics = text.get(lyricsFile.sourcePath) ?? candidate(lyricsFile, "text");
      if (lyrics.locationId === null) continue;
      text.set(lyrics.treePath, lyrics);
      if (!entry.lyrics.includes(lyrics.treePath)) entry.lyrics.push(lyrics.treePath);
    }
    audio.push(entry);
  }
  return { audio, text };
}

/**
 * The folder the work detail opens for playing under the viewer's folder
 * rules, named the way download candidates name it, or null when no folder
 * plays.
 */
export function preferredDownloadFolder(work: Pick<WorkDetail, "mediaItems">, rules: DirectoryRoutingRule[]) {
  const root = buildTree(work.mediaItems, null);
  const node = nodeAtPath(root, recommendedDirectoryPath(root, rules));
  return node?.files.find((file) => file.kind === "audio")?.folderPath ?? null;
}

/**
 * The files a download starts with: what plays from this device in the folder
 * playing now, otherwise in the folder the folder rules prefer, otherwise
 * everywhere.
 */
export function defaultDownloadSelection(
  audio: DownloadCandidate[],
  playingFolder: string | null,
  preferredFolder: string | null = null,
) {
  const eligible = audio.filter((file) => file.locationId !== null && file.playability !== "transcode");
  for (const folder of [playingFolder, preferredFolder]) {
    if (folder === null) continue;
    const inFolder = eligible.filter((file) => file.folderPath === folder);
    if (inFolder.length > 0) return new Set(inFolder.map((file) => file.treePath));
  }
  return new Set(eligible.map((file) => file.treePath));
}

export function offlineWorkInfo(work: WorkDetail): OfflineWorkInfo {
  return {
    title: work.title,
    circle: work.circle,
    voiceActors: work.voiceActors ?? [],
    tags: work.tags ?? [],
    releaseDate: work.releaseDate,
    ageRating: work.ageRating,
    durationSeconds: work.durationSeconds,
    description: work.description,
  };
}

/** The server-relative cover route, when the work's cover is one the downloader may request. */
function coverRoute(coverUrl: string) {
  if (!coverUrl) return undefined;
  try {
    const url = new URL(coverUrl, "http://kikoto.invalid");
    return url.pathname.startsWith("/api/assets/covers/") ? `${url.pathname}${url.search}` : undefined;
  } catch {
    return undefined;
  }
}

/** Whether two sizes of a file under one tree path rule out its being the same file; an unknown size rules out nothing. */
function sizesDiffer(local: number | null, remote: number | null) {
  return local !== null && remote !== null && local !== remote;
}

/**
 * The enqueue request for the selected audio files, their lyrics, the cover,
 * and the detail snapshot. A finished file in `downloaded` whose size the
 * server's file of the same path does not match is left out, so this
 * server's mapping never points its file at the copy on the device.
 */
export function downloadRequest({
  work,
  mediaWorkId,
  serverUrl,
  audio,
  text,
  selected,
  downloaded = [],
}: {
  work: WorkDetail;
  mediaWorkId: number;
  serverUrl: string;
  audio: DownloadCandidate[];
  text: Map<string, DownloadCandidate>;
  selected: ReadonlySet<string>;
  downloaded?: readonly OfflineFile[];
}): OfflineEnqueueRequest {
  const files: OfflineFileRequest[] = [];
  const mapping: OfflineServerMapping = { serverUrl, workId: work.id, mediaWorkId, files: {} };
  const onDevice = new Map(downloaded.map((file) => [file.treePath, file]));
  const add = (file: DownloadCandidate, extra: Partial<OfflineFileRequest>) => {
    if (file.locationId === null || mapping.files[file.treePath]) return;
    const copy = onDevice.get(file.treePath);
    if (copy?.state === "complete" && sizesDiffer(copy.size, file.size)) return;
    files.push({
      treePath: file.treePath,
      kind: file.kind,
      size: file.size,
      source: `/api/media/${file.locationId}/download`,
      ...extra,
    });
    mapping.files[file.treePath] = { mediaItemId: file.mediaItemId, locationId: file.locationId };
  };
  const lyricsFiles: DownloadCandidate[] = [];
  for (const file of audio) {
    if (!selected.has(file.treePath) || file.locationId === null) continue;
    add(file, { lyrics: file.lyrics });
    for (const path of file.lyrics) {
      const lyrics = text.get(path);
      if (lyrics && !lyricsFiles.includes(lyrics)) lyricsFiles.push(lyrics);
    }
  }
  for (const lyrics of lyricsFiles) {
    add(lyrics, { parsedLyrics: `/api/media/${lyrics.locationId}/text?format=lyrics` });
  }
  const cover = coverRoute(work.coverUrl);
  return {
    primaryCode: work.primaryCode,
    work: offlineWorkInfo(work),
    detail: work,
    mapping,
    files,
    ...(cover ? { cover } : {}),
  };
}

/**
 * Matches a downloaded work's files to a server's current files by tree path
 * and size, which stays true when the server's numbers change. A file whose
 * size either side does not know matches on its path alone.
 */
export function remapDownloadedFiles({
  work,
  mediaWorkId,
  serverUrl,
  downloaded,
}: {
  work: WorkDetail;
  mediaWorkId: number;
  serverUrl: string;
  downloaded: OfflineFile[];
}): OfflineServerMapping {
  const { audio, text } = downloadCandidates(work, []);
  const current = new Map<string, DownloadCandidate>();
  for (const file of [...audio, ...text.values()]) current.set(file.treePath, file);
  const mapping: OfflineServerMapping = { serverUrl, workId: work.id, mediaWorkId, files: {} };
  for (const file of downloaded) {
    const match = current.get(file.treePath);
    if (!match || match.locationId === null) continue;
    if (sizesDiffer(file.size, match.size)) continue;
    mapping.files[file.treePath] = { mediaItemId: match.mediaItemId, locationId: match.locationId };
  }
  return mapping;
}
