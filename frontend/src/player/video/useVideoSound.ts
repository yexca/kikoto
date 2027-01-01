import { type RefObject, useEffect, useRef } from "react";

import { useStableCallback } from "@/hooks/useStableCallback";

import { onRecallVideo, showPlayer, type ShownPlayer } from "../playerEvents";
import { usePlayer, type QueueStart } from "../PlayerProvider";
import { useVideoPlayerFrame, VIDEO_LEAVE_MS } from "./VideoPlayerFrame";
import type { VideoStageHandle, VideoStagePosition, VideoStageStart } from "./VideoStage";

// Where one player takes over from the other, a smaller difference than this is not worth a second jump.
const SYNC_TOLERANCE_SECONDS = 0.75;
// A sound that has not started by now leaves the video paused and its player closed.
const HANDOVER_TIMEOUT_MS = 10_000;

/** A video opened from its sound in the global player. `start` is where the sound stood; null once it stepped on. */
export type ReturnedVideo = { start: VideoStageStart | null };

/**
 * Which player has the video's sound. `toPlayer` and `fromPlayer` are the
 * moments between the two, where the one that had it keeps sounding until the
 * other starts. `left` is a player on its way off the screen.
 */
type SoundOwner = "video" | "toPlayer" | "left" | "fromPlayer";

export type VideoSound = {
  /** Continues the sound in the full view of the global player; absent for a video without a sound. */
  listen?: () => void;
  onPlay: () => void;
  onPlaying: () => void;
  onPosition: (report: VideoStagePosition) => void;
  /** Whether the sound is the video's own, not on its way to or from the global player. */
  settled: () => boolean;
};

/**
 * Keeps one sound between an open video and the global player, and moves it
 * from one to the other without a silence. The player that has the sound goes
 * on until the other one sounds, which then stands where the first reached.
 *
 * Swiping the video down hands its sound to the Compact bar, which leads back
 * to the video; Play as audio hands it to the full view. Either way the video
 * player leaves the screen at once. A paused or muted video that shrinks
 * leaves the player paused. Closing a video that came back from the Compact
 * bar also returns the queue it replaced.
 */
export function useVideoSound({
  stage,
  locationId,
  onListen,
  returned,
}: {
  stage: RefObject<VideoStageHandle | null>;
  /** The video's file as the global player's queue names it. */
  locationId: number;
  /** Starts the sound in the global player; absent for a video without one. */
  onListen?: (start: QueueStart) => void;
  returned?: ReturnedVideo;
}): VideoSound {
  const player = usePlayer();
  const { isPlaying, onSoundStart } = player;
  const { exits, leave, setAway } = useVideoPlayerFrame();
  const ownerRef = useRef<SoundOwner>(returned?.start?.playing ? "fromPlayer" : "video");
  const returnedRef = useRef(returned !== undefined);
  // Set once the player that takes over has jumped to where the other one reached.
  const caughtUpRef = useRef(false);
  const timerRef = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timerRef.current), []);

  const after = (milliseconds: number, action: () => void) => {
    window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(action, milliseconds);
  };

  const depart = useStableCallback(() => {
    ownerRef.current = "left";
    stage.current?.pause();
    after(VIDEO_LEAVE_MS, leave);
  });

  const handOver = (view: ShownPlayer) => {
    const video = stage.current;
    if (!video || !onListen) return;
    const { playing, muted, sounding } = video.sound();
    const collapsed = view === "compact";
    const start: QueueStart = {
      positionSeconds: video.currentTime(),
      playing: !collapsed || (playing && !muted),
      sounding,
      collapsedVideo: collapsed,
    };
    ownerRef.current = "toPlayer";
    caughtUpRef.current = false;
    setAway(true);
    showPlayer(view);
    onListen(start);
    if (sounding && start.playing) after(HANDOVER_TIMEOUT_MS, depart);
    else depart();
  };

  // A video that has not started yet leaves the sound where it is.
  const leaveSound = (view: ShownPlayer) => {
    player.setVideoCollapsed(view === "compact");
    setAway(true);
    showPlayer(view);
    depart();
  };

  const takeOver = () => {
    const video = stage.current;
    const sound = player.currentTrack?.locationId === locationId ? player.queueSnapshot().positionSeconds : null;
    if (
      video &&
      sound !== null &&
      !caughtUpRef.current &&
      Math.abs(sound - video.currentTime()) > SYNC_TOLERANCE_SECONDS
    ) {
      // The seek reports itself, and the video takes over then.
      caughtUpRef.current = true;
      video.seekTo(sound);
      return;
    }
    ownerRef.current = "video";
    player.pause();
  };

  const soundStarted = useStableCallback((position: number) => {
    if (ownerRef.current !== "toPlayer" || player.currentTrack?.locationId !== locationId) return;
    const video = stage.current;
    if (
      video?.sound().sounding &&
      !caughtUpRef.current &&
      Math.abs(video.currentTime() - position) > SYNC_TOLERANCE_SECONDS
    ) {
      // The seek reports itself as another start, and the video leaves then.
      caughtUpRef.current = true;
      player.seekTo(video.currentTime());
      return;
    }
    depart();
  });
  useEffect(() => onSoundStart(soundStarted), [onSoundStart, soundStarted]);

  const playerLocationId = player.currentTrack?.locationId;
  useEffect(() => {
    // The listener went on to another track before this video's sound took over.
    if (ownerRef.current === "toPlayer" && playerLocationId !== locationId) depart();
  }, [depart, locationId, playerLocationId]);

  useEffect(() => {
    // The global player started something, such as from a headset button.
    if (isPlaying && ownerRef.current === "video") stage.current?.pause();
    // It stopped before the video left, or could not play.
    if (!isPlaying && ownerRef.current === "toPlayer") depart();
  }, [depart, isPlaying, stage]);

  const close = useStableCallback(() => {
    // The sound of a video that never started goes on.
    if (returnedRef.current && ownerRef.current === "video") {
      player.closeVideo(locationId, stage.current?.currentTime() ?? 0);
    }
    leave();
  });
  const collapse = useStableCallback(() => {
    if (ownerRef.current === "fromPlayer") leaveSound("compact");
    else if (onListen) handOver("compact");
    else close();
  });
  useEffect(() => {
    exits.current = { close, collapse };
    return () => {
      exits.current = null;
    };
  }, [close, collapse, exits]);

  const comeBack = useStableCallback(() => {
    const owner = ownerRef.current;
    if (owner !== "toPlayer" && owner !== "left") return false;
    // The player has moved on to another track, whose video is a different one.
    if (player.currentTrack?.locationId !== locationId) return false;
    window.clearTimeout(timerRef.current);
    returnedRef.current = true;
    caughtUpRef.current = false;
    setAway(false);
    if (owner === "left" && player.isPlaying) {
      ownerRef.current = "fromPlayer";
      stage.current?.seekTo(player.queueSnapshot().positionSeconds);
      stage.current?.play();
    } else {
      ownerRef.current = "video";
      player.pause();
    }
    return true;
  });
  useEffect(() => onRecallVideo(comeBack), [comeBack]);

  return {
    listen:
      onListen &&
      (() => {
        if (ownerRef.current === "fromPlayer") leaveSound("full");
        else handOver("full");
      }),
    onPlay: () => {
      if (ownerRef.current === "video" && player.isPlaying) player.pause();
    },
    onPlaying: () => {
      if (ownerRef.current === "fromPlayer") takeOver();
    },
    onPosition: ({ moment }) => {
      if (ownerRef.current !== "fromPlayer") return;
      if (moment === "seeked" && caughtUpRef.current) takeOver();
      // The viewer paused, or the video ended, before it took over. A page that hides pauses it too.
      else if (moment === "ended" || (moment === "pause" && document.visibilityState === "visible")) {
        ownerRef.current = "video";
        player.pause();
      }
    },
    settled: () => ownerRef.current === "video",
  };
}
