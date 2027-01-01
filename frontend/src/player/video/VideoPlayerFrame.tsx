import {
  createContext,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  type RefObject,
  use,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";

import { MediaOverlay } from "@/components/media-overlay";
import { useMediaQuery } from "@/hooks/useMediaQuery";
import { useStableCallback } from "@/hooks/useStableCallback";
import { NAVIGATION_EVENT } from "@/lib/browserHistory";

import { useVideoCollapseDrag } from "./useVideoCollapseDrag";
import { exitStageFullscreen, useStageFullscreen } from "./videoFullscreen";
import { videoLandscapeLock, watchVideoFullscreenOrientation } from "./videoFullscreenOrientation";

/** How long the player takes to slide off the screen. */
export const VIDEO_LEAVE_MS = 200;

type KeyHandler = (event: ReactKeyboardEvent<HTMLElement>) => void;

/** The shortcuts of the video on screen: one handler before the focused element and one after it. */
export type VideoPlayerKeys = { capture: KeyHandler; bubble: KeyHandler };

/** How the video on screen gives way: closing ends it, and collapsing leaves its sound in the Compact bar. */
export type VideoPlayerExits = { close: () => void; collapse: () => void };

type VideoPlayerFrameState = {
  /** The element that goes fullscreen, which the player's menus render into; null until it mounts. */
  root: HTMLDivElement | null;
  fullscreen: boolean;
  /** A phone held upright, outside fullscreen: the picture stands above the video's details. */
  stacked: boolean;
  keys: RefObject<VideoPlayerKeys | null>;
  exits: RefObject<VideoPlayerExits | null>;
  leaveFullscreen: () => void;
  close: () => void;
  collapse: () => void;
  /** Takes the player off the screen while the video in it still sounds, or brings it back. */
  setAway: (away: boolean) => void;
  /** Ends the player; the video on screen has already given way. */
  leave: () => void;
};

const VideoPlayerFrameContext = createContext<VideoPlayerFrameState | null>(null);

export function useVideoPlayerFrame() {
  const frame = use(VideoPlayerFrameContext);
  if (!frame) throw new Error("A video player renders inside VideoPlayerFrame.");
  return frame;
}

/**
 * The part of a full-screen video player that stays while it steps from one
 * video to the next: the media overlay, and the element that goes fullscreen,
 * so stepping keeps fullscreen, its landscape lock, and the page behind
 * covered. `children` is the player of one video, remounted per video (`key`).
 * A phone held upright can pull the player down, which collapses the video.
 */
export function VideoPlayerFrame({
  label,
  returned = false,
  onAwayChange,
  onClose,
  children,
}: {
  label: string;
  /** The video came back from the global player, over whichever page shows; going to another page closes it. */
  returned?: boolean;
  /** The player left the screen while its video still sounds, or came back to it. */
  onAwayChange?: (away: boolean) => void;
  onClose: () => void;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const [root, setRoot] = useState<HTMLDivElement | null>(null);
  const fullscreen = useStageFullscreen(root);
  const upright = useMediaQuery("(max-width: 1023px) and (orientation: portrait)");
  const stacked = upright && !fullscreen;
  const keys = useRef<VideoPlayerKeys | null>(null);
  const exits = useRef<VideoPlayerExits | null>(null);
  const [away, setAwayState] = useState(false);
  const setAway = useStableCallback((value: boolean) => {
    setAwayState(value);
    onAwayChange?.(value);
  });
  const leave = useStableCallback(onClose);
  const close = useStableCallback(() => (exits.current ? exits.current.close() : leave()));
  const collapse = useStableCallback(() => exits.current?.collapse());
  const drag = useVideoCollapseDrag(stacked && !away, collapse);

  useEffect(() => {
    if (away && root) exitStageFullscreen(root);
  }, [away, root]);

  useEffect(() => {
    if (!returned || away) return;
    window.addEventListener("popstate", close);
    window.addEventListener(NAVIGATION_EVENT, close);
    return () => {
      window.removeEventListener("popstate", close);
      window.removeEventListener(NAVIGATION_EVENT, close);
    };
  }, [away, close, returned]);

  useEffect(() => {
    const landscape = videoLandscapeLock();
    if (!root || !landscape) return;
    return watchVideoFullscreenOrientation(root, () => root.querySelector("video"), document, landscape);
  }, [root]);

  const frame = useMemo<VideoPlayerFrameState>(
    () => ({
      root,
      fullscreen,
      stacked,
      keys,
      exits,
      leaveFullscreen: () => {
        if (root) exitStageFullscreen(root);
      },
      close,
      collapse,
      setAway,
      leave,
    }),
    [close, collapse, fullscreen, leave, root, setAway, stacked],
  );

  return (
    <MediaOverlay label={label} onClose={close} away={away} offset={drag.offset} enter={returned ? "rise" : "fade"}>
      <div
        {...drag.handlers}
        ref={setRoot}
        role="group"
        aria-label={t("videoPlayback.player")}
        aria-keyshortcuts="Space K J L ArrowLeft ArrowRight F M Shift+< Shift+>"
        tabIndex={-1}
        onKeyDownCapture={(event) => keys.current?.capture(event)}
        onKeyDown={(event) => keys.current?.bubble(event)}
        className="relative flex min-h-0 flex-1 flex-col bg-black outline-none"
      >
        <VideoPlayerFrameContext value={frame}>{children}</VideoPlayerFrameContext>
      </div>
    </MediaOverlay>
  );
}
