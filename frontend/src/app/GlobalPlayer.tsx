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
  const [watched, setWatched] = useState<Omit<WatchedVideo, "onClose"> | null>(null);
  const watchVideo = () => {
    const track = player.currentTrack;
    // A video still leaving the screen comes back itself.
    if (!track || recallVideo()) return;
    setWatched({ track, start: { position: player.queueSnapshot().positionSeconds, playing: player.isPlaying } });
  };
  const QueuedVideo = watched?.track.record ? QueuedRecordVideo : QueuedWorkVideo;

  return (
    <>
      {!keyboardOpen && <PlayerDock onWatchVideo={offline ? undefined : watchVideo} />}
      {watched && <QueuedVideo {...watched} onClose={() => setWatched(null)} />}
    </>
  );
}
