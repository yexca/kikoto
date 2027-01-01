import type { PlayerTrack } from "@/player/playerTypes";
import { videoSubtitlesFor, type VideoSubtitle } from "@/player/video/videoSubtitles";

/** A work video the full-screen player plays. */
export type WorkVideo = {
  locationId: number;
  /** The file's name without its extension. */
  name: string;
  /** The folder it is in, from the work's own; empty for one beside no folder. */
  folder: string;
  sizeBytes?: number | null;
  /** The file itself, played as it is when the server cannot convert it. */
  url: string;
  durationSeconds: number | null;
  canTranscode: boolean;
  /** Same-name subtitle files beside the video. */
  subtitles?: VideoSubtitle[];
};

type VideoFile = Pick<
  PlayerTrack,
  | "locationId"
  | "title"
  | "folderPath"
  | "sizeBytes"
  | "streamUrl"
  | "durationSeconds"
  | "locationType"
  | "sourcePath"
  | "lyricsChoices"
>;

/** A video file as its player shows it, from the directory or from the global player's queue. */
export function workVideoOf(file: VideoFile): WorkVideo {
  return {
    locationId: file.locationId,
    // A name whose last part has no letters, such as "Part 1.5", has no extension to leave out.
    name: file.title.replace(/\.(?=\d*[a-z])[a-z\d]{2,4}$/i, ""),
    folder: file.folderPath,
    sizeBytes: file.sizeBytes,
    url: file.streamUrl,
    durationSeconds: file.durationSeconds ?? null,
    canTranscode: file.locationType === "local" || file.locationType === "cache",
    subtitles: videoSubtitlesFor(file.sourcePath || file.title, file.lyricsChoices ?? []),
  };
}

/** The queued videos in the same folder as one of them, which its player steps through. */
export function queuedFolderVideos(queue: readonly PlayerTrack[], track: PlayerTrack): WorkVideo[] {
  const seen = new Set<number>();
  return queue
    .filter((item) => {
      const beside =
        item.kind === "video" &&
        !item.record &&
        item.workCode === track.workCode &&
        item.folderPath === track.folderPath &&
        !seen.has(item.locationId);
      if (beside) seen.add(item.locationId);
      return beside;
    })
    .map(workVideoOf);
}
