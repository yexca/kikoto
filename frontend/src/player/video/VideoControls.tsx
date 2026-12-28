import {
  Airplay,
  Captions,
  Maximize,
  Minimize,
  PictureInPicture2,
  SkipBack,
  SkipForward,
  Volume2,
  VolumeX,
} from "lucide-react";
import {
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
  type RefObject,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";

import type { VideoPlaybackInfo } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { GlyphButton, PlayPauseGlyph, SeekBar, SeekIcon } from "@/player/mediaControls";
import type { RenderedSubtitleTrack } from "@/player/video/useVideoSubtitleTracks";
import { useVideoElementState } from "@/player/video/useVideoElementState";
import type { VideoCompatibilityControl } from "@/player/video/videoCompatibility";
import {
  CONTROLS_HIDE_MS,
  controlsStayVisible,
  cueLineAboveControls,
  formatVideoDuration,
  initialTapState,
  nextTap,
  seekVideoBy,
  seekVideoTo,
  showVideoSubtitle,
  TAP_STREAK_MS,
  tapZone,
  toggleVideoPlayback,
  videoDuration,
} from "@/player/video/videoControlsModel";
import { videoFullscreenMode } from "@/player/video/videoFullscreen";
import { VideoMenuButton, VideoMenuOptions } from "@/player/video/VideoMenu";
import { useVideoPlayerFrame } from "@/player/video/VideoPlayerFrame";
import { type VideoAudioTrackControl, VideoSettingsMenu } from "@/player/video/VideoSettingsMenu";

type VideoControlsProps = {
  videoRef: RefObject<HTMLVideoElement | null>;
  stageRef: RefObject<HTMLDivElement | null>;
  /** Whether there is something to control: without it only the header and the steps show, and stay. */
  playable: boolean;
  /** Fades with the controls over the top of the picture. */
  header: ReactNode;
  /** Previous and next, for a video in a list; null at either end of it. */
  steps?: { onPrevious: (() => void) | null; onNext: (() => void) | null };
  /** A line at the bottom, which stays while the controls fade. */
  notice?: ReactNode;
  /** The playback info's duration, shown until the element reports its own. */
  fallbackDuration: number;
  /** The video has a source to play. */
  hasSource: boolean;
  subtitles: RenderedSubtitleTrack[];
  seekSteps: { backward: number; forward: number };
  /** The background playback switch; absent where the player cannot continue the sound. */
  backgroundPlayback?: { enabled: boolean; onChange: (enabled: boolean) => void };
  audioTrack?: VideoAudioTrackControl;
  /** The compatibility playback choice and the source it chose; absent where the server cannot convert the video. */
  compatibility?: VideoCompatibilityControl & { playback: VideoPlaybackInfo };
  onToggleFullscreen: () => void;
  onRateChange: (rate: number) => void;
};

type Menu = "subtitles" | "settings";
type SeekHint = { zone: "back" | "forward"; total: number };

const trackSelector = "track[data-subtitle-key]";
// The button of a menu or panel that is open, the header's and the details' among them.
const openMenuSelector = '[aria-haspopup][aria-expanded="true"]';
const interactive = "pointer-events-none group-data-[visible]/controls:pointer-events-auto";

function isFocusVisible(target: EventTarget) {
  try {
    return target instanceof Element && target.matches(":focus-visible");
  } catch {
    return false;
  }
}

type WebKitVideo = HTMLVideoElement & { webkitShowPlaybackTargetPicker?: () => void };
type VTTCueLike = TextTrackCue & { line: number | "auto"; snapToLines: boolean };

/**
 * The on-screen controls over the video: the player's header at the top,
 * where the layout has it there; back, play, and forward in the middle, with
 * previous and next around them; and the seek bar, time, subtitle and
 * settings menus, mute, picture in picture, AirPlay, and fullscreen along the
 * bottom. A touch tap shows or hides them, and a double tap on either side
 * seeks; a mouse click plays or pauses, and a double click toggles fullscreen.
 * While the video plays they fade out a few seconds after the last
 * interaction, unless a menu of the player is open.
 */
export function VideoControls({
  videoRef,
  stageRef,
  playable,
  header,
  steps,
  notice,
  fallbackDuration,
  hasSource,
  subtitles,
  seekSteps,
  backgroundPlayback,
  audioTrack,
  compatibility,
  onToggleFullscreen,
  onRateChange,
}: VideoControlsProps) {
  const { t } = useTranslation();
  const { root, fullscreen } = useVideoPlayerFrame();
  const state = useVideoElementState(videoRef);
  const [shown, setShown] = useState(true);
  const [menu, setMenu] = useState<Menu | null>(null);
  const [keyboardFocus, setKeyboardFocus] = useState(false);
  const [hovering, setHovering] = useState(false);
  const [seekHint, setSeekHint] = useState<SeekHint | null>(null);
  const [fullscreenAvailable, setFullscreenAvailable] = useState(false);
  const [pictureInPictureAvailable, setPictureInPictureAvailable] = useState(false);
  const hideTimerRef = useRef<number | undefined>(undefined);
  const tapRef = useRef(initialTapState);
  const pointerRef = useRef<{ type: string; menuOpen: boolean } | null>(null);
  const pressClosesMenuRef = useRef(false);
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const noticeRef = useRef<HTMLDivElement | null>(null);
  const noticed = Boolean(notice);
  const movedCuesRef = useRef(new WeakSet<TextTrackCue>());

  const playing = !state.paused;
  const busy = playing && (state.waiting || !state.ready);
  const pinned = controlsStayVisible({ playing, busy, menuOpen: menu !== null, keyboardFocus, hovering });
  const visible = !playable || shown || pinned;
  const duration = videoDuration(state.duration, fallbackDuration);
  const canSeek = hasSource && state.ready;

  const reveal = useCallback(() => {
    setShown(true);
    const hideLater = () => {
      window.clearTimeout(hideTimerRef.current);
      hideTimerRef.current = window.setTimeout(() => {
        if (stageRef.current?.querySelector(openMenuSelector)) hideLater();
        else setShown(false);
      }, CONTROLS_HIDE_MS);
    };
    hideLater();
  }, [stageRef]);
  const conceal = useCallback(() => {
    window.clearTimeout(hideTimerRef.current);
    setShown(false);
  }, []);

  useEffect(() => () => window.clearTimeout(hideTimerRef.current), []);

  // The hide timer starts over whenever nothing holds the controls on screen any more.
  useEffect(() => {
    if (!pinned) reveal();
  }, [pinned, reveal]);

  useEffect(() => {
    const stage = stageRef.current;
    const video = videoRef.current;
    if (!root || !stage || !video) return;
    setFullscreenAvailable(videoFullscreenMode(root, video) !== null);
    setPictureInPictureAvailable(
      document.pictureInPictureEnabled === true &&
        typeof video.requestPictureInPicture === "function" &&
        !video.disablePictureInPicture,
    );
    const handlePointerMove = (event: PointerEvent) => {
      if (event.pointerType === "mouse") reveal();
    };
    const handlePointerLeave = (event: PointerEvent) => {
      if (event.pointerType === "mouse") setHovering(false);
    };
    // A press outside an open menu closes it before the picture sees the press, which then does nothing else.
    const handlePress = () => {
      pressClosesMenuRef.current = root.querySelector(openMenuSelector) !== null;
    };
    stage.addEventListener("pointermove", handlePointerMove);
    stage.addEventListener("pointerleave", handlePointerLeave);
    root.addEventListener("keydown", reveal);
    window.addEventListener("pointerdown", handlePress, true);
    return () => {
      stage.removeEventListener("pointermove", handlePointerMove);
      stage.removeEventListener("pointerleave", handlePointerLeave);
      root.removeEventListener("keydown", reveal);
      window.removeEventListener("pointerdown", handlePress, true);
    };
  }, [reveal, root, stageRef, videoRef]);

  useEffect(() => {
    if (!seekHint) return;
    const timer = window.setTimeout(() => setSeekHint(null), TAP_STREAK_MS);
    return () => window.clearTimeout(timer);
  }, [seekHint]);

  // Automatically placed subtitles move up above the bottom bar and the notice while they show.
  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const moved = movedCuesRef.current;
    const place = () => {
      const picture = video.getBoundingClientRect();
      const covering = noticeRef.current ?? (visible ? bottomRef.current : null);
      const line = covering
        ? cueLineAboveControls(picture, picture.bottom - covering.getBoundingClientRect().top)
        : null;
      for (const track of Array.from(video.textTracks)) {
        if (track.mode !== "showing") continue;
        for (const cue of Array.from(track.activeCues ?? []) as VTTCueLike[]) {
          // Cues the subtitle file positions itself stay where it put them.
          if (!("line" in cue) || (!moved.has(cue) && cue.line !== "auto")) continue;
          if (line === null) moved.delete(cue);
          else moved.add(cue);
          const next = line ?? "auto";
          if (cue.line === next && cue.snapToLines) continue;
          cue.snapToLines = true;
          cue.line = next;
          // A paused video does not redraw a changed cue that is already showing until it is added again.
          track.removeCue(cue);
          track.addCue(cue);
        }
      }
    };
    place();
    // A track element's cuechange does not bubble, so the video listens in the capture phase.
    video.addEventListener("cuechange", place, true);
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(place);
    observer?.observe(video);
    if (bottomRef.current) observer?.observe(bottomRef.current);
    if (noticeRef.current) observer?.observe(noticeRef.current);
    return () => {
      video.removeEventListener("cuechange", place, true);
      observer?.disconnect();
    };
  }, [noticed, playable, videoRef, visible]);

  const seekBy = (seconds: number) => {
    const video = videoRef.current;
    if (video && canSeek) seekVideoBy(video, seconds, fallbackDuration);
  };

  const handleSurfacePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    pointerRef.current = { type: event.pointerType, menuOpen: pressClosesMenuRef.current };
  };

  const handleSurfacePointerUp = (event: ReactPointerEvent<HTMLDivElement>) => {
    const down = pointerRef.current;
    if (!down || down.menuOpen || event.pointerType === "mouse") return;
    const rect = event.currentTarget.getBoundingClientRect();
    const result = nextTap(
      tapRef.current,
      { at: event.timeStamp, zone: tapZone(event.clientX - rect.left, rect.width), controlsVisible: visible },
      seekSteps,
    );
    tapRef.current = result.state;
    const action = result.action;
    if (action.kind === "toggle") {
      if (visible) conceal();
      else reveal();
      return;
    }
    if (action.visible === true) reveal();
    else if (action.visible === false) conceal();
    if (action.kind === "seek") {
      seekBy(action.seconds);
      setSeekHint({ zone: action.zone, total: action.total });
    }
  };

  const mouseGesture = () => pointerRef.current?.type === "mouse" && !pointerRef.current.menuOpen;

  const shownSubtitle = subtitles.find((track) => track.key === state.subtitleKey) ?? null;
  const chooseSubtitle = (key: string | null) => {
    const video = videoRef.current;
    if (video) showVideoSubtitle(video.querySelectorAll<HTMLTrackElement>(trackSelector), key);
  };

  const hoverHandlers = {
    onPointerEnter: (event: ReactPointerEvent) => event.pointerType === "mouse" && setHovering(true),
    onPointerLeave: (event: ReactPointerEvent) => event.pointerType === "mouse" && setHovering(false),
  };
  const stepButton = (label: string, icon: ReactNode, onStep: (() => void) | null) => (
    <GlyphButton
      className="h-11 w-11 bg-scrim/30"
      aria-label={label}
      title={label}
      disabled={!onStep}
      onClick={() => onStep?.()}
    >
      {icon}
    </GlyphButton>
  );

  return (
    <>
      {/* The gesture surface lies under the controls, so a press on a control never reaches it. */}
      {playable && (
        <div
          className="absolute inset-0 touch-manipulation select-none"
          aria-hidden="true"
          onPointerDown={handleSurfacePointerDown}
          onPointerUp={handleSurfacePointerUp}
          onClick={() => {
            const video = videoRef.current;
            if (video && hasSource && mouseGesture()) toggleVideoPlayback(video);
          }}
          onDoubleClick={() => {
            if (mouseGesture()) onToggleFullscreen();
          }}
        />
      )}
      {seekHint && (
        <div
          className={cn(
            "pointer-events-none absolute inset-y-0 flex w-1/3 items-center justify-center",
            seekHint.zone === "back" ? "left-0" : "right-0",
          )}
          role="status"
        >
          <span className="rounded-full bg-scrim/60 px-3 py-1.5 text-sm font-medium tabular-nums text-foreground">
            {seekHint.zone === "back"
              ? t("videoPlayback.seekBackHint", { seconds: -seekHint.total })
              : t("videoPlayback.seekForwardHint", { seconds: seekHint.total })}
          </span>
        </div>
      )}
      <div
        data-visible={visible || undefined}
        className="group/controls pointer-events-none absolute inset-0 flex flex-col opacity-0 transition-opacity duration-200 data-[visible]:opacity-100 motion-reduce:transition-none"
        onFocus={(event) => {
          reveal();
          setKeyboardFocus(isFocusVisible(event.target));
        }}
        onBlur={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setKeyboardFocus(false);
        }}
      >
        <div
          className={cn(
            "absolute inset-x-0 top-0 bg-gradient-to-b to-transparent",
            header ? "h-28 from-scrim/80 via-scrim/40" : "h-16 from-scrim/50",
          )}
        />
        {playable && (
          <div className="absolute inset-x-0 bottom-0 h-28 bg-gradient-to-t from-scrim/80 via-scrim/40 to-transparent" />
        )}
        {header && (
          <div className={cn("relative", interactive)} {...hoverHandlers}>
            {header}
          </div>
        )}
        {/* The middle keeps clear of the bars, so a short frame never stacks them. */}
        <div className="relative flex min-h-0 flex-1 items-center justify-center">
          <div
            className={cn(
              "flex items-center",
              playable ? "gap-3 @lg/video:gap-6 @3xl/video:gap-9" : "pointer-events-none w-full justify-between px-3",
              playable && interactive,
            )}
            {...hoverHandlers}
          >
            {steps && (
              <div className={interactive}>
                {stepButton(t("videoPlayback.previousVideo"), <SkipBack className="h-5 w-5" />, steps.onPrevious)}
              </div>
            )}
            {playable && (
              <>
                <GlyphButton
                  className="h-11 w-11 bg-scrim/30 @lg/video:h-12 @lg/video:w-12"
                  aria-label={t("player.backward", { seconds: seekSteps.backward })}
                  disabled={!canSeek}
                  onClick={() => seekBy(-seekSteps.backward)}
                >
                  <SeekIcon direction="back" seconds={seekSteps.backward} />
                </GlyphButton>
                <GlyphButton
                  className="h-14 w-14 bg-scrim/40 @lg/video:h-16 @lg/video:w-16"
                  aria-label={playing ? t("player.pause") : t("player.play")}
                  disabled={!hasSource}
                  onClick={() => {
                    const video = videoRef.current;
                    if (video) toggleVideoPlayback(video);
                  }}
                >
                  <PlayPauseGlyph playing={playing} buffering={busy} className="h-7 w-7 @lg/video:h-8 @lg/video:w-8" />
                </GlyphButton>
                <GlyphButton
                  className="h-11 w-11 bg-scrim/30 @lg/video:h-12 @lg/video:w-12"
                  aria-label={t("player.forward", { seconds: seekSteps.forward })}
                  disabled={!canSeek}
                  onClick={() => seekBy(seekSteps.forward)}
                >
                  <SeekIcon direction="forward" seconds={seekSteps.forward} />
                </GlyphButton>
              </>
            )}
            {steps && (
              <div className={interactive}>
                {stepButton(t("videoPlayback.nextVideo"), <SkipForward className="h-5 w-5" />, steps.onNext)}
              </div>
            )}
          </div>
        </div>
        {playable && (
          <div
            ref={bottomRef}
            className={cn(
              "relative px-3 pb-1",
              // Outside fullscreen the overlay keeps clear of the screen's cutouts itself.
              fullscreen &&
                "pb-[max(0.25rem,var(--safe-area-bottom))] pl-[max(0.75rem,var(--safe-area-left))] pr-[max(0.75rem,var(--safe-area-right))]",
            )}
          >
            <div className={interactive} {...hoverHandlers}>
              <SeekBar
                currentTime={state.currentTime}
                duration={duration}
                buffered={state.buffered}
                disabled={!canSeek}
                onSeek={(seconds) => {
                  const video = videoRef.current;
                  if (video && canSeek) seekVideoTo(video, seconds, fallbackDuration);
                }}
              />
              <div className="flex items-center gap-0.5">
                <span className="min-w-0 truncate px-1 text-xs tabular-nums text-foreground">
                  {formatVideoDuration(state.currentTime)} / {formatVideoDuration(duration)}
                </span>
                <div className="ml-auto flex shrink-0 items-center gap-0.5">
                  {subtitles.length > 0 && (
                    <VideoMenuButton
                      label={t("videoPlayback.subtitles")}
                      trigger={<Captions className={cn("h-5 w-5", !shownSubtitle && "opacity-60")} />}
                      selected={shownSubtitle !== null}
                      open={menu === "subtitles"}
                      onOpenChange={(open) => setMenu(open ? "subtitles" : null)}
                      container={root}
                    >
                      {(close) => (
                        <VideoMenuOptions
                          options={[
                            { key: "", label: t("videoPlayback.subtitlesOff"), checked: shownSubtitle === null },
                            ...subtitles.map((track) => ({
                              key: track.key,
                              label: track.label,
                              checked: track.key === shownSubtitle?.key,
                              loading: track.status === "loading",
                              hint:
                                track.status === "loading"
                                  ? t("videoPlayback.subtitleLoading")
                                  : track.status === "failed"
                                    ? t("videoPlayback.subtitleFailed")
                                    : undefined,
                            })),
                          ]}
                          onSelect={(key) => {
                            chooseSubtitle(key || null);
                            close();
                          }}
                        />
                      )}
                    </VideoMenuButton>
                  )}
                  <VideoSettingsMenu
                    rate={state.rate}
                    onRateChange={onRateChange}
                    audioTrack={audioTrack}
                    compatibility={compatibility}
                    backgroundPlayback={backgroundPlayback}
                    open={menu === "settings"}
                    onOpenChange={(open) => setMenu(open ? "settings" : null)}
                    container={root}
                  />
                  <GlyphButton
                    className="h-10 w-10"
                    aria-label={state.muted ? t("videoPlayback.unmute") : t("videoPlayback.mute")}
                    onClick={() => {
                      const video = videoRef.current;
                      if (video) video.muted = !video.muted;
                    }}
                  >
                    {state.muted ? <VolumeX className="h-5 w-5" /> : <Volume2 className="h-5 w-5" />}
                  </GlyphButton>
                  {pictureInPictureAvailable && (
                    <GlyphButton
                      className="hidden h-10 w-10 @md/video:inline-flex"
                      aria-label={
                        state.pictureInPicture
                          ? t("videoPlayback.exitPictureInPicture")
                          : t("videoPlayback.pictureInPicture")
                      }
                      selected={state.pictureInPicture}
                      disabled={!canSeek}
                      onClick={() => {
                        const video = videoRef.current;
                        if (!video) return;
                        if (document.pictureInPictureElement === video) {
                          void document.exitPictureInPicture().catch(() => undefined);
                        } else {
                          void video.requestPictureInPicture().catch(() => undefined);
                        }
                      }}
                    >
                      <PictureInPicture2 className="h-5 w-5" />
                    </GlyphButton>
                  )}
                  {state.airPlayAvailable && (
                    <GlyphButton
                      className="hidden h-10 w-10 @md/video:inline-flex"
                      aria-label={t("videoPlayback.airPlay")}
                      onClick={() => (videoRef.current as WebKitVideo | null)?.webkitShowPlaybackTargetPicker?.()}
                    >
                      <Airplay className="h-5 w-5" />
                    </GlyphButton>
                  )}
                  {fullscreenAvailable && (
                    <GlyphButton
                      className="h-10 w-10"
                      aria-label={fullscreen ? t("videoPlayback.exitFullscreen") : t("videoPlayback.fullscreen")}
                      onClick={onToggleFullscreen}
                    >
                      {fullscreen ? <Minimize className="h-5 w-5" /> : <Maximize className="h-5 w-5" />}
                    </GlyphButton>
                  )}
                </div>
              </div>
            </div>
          </div>
        )}
      </div>
      {notice && (
        <div
          ref={noticeRef}
          className={cn(
            "pointer-events-none absolute inset-x-3 flex",
            fullscreen
              ? "bottom-[calc(4.75rem+var(--safe-area-bottom))] left-[max(0.75rem,var(--safe-area-left))]"
              : "bottom-[4.75rem]",
            // Without the bar under it, the line rests at the foot of the picture.
            !(visible && playable) && "translate-y-14",
          )}
        >
          <div className="pointer-events-auto max-w-full">{notice}</div>
        </div>
      )}
    </>
  );
}
