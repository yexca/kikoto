import {
  lockNativeVideoFullscreenLandscape,
  supportsNativeVideoFullscreen,
  unlockNativeVideoFullscreenOrientation,
} from "@/lib/nativeVideoFullscreen";

/** Turns the screen to landscape and releases it again. */
export type LandscapeLock = {
  lock: () => Promise<void>;
  unlock: () => void;
};

type LockableOrientation = {
  lock?: (orientation: "landscape") => Promise<void>;
  unlock?: () => void;
};

/**
 * The landscape lock of this shell: the native one where the shell shows
 * WebView fullscreen itself, otherwise the Screen Orientation API, or null
 * where neither exists. Browsers without a lockable screen, such as desktop
 * browsers and iOS, reject the lock, which leaves the screen as it is.
 */
export function videoLandscapeLock(): LandscapeLock | null {
  if (supportsNativeVideoFullscreen()) {
    return {
      lock: lockNativeVideoFullscreenLandscape,
      unlock: () => void unlockNativeVideoFullscreenOrientation().catch(() => undefined),
    };
  }
  const orientation = (typeof screen === "undefined" ? undefined : screen.orientation) as
    LockableOrientation | undefined;
  const lock = orientation?.lock;
  if (!orientation || typeof lock !== "function") return null;
  return {
    lock: () => lock.call(orientation, "landscape"),
    unlock: () => {
      try {
        orientation.unlock?.();
      } catch {
        // A screen that was never locked has nothing to release.
      }
    },
  };
}

type FullscreenDocument = Pick<Document, "addEventListener" | "removeEventListener"> & {
  readonly fullscreenElement: Element | null;
};

type VideoSize = Pick<HTMLVideoElement, "videoWidth" | "videoHeight">;

/**
 * Locks the screen to landscape while the video in `player` is fullscreen and
 * wider than it is tall, whether the video controls, a shortcut, or the page
 * entered fullscreen, and releases it when fullscreen ends. A video whose size
 * is not known yet keeps the screen as it is until its metadata arrives, so
 * the screen stays still between two videos of one fullscreen session.
 * Returns the cleanup.
 */
export function watchVideoFullscreenOrientation(
  player: Pick<HTMLElement, "contains" | "addEventListener" | "removeEventListener">,
  findVideo: () => VideoSize | null,
  doc: FullscreenDocument,
  landscape: LandscapeLock,
) {
  let locked = false;
  const wantsLandscape = () => {
    const fullscreen = doc.fullscreenElement;
    // The player itself goes fullscreen, or in some browsers only the video inside it.
    if (!fullscreen || !player.contains(fullscreen)) return false;
    const video = findVideo();
    if (!video || !video.videoWidth) return locked;
    return video.videoWidth > video.videoHeight;
  };
  const update = () => {
    const wanted = wantsLandscape();
    if (wanted && !locked) {
      locked = true;
      landscape.lock().catch(() => {
        locked = false;
      });
    } else if (!wanted && locked) {
      locked = false;
      landscape.unlock();
    }
  };
  doc.addEventListener("fullscreenchange", update);
  // A video's resize event does not bubble, so the player listens in the capture phase.
  player.addEventListener("resize", update, true);
  return () => {
    doc.removeEventListener("fullscreenchange", update);
    player.removeEventListener("resize", update, true);
    if (locked) {
      locked = false;
      landscape.unlock();
    }
  };
}
