import { useEffect, useState } from "react";

import type { VideoPlaybackInfo } from "@/lib/api";

/** How the server delivers a video: the file itself, its stream copied into HLS, or a conversion. */
export type VideoDelivery = "direct" | "remux" | "transcode";

/**
 * Compatibility playback of one video: whether the server is asked to convert
 * it, and whether a playback failure rather than the viewer asked.
 */
export type VideoCompatibility = { forced: boolean; afterFailure: boolean };

/** The compatibility choice the video controls show and change. */
export type VideoCompatibilityControl = VideoCompatibility & {
  /** Shows briefly after a failure turned compatibility playback on. */
  notice: boolean;
  onChange: (forced: boolean) => void;
};

export type VideoCompatibilityOption = {
  key: "auto" | "compatible";
  checked: boolean;
  /** Choosing it would prepare the same conversion again. */
  disabled: boolean;
  hint: VideoDelivery | "afterFailure" | null;
};

const noticeMilliseconds = 3000;

export function videoDelivery(playback: Pick<VideoPlaybackInfo, "delivery" | "conversion">): VideoDelivery {
  if (playback.delivery === "direct") return "direct";
  return playback.conversion === "remux" ? "remux" : "transcode";
}

/**
 * The two playback modes: automatic, which shows how the server chose to
 * deliver the video, and compatibility, which the viewer cannot choose while
 * the automatic choice already converts.
 */
export function videoCompatibilityOptions(
  compatibility: VideoCompatibility,
  playback: Pick<VideoPlaybackInfo, "delivery" | "conversion">,
): VideoCompatibilityOption[] {
  const delivery = videoDelivery(playback);
  return [
    { key: "auto", checked: !compatibility.forced, disabled: false, hint: compatibility.forced ? null : delivery },
    {
      key: "compatible",
      checked: compatibility.forced,
      disabled: !compatibility.forced && delivery === "transcode",
      hint: compatibility.forced && compatibility.afterFailure ? "afterFailure" : null,
    },
  ];
}

/**
 * Compatibility playback for the video a player shows; it lasts as long as
 * the player, which is remounted per video.
 */
export function useVideoCompatibility() {
  const [state, setState] = useState<VideoCompatibility & { notice: boolean }>({
    forced: false,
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
    /** Turns compatibility playback on after a failure; false when it was already on. */
    fallBack: () => {
      if (state.forced) return false;
      setState({ forced: true, afterFailure: true, notice: true });
      return true;
    },
    choose: (forced: boolean) => setState({ forced, afterFailure: false, notice: false }),
  };
}
