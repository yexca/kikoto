import {
  type CSSProperties,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  type Ref,
  useCallback,
  useEffect,
  useImperativeHandle,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { useStableCallback } from "@/hooks/useStableCallback";
import { assetURL, type VideoEmbeddedSubtitle, type VideoPlaybackInfo } from "@/lib/api";
import {
  carriesMediaTicket,
  mayRenewRefusedTicket,
  renewRefusedMediaTicket,
  type MediaTicketRenewal,
} from "@/lib/mediaTicket";
import { cn } from "@/lib/tailwindClassNames";
import { attachPlaybackSource, type PlaybackSourceFailure } from "@/player/attachPlaybackSource";
import { usePlaybackSeekPreferences } from "@/player/mediaControls";
import { retriesRemuxAsTranscode } from "@/player/videoPlaybackModel";

import { videoCollapseZone } from "./useVideoCollapseDrag";
import { useVideoSubtitleTracks } from "./useVideoSubtitleTracks";
import { pausedByHiddenPage } from "./videoBackgroundPlayback";
import type { VideoCompatibilityControl } from "./videoCompatibility";
import { VideoControls } from "./VideoControls";
import { formatVideoDuration } from "./videoControlsModel";
import { toggleVideoFullscreen } from "./videoFullscreen";
import { useVideoPlayerFrame } from "./VideoPlayerFrame";
import type { VideoAudioTrackControl } from "./VideoSettingsMenu";
import { handleVideoStageKeyDown } from "./videoShortcuts";
import type { VideoSubtitle } from "./videoSubtitles";

/** Where a source starts, and whether it plays once it can. */
export type VideoStageStart = { position: number; playing: boolean };

/**
 * Why the stage's source stopped. `direct` is an original file the browser
 * could not play and `transcode` a remux its decoder rejected; the caller may
 * prepare either again as a conversion. `restoreFailed` is a start position
 * the new source refused. The others are those of `attachPlaybackSource`.
 */
export type VideoStageFailure = PlaybackSourceFailure | "direct" | "restoreFailed";

/**
 * A position the stage reports for the caller's resume store. `leave` is the
 * page hiding or the stage closing; it carries the last settled position when
 * the source is between loads.
 */
export type VideoStagePosition = {
  position: number;
  duration: number | undefined;
  moment: "time" | "seeked" | "pause" | "ended" | "leave";
};

export type VideoStageHandle = {
  /** The stage's shortcuts, for the player around it: one handler before the focused element and one after it. */
  handleKeyDownCapture: (event: ReactKeyboardEvent<HTMLElement>) => void;
  handleKeyDown: (event: ReactKeyboardEvent<HTMLElement>) => void;
  /** Pauses, also for a source that is still loading. */
  pause: () => void;
  /** Plays, also for a source that is still loading; a refused autoplay leaves it paused. */
  play: () => void;
  /** Keeps the position and play state for the next source, and ignores the pause the change causes. */
  holdForNewSource: () => void;
  /** Moves to a position; before a source loads, it becomes where that source starts. */
  seekTo: (position: number) => void;
  /** Where playback stands, or the position the next source starts at. */
  currentTime: () => number;
  /**
   * `playing` also holds while a source loads, `muted` for a volume of zero,
   * and `sounding` only while the video can be heard.
   */
  sound: () => { playing: boolean; muted: boolean; sounding: boolean };
};

// A stable empty list, so the subtitle tracks do not treat each render as new playback info.
const noEmbeddedSubtitles: VideoEmbeddedSubtitle[] = [];
const rateNoticeMilliseconds = 1500;
const defaultAspectRatio = 16 / 9;

export type VideoStageProps = {
  ref?: Ref<VideoStageHandle>;
  /** The source to play, or null while it is prepared or after it failed. */
  playback: VideoPlaybackInfo | null;
  /** Where the first source starts; read when it attaches. */
  start?: VideoStageStart | null;
  /** Sidecar subtitle files; keep the list stable between renders. */
  subtitles: VideoSubtitle[];
  fallbackDuration: number;
  /** The picture's width over its height where the caller knows it; the video corrects it once its size is read. */
  aspectRatio?: number;
  poster?: string;
  /** Whether there is something to control: without it only the header and the steps show. */
  playable: boolean;
  /** Lies over the top of the picture and fades with the controls; null where the layout has it elsewhere. */
  header: ReactNode;
  /** Previous and next beside the play button, for a video in a list; null at either end of it. */
  steps?: { onPrevious: (() => void) | null; onNext: (() => void) | null };
  /** A line at the bottom of the picture, above the controls there while they show. */
  notice?: ReactNode;
  onFailure: (failure: VideoStageFailure) => void;
  onPlay?: () => void;
  onPlaying?: () => void;
  onPosition?: (report: VideoStagePosition) => void;
  /**
   * The system paused the playing video because the page was hidden, as a
   * phone does when its screen turns off; `position` is where it stopped.
   */
  onHiddenPause?: (position: number) => void;
  /** The background playback switch in Settings; absent where the caller cannot continue the sound. */
  backgroundPlayback?: { enabled: boolean; onChange: (enabled: boolean) => void };
  /** The audio track choice in Settings; absent for a video with one track. */
  audioTrack?: VideoAudioTrackControl;
  /** The compatibility playback choice in Settings; absent where the server cannot convert the video. */
  compatibility?: VideoCompatibilityControl;
  /** Shown over the video, under its header and controls. */
  children?: ReactNode;
};

function finiteDuration(value: number) {
  return Number.isFinite(value) && value > 0 ? value : undefined;
}

/** A position the viewer reached: the source has loaded and holds no pending start. */
function settledPosition(video: HTMLVideoElement, changingSource: boolean, pending: VideoStageStart | null) {
  if (changingSource || pending || video.readyState === 0) return null;
  return Number.isFinite(video.currentTime) ? video.currentTime : null;
}

/**
 * The video stage of the work and Record video players: the element, its
 * controls, shortcuts, subtitle menu, playback rate, and fullscreen, and the
 * source that playback info chose. A failed or changed source starts the next
 * one where the last stopped, in the same play state. The stage fills the
 * space its player has, or on a phone held upright takes the picture's own
 * shape up to a share of the screen. The element is as large as the picture it
 * shows, so the browser's subtitles stay on the picture. Remount it per file
 * (`key`).
 */
export function VideoStage({
  ref,
  playback,
  start = null,
  subtitles,
  fallbackDuration,
  aspectRatio = defaultAspectRatio,
  poster,
  playable,
  header,
  steps,
  notice,
  onFailure,
  onPlay,
  onPlaying,
  onPosition,
  onHiddenPause,
  backgroundPlayback,
  audioTrack,
  compatibility,
  children,
}: VideoStageProps) {
  const { t } = useTranslation();
  const { root, stacked } = useVideoPlayerFrame();
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const [shownRatio, setShownRatio] = useState(aspectRatio);
  const seekPreferences = usePlaybackSeekPreferences(useAuth().user?.id ?? null);
  const [rateNotice, setRateNotice] = useState<number | null>(null);
  const subtitleTracks = useVideoSubtitleTracks(
    videoRef,
    subtitles,
    playback ? (playback.subtitles ?? noEmbeddedSubtitles) : null,
  );
  const fail = useStableCallback(onFailure);
  const report = useStableCallback((value: VideoStagePosition) => onPosition?.(value));

  const firstStart = useStableCallback(() => start);
  // Whether a source has attached, and where a seek before that moves the first start.
  const startedRef = useRef(false);
  const seekBeforeStartRef = useRef<number | null>(null);
  // Where the next source starts and whether it plays; null once a source applied it.
  const pendingRef = useRef<VideoStageStart | null>(null);
  const wantsPlaybackRef = useRef(false);
  // Set while a source loads or reloads, so its pauses and positions are not the viewer's.
  const changingSourceRef = useRef(false);
  const hlsJsRef = useRef(false);
  const generationRef = useRef(0);
  const lastPositionRef = useRef<number | null>(null);
  // When the page hid, until it shows again; a pause soon after it is the system's.
  const hiddenAtRef = useRef<number | null>(null);
  const hiddenPause = useStableCallback((position: number) => onHiddenPause?.(position));
  // The URL the element loads, and the source whose media ticket was last
  // renewed after it failed; a new attempt attaches the same source again.
  const attachedURLRef = useRef("");
  const ticketRenewalRef = useRef<MediaTicketRenewal | null>(null);
  const [sourceAttempt, setSourceAttempt] = useState(0);

  // A source whose media ticket the server refused, after a restart or an
  // expiry, attaches again with a new ticket where it stopped; any other
  // failure, or one straight after a renewal, reaches the caller.
  const failSource = useStableCallback((failure: VideoStageFailure) => {
    const source = playback;
    const url = attachedURLRef.current;
    if (
      !source ||
      !mayRenewRefusedTicket(ticketRenewalRef.current, source) ||
      (failure !== "direct" && failure !== "playFailed") ||
      !carriesMediaTicket(url)
    ) {
      fail(failure);
      return;
    }
    ticketRenewalRef.current = { source, at: Date.now() };
    const generation = generationRef.current;
    void renewRefusedMediaTicket(url).then((renewed) => {
      if (generation !== generationRef.current) return;
      if (renewed) setSourceAttempt((value) => value + 1);
      else fail(failure);
    });
  });

  const displayedDuration = playback?.durationSeconds || fallbackDuration;
  const durationOf = useStableCallback(
    (video: HTMLVideoElement) => finiteDuration(video.duration) ?? (displayedDuration || undefined),
  );

  const remember = useCallback(() => {
    const video = videoRef.current;
    if (!video || pendingRef.current) return;
    pendingRef.current = {
      position: Number.isFinite(video.currentTime) ? Math.max(0, video.currentTime) : 0,
      playing: wantsPlaybackRef.current,
    };
  }, []);

  const note = (video: HTMLVideoElement, moment: VideoStagePosition["moment"]) => {
    const position = settledPosition(video, changingSourceRef.current, pendingRef.current);
    if (position === null) return;
    lastPositionRef.current = position;
    report({ position, duration: durationOf(video), moment });
  };

  // Hiding the page or closing the stage reports where it stood. This effect is declared before the
  // source effect, so on close it runs while the element still has its source.
  useEffect(() => {
    const video = videoRef.current;
    const leave = () => {
      const position =
        (video && settledPosition(video, changingSourceRef.current, pendingRef.current)) ?? lastPositionRef.current;
      if (position === null) return;
      report({ position, duration: video ? durationOf(video) : undefined, moment: "leave" });
    };
    const handleVisibility = () => {
      if (document.visibilityState !== "hidden") {
        hiddenAtRef.current = null;
        return;
      }
      hiddenAtRef.current = performance.now();
      leave();
    };
    document.addEventListener("visibilitychange", handleVisibility);
    window.addEventListener("pagehide", leave);
    return () => {
      document.removeEventListener("visibilitychange", handleVisibility);
      window.removeEventListener("pagehide", leave);
      leave();
    };
  }, [durationOf, report]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || !playback?.url) return;
    const beginChange = () => {
      generationRef.current++;
      changingSourceRef.current = true;
      hlsJsRef.current = false;
    };
    beginChange();
    if (!startedRef.current) {
      startedRef.current = true;
      const first = firstStart();
      const position = seekBeforeStartRef.current ?? first?.position;
      pendingRef.current = position === undefined ? null : { position, playing: first?.playing ?? false };
      wantsPlaybackRef.current = first?.playing ?? false;
    }
    const { url, detach } = attachPlaybackSource(video, playback, {
      startPosition: pendingRef.current?.position,
      onHlsJs: () => {
        hlsJsRef.current = true;
      },
      onRecover: () => {
        remember();
        changingSourceRef.current = true;
      },
      onFailure: (failure) => {
        remember();
        failSource(failure);
      },
    });
    attachedURLRef.current = url;
    return () => {
      beginChange();
      detach();
    };
  }, [failSource, firstStart, playback, remember, sourceAttempt]);

  useEffect(() => {
    if (rateNotice === null) return;
    const timer = window.setTimeout(() => setRateNotice(null), rateNoticeMilliseconds);
    return () => window.clearTimeout(timer);
  }, [rateNotice]);

  const toggleFullscreen = () => {
    const video = videoRef.current;
    if (root && video) toggleVideoFullscreen(root, video);
  };
  const changeRate = (rate: number) => {
    const video = videoRef.current;
    if (!video) return;
    video.playbackRate = rate;
    setRateNotice(video.playbackRate);
  };
  const stageActions = { duration: displayedDuration, toggleFullscreen, changeRate };
  const handleKeyDownCapture = (event: ReactKeyboardEvent<HTMLElement>) =>
    handleVideoStageKeyDown(event, videoRef.current, stageActions, "capture");
  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) =>
    handleVideoStageKeyDown(event, videoRef.current, stageActions, "bubble");

  useImperativeHandle(ref, () => ({
    handleKeyDownCapture,
    handleKeyDown,
    pause: () => {
      wantsPlaybackRef.current = false;
      if (pendingRef.current) pendingRef.current.playing = false;
      videoRef.current?.pause();
    },
    play: () => {
      wantsPlaybackRef.current = true;
      if (pendingRef.current) {
        pendingRef.current.playing = true;
        return;
      }
      // Without a gesture the browser may refuse; the controls still start playback.
      void videoRef.current?.play().catch(() => undefined);
    },
    holdForNewSource: () => {
      remember();
      changingSourceRef.current = true;
      videoRef.current?.pause();
    },
    seekTo: (position) => {
      const video = videoRef.current;
      lastPositionRef.current = position;
      if (!startedRef.current) seekBeforeStartRef.current = position;
      else if (pendingRef.current) pendingRef.current.position = position;
      else if (video && video.readyState > 0) video.currentTime = position;
    },
    currentTime: () => {
      const video = videoRef.current;
      if (!startedRef.current) return seekBeforeStartRef.current ?? firstStart()?.position ?? 0;
      if (pendingRef.current) return pendingRef.current.position;
      return video && Number.isFinite(video.currentTime) ? video.currentTime : 0;
    },
    sound: () => {
      const video = videoRef.current;
      const muted = video !== null && (video.muted || video.volume === 0);
      return {
        playing: startedRef.current ? wantsPlaybackRef.current : (firstStart()?.playing ?? false),
        muted,
        sounding: video !== null && !muted && !video.paused && video.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA,
      };
    },
  }));

  return (
    <div
      ref={stageRef}
      {...(stacked && videoCollapseZone)}
      // The least height leaves room for the controls of a very wide picture.
      className={cn(
        "relative",
        stacked ? "max-h-[60dvh] min-h-52 w-full shrink-0 touch-pan-x touch-pinch-zoom" : "min-h-0 flex-1",
      )}
      style={stacked ? { aspectRatio: shownRatio } : undefined}
    >
      <div className="absolute inset-0 [container:video/size]" style={{ "--video-ratio": shownRatio } as CSSProperties}>
        <video
          ref={videoRef}
          playsInline
          preload="metadata"
          poster={poster ? assetURL(poster) : undefined}
          className="absolute inset-0 m-auto h-[min(100cqh,100cqw/var(--video-ratio))] w-[min(100cqw,100cqh*var(--video-ratio))] object-contain"
          aria-label={
            displayedDuration > 0
              ? t("videoPlayback.previewDuration", { duration: formatVideoDuration(displayedDuration) })
              : t("videoPlayback.preview")
          }
          onResize={(event) => {
            const { videoWidth, videoHeight } = event.currentTarget;
            if (videoWidth > 0 && videoHeight > 0) setShownRatio(videoWidth / videoHeight);
          }}
          onPlay={() => {
            wantsPlaybackRef.current = true;
            if (pendingRef.current) pendingRef.current.playing = true;
            onPlay?.();
          }}
          onPause={(event) => {
            const video = event.currentTarget;
            if (changingSourceRef.current || video.error) return;
            // The pause event may come before or after the page's own visibility event.
            const byTheSystem = pausedByHiddenPage({
              wantedPlayback: wantsPlaybackRef.current,
              ended: video.ended,
              hidden: document.visibilityState === "hidden",
              hiddenAt: hiddenAtRef.current,
              now: performance.now(),
            });
            wantsPlaybackRef.current = false;
            if (pendingRef.current) pendingRef.current.playing = false;
            // An ending reports itself.
            if (!video.ended) note(video, "pause");
            if (byTheSystem) hiddenPause(Number.isFinite(video.currentTime) ? video.currentTime : 0);
          }}
          onEnded={(event) => {
            wantsPlaybackRef.current = false;
            note(event.currentTarget, "ended");
          }}
          onTimeUpdate={(event) => note(event.currentTarget, "time")}
          onSeeked={(event) => note(event.currentTarget, "seeked")}
          onLoadedMetadata={(event) => {
            changingSourceRef.current = false;
            const pending = pendingRef.current;
            if (!pending) return;
            const video = event.currentTarget;
            // hls.js may already have started at an earlier pending position.
            if (pending.position > 0 || video.currentTime > 0) {
              const end = Number.isFinite(video.duration) ? video.duration : pending.position;
              try {
                video.currentTime = Math.min(pending.position, end);
              } catch {
                fail("restoreFailed");
                return;
              }
            }
            pendingRef.current = null;
            if (!pending.playing) return;
            const generation = generationRef.current;
            void video.play().catch((reason: unknown) => {
              if (generation !== generationRef.current) return;
              // Autoplay can be refused, and a newer load interrupts this one; the controls still start playback.
              if (
                reason instanceof DOMException &&
                (reason.name === "NotAllowedError" || reason.name === "AbortError")
              ) {
                return;
              }
              remember();
              failSource("playFailed");
            });
          }}
          onPlaying={onPlaying}
          onError={() => {
            if (!playback || (playback.delivery === "hls" && hlsJsRef.current)) return;
            remember();
            failSource(
              playback.delivery === "direct"
                ? "direct"
                : retriesRemuxAsTranscode(playback)
                  ? "transcode"
                  : "playFailed",
            );
          }}
        >
          {subtitleTracks.map((track) => (
            <track
              key={track.key}
              data-subtitle-key={track.key}
              kind="subtitles"
              src={track.src}
              srcLang={track.language}
              label={track.label}
            />
          ))}
        </video>
        {children && <div className="absolute inset-0 flex items-center justify-center">{children}</div>}
        <VideoControls
          videoRef={videoRef}
          stageRef={stageRef}
          playable={playable}
          header={header}
          steps={steps}
          notice={notice}
          fallbackDuration={displayedDuration}
          hasSource={Boolean(playback?.url)}
          subtitles={subtitleTracks}
          seekSteps={{
            backward: seekPreferences.seekBackwardSeconds,
            forward: seekPreferences.seekForwardSeconds,
          }}
          backgroundPlayback={backgroundPlayback}
          audioTrack={audioTrack}
          compatibility={compatibility && playback ? { ...compatibility, playback } : undefined}
          onToggleFullscreen={toggleFullscreen}
          onRateChange={changeRate}
        />
        <div
          className={cn(
            "pointer-events-none absolute right-3 flex flex-col items-end gap-2",
            stacked ? "top-3" : "top-16",
          )}
          role="status"
        >
          {rateNotice !== null && (
            <div className="rounded-md bg-background/80 px-2.5 py-1 text-sm tabular-nums text-foreground backdrop-blur">
              {t("videoPlayback.playbackRate", { rate: rateNotice })}
            </div>
          )}
          {compatibility?.notice && (
            <div className="rounded-md bg-background/80 px-2.5 py-1 text-sm text-foreground backdrop-blur">
              {t("videoPlayback.compatibilityNotice")}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
