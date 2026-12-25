import { Headphones } from "lucide-react";
import { type KeyboardEvent as ReactKeyboardEvent, type RefObject, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { MediaOverlay } from "@/components/media-overlay";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { useStableCallback } from "@/hooks/useStableCallback";
import { api, type RecordAsset, type RecordProgress, type VideoPlaybackInfo } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { isConnectionFailure } from "@/lib/failure";
import { videoPlaybackCapabilities } from "@/player/mediaPlayback";
import { usePlayer, usePlayerTime, type PlaybackMode, type QueueSnapshot } from "@/player/PlayerProvider";
import { pausesHiddenVideo, useVideoBackgroundPlayback } from "@/player/video/videoBackgroundPlayback";
import { useVideoCompatibility } from "@/player/video/videoCompatibility";
import { VideoPlayerHeader } from "@/player/video/VideoPlayerHeader";
import { VideoPlayerStatus } from "@/player/video/VideoPlayerStatus";
import {
  VideoStage,
  type VideoStageFailure,
  type VideoStageHandle,
  type VideoStagePosition,
} from "@/player/video/VideoStage";
import type { VideoSubtitle } from "@/player/video/videoSubtitles";
import { prepareVideoPlayback } from "@/player/videoPlaybackModel";

import { RecordFavoriteButton } from "./RecordFavorite";
import { recordItemActions } from "./recordItemActions";
import { RecordProgressTracker, resumePosition } from "./recordProgress";
import { baseName } from "./recordsModel";

type Phase = { kind: "checking" } | { kind: "prompt"; position: number } | { kind: "playing"; startAt: number };

// How far from the paused moment the sound's first reported time may be.
const SOUND_START_TOLERANCE_SECONDS = 2;

type Source = { mode: PlaybackMode; playback: VideoPlaybackInfo | null };

/**
 * The full-screen Record video player. It asks whether to continue from a
 * saved position, plays what the server's playback info chooses (the file
 * itself, a remux, or a transcode) on the shared video stage, saves progress
 * while the video plays, and steps through the folder's videos. It enters
 * fullscreen only from its controls. The header plays the video's sound
 * as audio, which hands it to the global player from the moment it reached,
 * and keeps Details and Delete behind More. Remount it per video (`key`) so each starts
 * with its own progress.
 */
export function RecordMediaPlayer({
  asset,
  subtitle,
  index,
  total,
  previousId,
  nextId,
  knownProgress,
  autoResume,
  canSaveProgress,
  phone,
  favorite,
  onStep,
  onListen,
  onBackgroundListen,
  onFavorite,
  onInfo,
  onDelete,
  onClose,
  onProgressSaved,
}: {
  asset: RecordAsset;
  subtitle?: RecordAsset;
  /** Null until the video's place in the folder is known. */
  index: number | null;
  total: number;
  previousId: number | null;
  nextId: number | null;
  /** Progress the folder already read for this video, if any. */
  knownProgress?: RecordProgress;
  /** Continue from the saved position without asking, as the Continue watching list does. */
  autoResume: boolean;
  canSaveProgress: boolean;
  /** A phone layout, which leaves out the keyboard shortcut list. */
  phone: boolean;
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
}) {
  const { t } = useTranslation();
  const stage = useRef<VideoStageHandle | null>(null);
  const tracker = useRef<RecordProgressTracker | null>(null);
  const [phase, setPhase] = useState<Phase>({ kind: "checking" });
  const [error, setError] = useState<{ busy: boolean; cause?: unknown } | null>(null);
  const compatibility = useVideoCompatibility();
  const playbackMode = compatibility.mode;
  const [retryToken, setRetryToken] = useState(0);
  const [source, setSource] = useState<Source>({ mode: "auto", playback: null });
  const title = baseName(asset.name);
  const prepared = source.mode === playbackMode ? source.playback : null;
  // A failed source is detached until Retry prepares it again.
  const playback = error ? null : prepared;

  // Decide where playback starts: the saved position, after asking unless the
  // Continue watching list opened the player, or the beginning.
  const [initialProgress] = useState(knownProgress);
  const decide = useStableCallback((progress: RecordProgress | undefined) => {
    const position = resumePosition(progress);
    if (position === null) setPhase({ kind: "playing", startAt: 0 });
    else if (autoResume) setPhase({ kind: "playing", startAt: position });
    else setPhase({ kind: "prompt", position });
  });
  useEffect(() => {
    if (initialProgress) {
      decide(initialProgress);
      return;
    }
    return startLoad((signal) => api.getRecordProgress(asset.id, signal), {
      onSuccess: (progress) => decide(progress),
      onError: () => decide(undefined),
    });
  }, [decide, initialProgress, asset.id]);

  // Ask how the video plays while the start position is being chosen.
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
  const startAt = phase.kind === "playing" ? phase.startAt : null;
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

  // Listening continues from the moment the video reached, or from where it would start.
  const listen = () => {
    const position = stage.current?.currentTime();
    const fallback = phase.kind === "prompt" ? phase.position : (startAt ?? 0);
    onListen(position !== undefined && Number.isFinite(position) && position > 0 ? position : fallback);
  };

  const playing = phase.kind === "playing";
  const controls = playing && playback !== null;
  const loading = !error && (phase.kind === "checking" || (playing && playback === null));
  // The stage's shortcuts work anywhere in the player, except where a focused control keeps the key.
  const handleKeyDownCapture = controls
    ? (event: ReactKeyboardEvent<HTMLDivElement>) => stage.current?.handleKeyDownCapture(event)
    : undefined;
  const handleKeyDown = controls
    ? (event: ReactKeyboardEvent<HTMLDivElement>) => stage.current?.handleKeyDown(event)
    : undefined;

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

  return (
    <MediaOverlay
      label={t("videoPlayback.playerLabel", { name: title })}
      onClose={onClose}
      onKeyDownCapture={handleKeyDownCapture}
      onKeyDown={handleKeyDown}
    >
      <VideoPlayerHeader
        title={title}
        index={index}
        total={total}
        shortcuts={!phone}
        previous={{
          label: t("videoPlayback.previousVideo"),
          onStep: previousId === null ? null : () => onStep(previousId),
        }}
        next={{
          label: t("videoPlayback.nextVideo"),
          onStep: nextId === null ? null : () => onStep(nextId),
        }}
        onClose={onClose}
      >
        <Button
          variant="ghost"
          size="icon"
          className="h-11 w-11"
          aria-label={t("records.player.listen")}
          title={t("records.player.listen")}
          onClick={listen}
        >
          <Headphones className="h-5 w-5" />
        </Button>
        {/* A phone's header has room for the name only without this button; its menu has the action. */}
        {!phone && onFavorite && <RecordFavoriteButton favorite={favorite} onToggle={onFavorite} />}
        <ActionMenu
          sheet={phone}
          quiet
          label={t("records.actions.more")}
          buttonLabel={t("records.actions.more")}
          buttonLabelClassName="hidden"
          triggerClassName="h-11 w-11"
          align="end"
          subject={{ title: asset.name }}
          items={recordItemActions(t, {
            favorite,
            onFavorite: phone ? onFavorite : undefined,
            onInfo,
            onDelete:
              onDelete &&
              (() => {
                stage.current?.pause();
                onDelete();
              }),
          })}
        />
      </VideoPlayerHeader>
      {/* The stage fits both the width and the height, so the controls stay on screen. */}
      <VideoStage
        ref={stage}
        playback={playing ? playback : null}
        start={startAt === null ? null : { position: startAt, playing: true }}
        subtitles={sidecars}
        fallbackDuration={asset.durationSeconds ?? 0}
        poster={asset.thumbnailUrl}
        controls={controls}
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
          loading={loading}
          resumePosition={phase.kind === "prompt" ? phase.position : null}
          onRetry={retry}
          onResume={() => phase.kind === "prompt" && setPhase({ kind: "playing", startAt: phase.position })}
          onStartOver={() => setPhase({ kind: "playing", startAt: 0 })}
        />
      </VideoStage>
    </MediaOverlay>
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
