import type { TFunction } from "i18next";
import { Video } from "lucide-react";

import type { RecordAsset, RecordProgress } from "@/lib/api";
import type { VideoPlaylistItem } from "@/player/video/VideoPlaylist";

import { RecordPicture, WatchedBar } from "./RecordGrid";
import { watchedFraction } from "./recordProgress";
import { baseName, formatPlaybackTime } from "./recordsModel";

/** A video's row in the player's list of its folder's videos: its thumbnail with the share watched, name, and length. */
export function recordPlaylistItem(
  video: RecordAsset,
  progress: RecordProgress | undefined,
  t: TFunction,
): VideoPlaylistItem {
  const fraction = watchedFraction(progress);
  const duration = video.durationSeconds ?? progress?.durationSeconds;
  return {
    key: String(video.id),
    title: baseName(video.name),
    detail: [duration ? formatPlaybackTime(duration) : null, progress?.completed ? t("records.watched") : null]
      .filter(Boolean)
      .join(" · "),
    picture: (
      <RecordPicture src={video.thumbnailUrl} icon={<Video className="h-5 w-5" />} className="w-24">
        {fraction !== null && <WatchedBar fraction={fraction} />}
      </RecordPicture>
    ),
  };
}
