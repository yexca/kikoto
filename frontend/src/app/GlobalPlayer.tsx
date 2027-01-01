import { useState } from "react";

import { lazyDialog } from "@/components/lazyDialog";
import { PlayerDock } from "@/player/dock/PlayerDock";
import { recallVideo } from "@/player/playerEvents";
import { usePlayer } from "@/player/PlayerProvider";
import type { PlayerTrack } from "@/player/playerTypes";
import type { VideoStageStart } from "@/player/video/VideoStage";

type WatchedVideo = { track: PlayerTrack; start: VideoStageStart; onClose: () => void };

// The video players load with the pages they belong to, or once a video opens from here.
const { Dialog: QueuedWorkVideo } = lazyDialog<WatchedVideo>(
  () => import("@/features/work-detail/media/QueuedWorkVideo").then((module) => module.QueuedWorkVideo),
  ({ onClose }) => onClose(),
);
const { Dialog: QueuedRecordVideo } = lazyDialog<WatchedVideo>(
  () => import("@/features/records").then((module) => module.QueuedRecordVideo),
  ({ onClose }) => onClose(),
);

/** The global player, and the video it opens over any page when the sound it plays is a video's. */
export function GlobalPlayer({ keyboardOpen, offline }: { keyboardOpen: boolean; offline: boolean }) {
  const player = usePlayer();
  // Each opening has a number, so a video never takes over the player of one that still leaves the screen.
  const [watched, setWatched] = useState<{ opening: number; video: Omit<WatchedVideo, "onClose"> } | null>(null);
  const watchVideo = () => {
    const track = player.currentTrack;
    // A video still leaving the screen comes back itself.
    if (!track || recallVideo()) return;
    const start = { position: player.queueSnapshot().positionSeconds, playing: player.isPlaying };
    setWatched((current) => ({ opening: (current?.opening ?? 0) + 1, video: { track, start } }));
  };
  const QueuedVideo = watched?.video.track.record ? QueuedRecordVideo : QueuedWorkVideo;

  return (
    <>
      {!keyboardOpen && <PlayerDock onWatchVideo={offline ? undefined : watchVideo} />}
      {watched && <QueuedVideo key={watched.opening} {...watched.video} onClose={() => setWatched(null)} />}
    </>
  );
}
