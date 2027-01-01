import { useState } from "react";

import { usePlayer } from "@/player/PlayerProvider";
import type { PlayerTrack } from "@/player/playerTypes";
import type { ReturnedVideo } from "@/player/video/useVideoSound";
import type { VideoStageStart } from "@/player/video/VideoStage";

import { queuedFolderVideos } from "./workVideos";
import { WorkVideoPlayer } from "./WorkVideoPlayer";

/**
 * The video of a queued work track, opened from the global player over
 * whichever page shows. It goes on from where the sound stands, and steps
 * through the queued videos of the same folder.
 */
export function QueuedWorkVideo({
  track,
  start,
  onClose,
}: {
  track: PlayerTrack;
  start: VideoStageStart;
  onClose: () => void;
}) {
  const player = usePlayer();
  // The list stays as the queue had it, so nothing moves under the open video.
  const [videos] = useState(() => queuedFolderVideos(player.queue, track));
  const [index, setIndex] = useState(() =>
    Math.max(
      0,
      videos.findIndex((video) => video.locationId === track.locationId),
    ),
  );
  const [returned, setReturned] = useState<ReturnedVideo>({ start });

  return (
    <WorkVideoPlayer
      videos={videos}
      index={index}
      returned={returned}
      onSelect={(next) => {
        setReturned({ start: null });
        setIndex(next);
      }}
      onListen={(from) => player.playQueue(player.queue, videos[index].locationId, from)}
      onClose={onClose}
    />
  );
}
