import { useEffect, useState } from "react";

import type { PlaybackForce, VideoPlaybackInfo } from "@/lib/api";
import type { PlaybackMode } from "@/player/playerTypes";

/** How the server delivers a video: the file itself, its stream copied into HLS, or a conversion. */
export type VideoDelivery = "direct" | "remux" | "transcode";

/**
 * The playback mode of one video, the audio player's modes: the server's
 * choice, a conversion, or the file itself. `afterFailure` marks compatibility
 * playback a playback failure chose rather than the viewer.
 */
export type VideoCompatibility = { mode: PlaybackMode; afterFailure: boolean };

/** The playback mode the video controls show and change. */
export type VideoCompatibilityControl = VideoCompatibility & {
  /** Shows briefly after a failure turned compatibility playback on. */
  notice: boolean;
  onChange: (mode: PlaybackMode) => void;
};

export type VideoCompatibilityOption = {
  key: PlaybackMode;
  checked: boolean;
  /** Choosing it would play what the automatic choice already plays. */
  disabled: boolean;
  hint: VideoDelivery | "afterFailure" | null;
};

const noticeMilliseconds = 3000;

export function videoDelivery(playback: Pick<VideoPlaybackInfo, "delivery" | "conversion">): VideoDelivery {
  if (playback.delivery === "direct") return "direct";
  return playback.conversion === "remux" ? "remux" : "transcode";
}

/** What a playback info request asks for in a mode. */
export function videoPlaybackForce(mode: PlaybackMode): PlaybackForce {
  if (mode === "compatible") return "transcode";
  return mode === "direct" ? "direct" : null;
}

/**
 * The three playback modes: automatic, which shows how the server chose to
 * deliver the video, compatibility, and direct. While the automatic choice
 * already converts, or already plays the file itself, the mode that would
 * repeat it cannot be chosen.
 */
export function videoCompatibilityOptions(
  compatibility: VideoCompatibility,
  playback: Pick<VideoPlaybackInfo, "delivery" | "conversion">,
): VideoCompatibilityOption[] {
  const delivery = videoDelivery(playback);
  const automatic = compatibility.mode === "auto";
  return [
    { key: "auto", checked: automatic, disabled: false, hint: automatic ? delivery : null },
    {
      key: "compatible",
      checked: compatibility.mode === "compatible",
      disabled: automatic && delivery === "transcode",
      hint: compatibility.mode === "compatible" && compatibility.afterFailure ? "afterFailure" : null,
    },
    {
      key: "direct",
      checked: compatibility.mode === "direct",
      disabled: automatic && delivery === "direct",
      hint: null,
    },
  ];
}

/**
 * The playback mode of the video a player shows; it lasts as long as the
 * player, which is remounted per video.
 */
export function useVideoCompatibility() {
  const [state, setState] = useState<VideoCompatibility & { notice: boolean }>({
    mode: "auto",
    afterFailure: false,
    notice: false,
  });

  useEffect(() => {
    if (!state.notice) return;
    const timer = window.setTimeout(() => setState((value) => ({ ...value, notice: false })), noticeMilliseconds);
    return () => window.clearTimeout(timer);
  }, [state.notice]);

  return {
    ...state,
    /** Turns compatibility playback on after the automatic choice failed; false in any other mode. */
    fallBack: () => {
      if (state.mode !== "auto") return false;
      setState({ mode: "compatible", afterFailure: true, notice: true });
      return true;
    },
    choose: (mode: PlaybackMode) => setState({ mode, afterFailure: false, notice: false }),
  };
}
