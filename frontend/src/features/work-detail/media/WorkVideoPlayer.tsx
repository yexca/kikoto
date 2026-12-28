import { Headphones } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { useStableCallback } from "@/hooks/useStableCallback";
import { api, type VideoAudioTrack, type VideoPlaybackInfo } from "@/lib/api";
import { localStore } from "@/lib/clientStorage";
import { startLoad } from "@/lib/effectScope";
import { isConnectionFailure } from "@/lib/failure";
import { playbackURL, videoPlaybackCapabilities } from "@/player/mediaPlayback";
import { usePlayer, type PlaybackMode } from "@/player/PlayerProvider";
import { formatVideoDuration } from "@/player/video/videoControlsModel";
import { VideoPlayerFrame } from "@/player/video/VideoPlayerFrame";
import { VideoPlayerStatus } from "@/player/video/VideoPlayerStatus";
import { VideoPlayerView } from "@/player/video/VideoPlayerView";
import type { VideoStageFailure, VideoStageHandle, VideoStagePosition } from "@/player/video/VideoStage";
import { useVideoCompatibility, videoPlaybackForce } from "@/player/video/videoCompatibility";
import type { VideoSubtitle } from "@/player/video/videoSubtitles";
import { prepareVideoPlayback, videoPlaybackFailureKey } from "@/player/videoPlaybackModel";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import {
  readVideoResumePosition,
  videoResumeStorageKey,
  writeVideoResumePosition,
} from "@/features/work-detail/media/videoResume";
import {
  chooseVideoAudioStream,
  chosenVideoAudioStream,
  forgetChosenVideoAudioStream,
  rejectsVideoAudioStream,
  videoAudioTrackChoices,
  videoAudioTrackLabel,
} from "@/features/work-detail/media/videoAudioTracks";

/** A work video the file viewer plays. */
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

const noSubtitles: VideoSubtitle[] = [];
// While playing, the stored resume position follows the video in steps of this many seconds.
const resumeWriteIntervalSeconds = 5;

const failureMessages: Record<Exclude<VideoStageFailure, "direct" | "transcode">, string> = {
  busy: "videoPlayback.busy",
  playFailed: "videoPlayback.playFailed",
  hlsUnsupported: "videoPlayback.hlsUnsupported",
  playerLoadFailed: "videoPlayback.playerLoadFailed",
  restoreFailed: "videoPlayback.restoreFailed",
};

type WorkVideoPlayerProps = {
  /** The folder's videos, which the player steps through. */
  videos: readonly WorkVideo[];
  index: number;
  onSelect: (index: number) => void;
  /** Plays a video's sound in the global player from `position`; absent for a video that has none to play. */
  onListen?: (position: number) => void;
  onClose: () => void;
};

function videoKey(video: WorkVideo) {
  return `${video.locationId}:${video.url}`;
}

/**
 * The full-screen player for a work's videos, in the layout it shares with the
 * Record player. It continues from the position this browser stored, plays what the server's playback info chooses, prepares a file the
 * browser cannot play again as a conversion, and offers the audio tracks of a
 * video with several. It enters fullscreen only from its controls, and keeps
 * it from one video to the next.
 */
export function WorkVideoPlayer(props: WorkVideoPlayerProps) {
  const { t } = useTranslation();
  const video = props.videos[props.index];
  return (
    <VideoPlayerFrame label={t("videoPlayback.playerLabel", { name: video.name })} onClose={props.onClose}>
      <WorkVideoView key={videoKey(video)} {...props} />
    </VideoPlayerFrame>
  );
}

/** One video of the player, remounted per video so each starts with its own position. */
function WorkVideoView({ videos, index, onSelect, onListen }: WorkVideoPlayerProps) {
  const { t, i18n } = useTranslation();
  const video = videos[index];
  const { locationId, url: fallbackUrl, durationSeconds, canTranscode } = video;
  const subtitles = video.subtitles ?? noSubtitles;
  const principalID = useAuth().user?.id ?? null;
  const resumeStorageKey = videoResumeStorageKey(principalID);
  const player = usePlayer();
  const stage = useRef<VideoStageHandle | null>(null);
  const [playback, setPlayback] = useState<VideoPlaybackInfo | null>(null);
  const compatibility = useVideoCompatibility();
  const playbackMode = compatibility.mode;
  const [retryToken, setRetryToken] = useState(0);
  // The audio track chosen in this page session; null plays the default track.
  const [audioStream, setAudioStream] = useState(() => chosenVideoAudioStream(principalID, locationId));
  const [audioTracks, setAudioTracks] = useState<VideoAudioTrack[]>([]);
  const [error, setError] = useState<{ message: string; cause?: unknown } | null>(null);
  const [stored] = useState(() => readVideoResumePosition(localStore, resumeStorageKey, locationId));
  const writtenRef = useRef<number | null>(stored);

  const displayedDuration = playback?.durationSeconds || durationSeconds || 0;

  const writeResumePosition = useStableCallback((position: number, duration?: number) => {
    writeVideoResumePosition(localStore, resumeStorageKey, locationId, position, duration ?? displayedDuration);
    writtenRef.current = position;
  });

  // The position follows the video every few seconds while it plays, and at once on any other report.
  const notePosition = ({ position, duration, moment }: VideoStagePosition) => {
    const written = writtenRef.current;
    if (moment === "time" && written !== null && Math.abs(position - written) < resumeWriteIntervalSeconds) return;
    writeResumePosition(position, duration);
  };

  useEffect(() => {
    if (!canTranscode || locationId <= 0) {
      setPlayback({
        delivery: "direct",
        url: playbackURL(fallbackUrl, "video"),
        durationSeconds: durationSeconds ?? 0,
        seekable: true,
      });
      return;
    }
    setPlayback(null);
    return startLoad(
      (signal) =>
        prepareVideoPlayback(
          async () =>
            api.getVideoPlaybackInfo(
              locationId,
              await videoPlaybackCapabilities(),
              videoPlaybackForce(playbackMode),
              signal,
              audioStream,
            ),
          signal,
        ),
      {
        onSuccess: (value) => {
          setAudioTracks(videoAudioTrackChoices(value));
          setPlayback(value);
        },
        onError: (reason) => {
          if (audioStream !== null && rejectsVideoAudioStream(reason)) {
            forgetChosenVideoAudioStream(principalID, locationId);
            setAudioStream(null);
            return;
          }
          setError({
            message: videoPlaybackFailureKey(reason),
            cause: isConnectionFailure(reason) ? reason : undefined,
          });
        },
      },
    );
  }, [audioStream, canTranscode, durationSeconds, fallbackUrl, locationId, playbackMode, principalID, retryToken]);

  // The video takes over from the global audio player, and pauses when that player starts again.
  useEffect(() => {
    if (player.isPlaying) stage.current?.pause();
  }, [player.isPlaying]);

  // A file the browser cannot play, or a remux it cannot decode, is prepared again as a conversion.
  const fail = (failure: VideoStageFailure) => {
    const convertible = failure === "transcode" || (failure === "direct" && canTranscode);
    if (convertible && compatibility.fallBack()) return;
    setError({
      message: failure === "direct" || failure === "transcode" ? "videoPlayback.playFailed" : failureMessages[failure],
    });
  };

  // A new track reloads the source like a failure recovery, at the same position and play state.
  const changeAudioTrack = (streamIndex: number) => {
    if (streamIndex === (playback?.audioStream ?? audioStream)) return;
    stage.current?.holdForNewSource();
    chooseVideoAudioStream(principalID, locationId, streamIndex);
    setError(null);
    setAudioStream(streamIndex);
  };

  // Switching keeps the position and play state, as a failure recovery does.
  const changeCompatibility = (mode: PlaybackMode) => {
    if (mode === playbackMode) return;
    stage.current?.holdForNewSource();
    setError(null);
    compatibility.choose(mode);
  };

  const source = error ? null : playback;
  const listen = onListen && (() => onListen(stage.current?.currentTime() ?? 0));
  const stepTo = (target: number) => (videos[target] ? () => onSelect(target) : null);

  return (
    <VideoPlayerView
      stage={stage}
      playable={source !== null}
      title={video.name}
      meta={[video.folder, typeof video.sizeBytes === "number" ? formatBytes(video.sizeBytes) : ""]
        .filter(Boolean)
        .join(" · ")}
      index={index}
      total={videos.length}
      actions={
        listen ? [{ key: "listen", label: t("libraryDetail.playAsAudio"), icon: <Headphones />, onSelect: listen }] : []
      }
      playlist={
        videos.length > 1
          ? {
              items: videos.map((item) => ({
                key: videoKey(item),
                title: item.name,
                detail: item.durationSeconds ? formatVideoDuration(item.durationSeconds) : undefined,
              })),
              current: videoKey(video),
              onSelect: (key) => onSelect(videos.findIndex((item) => videoKey(item) === key)),
            }
          : undefined
      }
      resumedFrom={error ? null : stored}
      onPrevious={stepTo(index - 1)}
      onNext={stepTo(index + 1)}
      playback={source}
      start={{ position: stored ?? 0, playing: true }}
      subtitles={subtitles}
      fallbackDuration={durationSeconds ?? 0}
      onFailure={fail}
      onPlay={player.pause}
      onPosition={notePosition}
      audioTrack={
        audioTracks.length > 0
          ? {
              options: audioTracks.map((track, position) => ({
                key: String(track.streamIndex),
                label: videoAudioTrackLabel(track, position, t, i18n.language),
              })),
              value: String(playback?.audioStream ?? audioStream ?? ""),
              disabled: !playback,
              onChange: (key) => changeAudioTrack(Number(key)),
            }
          : undefined
      }
      compatibility={canTranscode && locationId > 0 ? { ...compatibility, onChange: changeCompatibility } : undefined}
    >
      <VideoPlayerStatus
        error={error ? t(error.message) : null}
        cause={error?.cause}
        loading={!error && playback === null}
        onRetry={() => {
          stage.current?.holdForNewSource();
          setError(null);
          setRetryToken((value) => value + 1);
        }}
      />
    </VideoPlayerView>
  );
}
