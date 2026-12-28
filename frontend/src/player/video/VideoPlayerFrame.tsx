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

import { exitStageFullscreen, useStageFullscreen } from "./videoFullscreen";
import { videoLandscapeLock, watchVideoFullscreenOrientation } from "./videoFullscreenOrientation";

type KeyHandler = (event: ReactKeyboardEvent<HTMLElement>) => void;

/** The shortcuts of the video on screen: one handler before the focused element and one after it. */
export type VideoPlayerKeys = { capture: KeyHandler; bubble: KeyHandler };

type VideoPlayerFrameState = {
  /** The element that goes fullscreen, which the player's menus render into; null until it mounts. */
  root: HTMLDivElement | null;
  fullscreen: boolean;
  /** A phone held upright, outside fullscreen: the picture stands above the video's details. */
  stacked: boolean;
  keys: RefObject<VideoPlayerKeys | null>;
  leaveFullscreen: () => void;
  onClose: () => void;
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
 */
export function VideoPlayerFrame({
  label,
  onClose,
  children,
}: {
  label: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const [root, setRoot] = useState<HTMLDivElement | null>(null);
  const fullscreen = useStageFullscreen(root);
  const upright = useMediaQuery("(max-width: 1023px) and (orientation: portrait)");
  const stacked = upright && !fullscreen;
  const keys = useRef<VideoPlayerKeys | null>(null);
  const close = useStableCallback(onClose);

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
      leaveFullscreen: () => {
        if (root) exitStageFullscreen(root);
      },
      onClose: close,
    }),
    [close, fullscreen, root, stacked],
  );

  return (
    <MediaOverlay label={label} onClose={close}>
      <div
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
