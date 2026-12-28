import { Headphones, Heart } from "lucide-react";
import { type RefObject, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { useStableCallback } from "@/hooks/useStableCallback";
import { api, type RecordAsset, type RecordProgress, type VideoPlaybackInfo } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { isConnectionFailure } from "@/lib/failure";
import { cn } from "@/lib/tailwindClassNames";
import { videoPlaybackCapabilities } from "@/player/mediaPlayback";
import { usePlayer, usePlayerTime, type PlaybackMode, type QueueSnapshot } from "@/player/PlayerProvider";
import { pausesHiddenVideo, useVideoBackgroundPlayback } from "@/player/video/videoBackgroundPlayback";
import { useVideoCompatibility } from "@/player/video/videoCompatibility";
import { VideoPlayerFrame } from "@/player/video/VideoPlayerFrame";
import type { VideoPlayerAction } from "@/player/video/VideoPlayerHeader";
import { VideoPlayerStatus } from "@/player/video/VideoPlayerStatus";
import { VideoPlayerView } from "@/player/video/VideoPlayerView";
import type { VideoPlaylist } from "@/player/video/VideoPlaylist";
import type { VideoStageFailure, VideoStageHandle, VideoStagePosition } from "@/player/video/VideoStage";
import type { VideoSubtitle } from "@/player/video/videoSubtitles";
import { prepareVideoPlayback } from "@/player/videoPlaybackModel";

import { recordItemActions } from "./recordItemActions";
import { RecordProgressTracker, resumePosition } from "./recordProgress";
import { baseName, parentPath } from "./recordsModel";

// How far from the paused moment the sound's first reported time may be.
const SOUND_START_TOLERANCE_SECONDS = 2;

type Source = { mode: PlaybackMode; playback: VideoPlaybackInfo | null };

type RecordMediaPlayerProps = {
  asset: RecordAsset;
  subtitle?: RecordAsset;
  /** Null until the video's place in the folder is known. */
  index: number | null;
  total: number;
  previousId: number | null;
  nextId: number | null;
  /** The folder's videos, where the open one is among them. */
  playlist?: VideoPlaylist;
  /** Progress the folder already read for this video, if any. */
  knownProgress?: RecordProgress;
  canSaveProgress: boolean;
  favorite: boolean;
  onStep: (id: number) => void;
  /** Plays the video's sound in the global player from `position`; the player closes. */
  onListen: (position: number) => void;
  /** Plays the video's sound in the global player from `position` while the page is hidden; the player stays. */
  onBackgroundListen: (position: number) => void;
  /** Marks the video as a favorite or takes the mark away; absent for a viewer who may not. */
  onFavorite?: () => void;
  /** Shows the video's details, its whole name among them. */
  onInfo: () => void;
  /** Reviews deleting the video, which pauses; absent for a viewer who may not delete files. */
  onDelete?: () => void;
  onClose: () => void;
  onProgressSaved: (id: number, progress: RecordProgress) => void;
};

/**
 * The full-screen Record video player, in the layout it shares with the work
 * player. It continues from a saved position, plays what the server's
 * playback info chooses (the file itself, a remux, or a transcode), saves
 * progress while the video plays, and steps through the folder's videos. It enters fullscreen only from its controls, and keeps it from one
 * video to the next. Play as audio hands the video's sound to the global
 * player from the moment it reached; Details and Delete are behind More.
 */
export function RecordMediaPlayer(props: RecordMediaPlayerProps) {
  const { t } = useTranslation();
  const { asset, onClose } = props;
  return (
    <VideoPlayerFrame label={t("videoPlayback.playerLabel", { name: baseName(asset.name) })} onClose={onClose}>
      <RecordVideoView key={asset.id} {...props} />
    </VideoPlayerFrame>
  );
}

/** One video of the player, remounted per video so each starts with its own progress. */
function RecordVideoView({
  asset,
  subtitle,
  index,
  total,
  previousId,
  nextId,
  playlist,
  knownProgress,
  canSaveProgress,
  favorite,
  onStep,
  onListen,
  onBackgroundListen,
  onFavorite,
  onInfo,
  onDelete,
  onProgressSaved,
}: RecordMediaPlayerProps) {
  const { t } = useTranslation();
  const stage = useRef<VideoStageHandle | null>(null);
  const tracker = useRef<RecordProgressTracker | null>(null);
  // Where playback starts; null until the saved position is known.
  const [initialProgress] = useState(knownProgress);
  const [startAt, setStartAt] = useState<number | null>(
    initialProgress ? (resumePosition(initialProgress) ?? 0) : null,
  );
  const [error, setError] = useState<{ busy: boolean; cause?: unknown } | null>(null);
  const compatibility = useVideoCompatibility();
  const playbackMode = compatibility.mode;
  const [retryToken, setRetryToken] = useState(0);
  const [source, setSource] = useState<Source>({ mode: "auto", playback: null });
  const prepared = source.mode === playbackMode ? source.playback : null;
  // A failed source is detached until Retry prepares it again.
  const playback = error ? null : prepared;

  useEffect(() => {
    if (initialProgress) return;
    return startLoad((signal) => api.getRecordProgress(asset.id, signal), {
      onSuccess: (progress) => setStartAt(resumePosition(progress) ?? 0),
      onError: () => setStartAt(0),
    });
  }, [initialProgress, asset.id]);

  // Ask how the video plays while the saved position is read.
  useEffect(() => {
    return startLoad(
      (signal) =>
        prepareVideoPlayback(
          async () =>
            api.getRecordPlayback(
              asset.id,
              {
                capabilities: await videoPlaybackCapabilities(),
                forceTranscode: playbackMode === "compatible",
                forceDirect: playbackMode === "direct",
              },
              signal,
            ),
          signal,
        ),
      {
        onSuccess: (value) => setSource({ mode: playbackMode, playback: value }),
        onError: (reason) => {
          const status = reason && typeof reason === "object" && "status" in reason ? reason.status : null;
          setError({
            busy: status === 503 || status === 429,
            cause: isConnectionFailure(reason) ? reason : undefined,
          });
        },
      },
    );
  }, [asset.id, playbackMode, retryToken]);

  // A video takes over from the global audio player when it starts, and
  // pauses when that player starts again; the audio stays paused after the
  // player closes.
  const player = usePlayer();
  const pauseAudio = useStableCallback(() => {
    if (player.isPlaying) player.pause();
  });
  useEffect(() => {
    if (player.isPlaying) stage.current?.pause();
  }, [player.isPlaying]);

  // Where the system pauses a video in a hidden page, its sound continues in
  // the global player, unless the viewer turned that off. Back on the page,
  // the video takes over again from where the sound reached, and the global
  // player gets back the queue it had before, paused where it was.
  const principalID = useAuth().user?.id ?? null;
  const [backgroundPlayback, setBackgroundPlayback] = useVideoBackgroundPlayback(principalID);
  const [offersBackground] = useState(pausesHiddenVideo);
  const [handedOff, setHandedOff] = useState<{ from: number } | null>(null);
  const soundPositionRef = useRef(0);
  const queueBeforeRef = useRef<QueueSnapshot | null>(null);
  const continueInBackground = (position: number) => {
    if (!offersBackground || !backgroundPlayback) return;
    soundPositionRef.current = position;
    if (!handedOff) queueBeforeRef.current = player.queueSnapshot();
    setHandedOff({ from: position });
    onBackgroundListen(position);
  };
  const takeBack = useStableCallback(() => {
    if (document.visibilityState !== "visible") return;
    setHandedOff(null);
    const queueBefore = queueBeforeRef.current;
    queueBeforeRef.current = null;
    // The sound moved on to another file, or another queue replaced it.
    if (player.currentTrack?.record?.assetId !== asset.id) return;
    const playing = player.isPlaying;
    if (queueBefore) player.restoreQueue(queueBefore);
    else player.pause();
    stage.current?.seekTo(soundPositionRef.current);
    if (playing) stage.current?.play();
  });
  useEffect(() => {
    if (!handedOff) return;
    document.addEventListener("visibilitychange", takeBack);
    return () => document.removeEventListener("visibilitychange", takeBack);
  }, [handedOff, takeBack]);

  const save = useStableCallback((progress: RecordProgress) => {
    if (!canSaveProgress) return;
    void api
      .updateRecordProgress(asset.id, progress)
      .then((result) => {
        // A save the server did not store leaves the tile on the later one.
        if (result?.stored !== false) onProgressSaved(asset.id, progress);
      })
      .catch(() => {
        // Progress is best effort; playback continues without it.
      });
  });

  // Progress saves from where playback starts.
  useEffect(() => {
    if (startAt !== null) tracker.current = new RecordProgressTracker(save, startAt);
  }, [save, startAt]);

  // A file the browser cannot play, or a remux it cannot decode, is prepared again as a conversion.
  const failVideo = (failure: VideoStageFailure) => {
    if ((failure === "transcode" || failure === "direct") && compatibility.fallBack()) return;
    setError({ busy: failure === "busy" });
  };
  const trackVideo = ({ position, duration, moment }: VideoStagePosition) => {
    const current = tracker.current;
    if (!current) return;
    if (moment === "time") current.timeUpdate(position, duration);
    else if (moment === "pause") current.pause(position, duration);
    else if (moment === "ended") current.ended(duration);
    else if (moment === "leave") current.close(position, duration);
  };

  const sidecars = useMemo<VideoSubtitle[]>(
    () =>
      subtitle?.streamUrl ? [{ locationId: subtitle.id, title: baseName(subtitle.name), url: subtitle.streamUrl }] : [],
    [subtitle],
  );

  const listen = () => onListen(stage.current?.currentTime() ?? 0);

  const playing = startAt !== null;

  // Switching keeps the position and play state, as a failure recovery does.
  const changeCompatibility = (mode: PlaybackMode) => {
    if (mode === playbackMode) return;
    stage.current?.holdForNewSource();
    setError(null);
    compatibility.choose(mode);
  };

  const retry = () => {
    setError(null);
    setSource({ mode: playbackMode, playback: null });
    setRetryToken((value) => value + 1);
  };

  const actions: VideoPlayerAction[] = [
    { key: "listen", label: t("records.player.listen"), icon: <Headphones />, onSelect: listen },
  ];
  if (onFavorite) {
    actions.push({
      key: "favorite",
      label: t(favorite ? "records.favorite.remove" : "records.favorite.add"),
      icon: <Heart className={cn(favorite && "fill-current text-primary")} />,
      pressed: favorite,
      onSelect: onFavorite,
    });
  }

  return (
    <VideoPlayerView
      stage={stage}
      playable={playing && playback !== null}
      title={baseName(asset.name)}
      meta={parentPath(asset.relativePath ?? "")}
      index={index}
      total={total}
      actions={actions}
      more={{
        label: t("records.actions.more"),
        subject: { title: asset.name },
        items: recordItemActions(t, {
          onInfo,
          onDelete:
            onDelete &&
            (() => {
              stage.current?.pause();
              onDelete();
            }),
        }),
      }}
      playlist={playlist}
      resumedFrom={error ? null : startAt || null}
      onPrevious={previousId === null ? null : () => onStep(previousId)}
      onNext={nextId === null ? null : () => onStep(nextId)}
      playback={playing ? playback : null}
      start={playing ? { position: startAt, playing: true } : null}
      subtitles={sidecars}
      fallbackDuration={asset.durationSeconds ?? 0}
      aspectRatio={asset.width && asset.height ? asset.width / asset.height : undefined}
      poster={asset.thumbnailUrl}
      onFailure={failVideo}
      onPlay={pauseAudio}
      onPosition={trackVideo}
      onHiddenPause={continueInBackground}
      backgroundPlayback={
        offersBackground ? { enabled: backgroundPlayback, onChange: setBackgroundPlayback } : undefined
      }
      compatibility={{ ...compatibility, onChange: changeCompatibility }}
    >
      {handedOff && <SoundPosition key={handedOff.from} from={handedOff.from} into={soundPositionRef} />}
      <VideoPlayerStatus
        error={error ? t(error.busy ? "records.player.busy" : "records.player.unavailable") : null}
        cause={error?.cause}
        loading={!error && (!playing || playback === null)}
        onRetry={retry}
      />
    </VideoPlayerView>
  );
}

/**
 * Follows the global player's clock while it plays a video's sound, without
 * re-rendering the player. The sound starts where the video paused, so the
 * clock counts once it reaches that moment: until then it may still hold the
 * time of the track the player had before, or the sound never loaded, and
 * the video resumes where it paused.
 */
function SoundPosition({ from, into }: { from: number; into: RefObject<number> }) {
  const { currentTime } = usePlayerTime();
  const followingRef = useRef(false);
  useEffect(() => {
    if (!Number.isFinite(currentTime) || currentTime <= 0) return;
    if (!followingRef.current && Math.abs(currentTime - from) > SOUND_START_TOLERANCE_SECONDS) return;
    followingRef.current = true;
    into.current = currentTime;
  }, [currentTime, from, into]);
  return null;
}
