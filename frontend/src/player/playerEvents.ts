import type { DockMode } from "./playerTypes";

const SHOW_PLAYER_EVENT = "kikoto:show-player";
const RECALL_VIDEO_EVENT = "kikoto:recall-video";

/** How the global player shows itself on request. */
export type ShownPlayer = Exclude<DockMode, "mini">;

/** Shows the global player as its Compact bar or in full, such as when a video hands its sound to it. */
export function showPlayer(mode: ShownPlayer) {
  window.dispatchEvent(new CustomEvent<ShownPlayer>(SHOW_PLAYER_EVENT, { detail: mode }));
}

export function onShowPlayer(show: (mode: ShownPlayer) => void) {
  const handle = (event: Event) => show((event as CustomEvent<ShownPlayer>).detail);
  window.addEventListener(SHOW_PLAYER_EVENT, handle);
  return () => window.removeEventListener(SHOW_PLAYER_EVENT, handle);
}

/** Brings back a video player that is still leaving the screen; false when there is none to bring back. */
export function recallVideo() {
  return !window.dispatchEvent(new Event(RECALL_VIDEO_EVENT, { cancelable: true }));
}

/** `comeBack` answers whether the video returned. */
export function onRecallVideo(comeBack: () => boolean) {
  const handle = (event: Event) => {
    if (!event.defaultPrevented && comeBack()) event.preventDefault();
  };
  window.addEventListener(RECALL_VIDEO_EVENT, handle);
  return () => window.removeEventListener(RECALL_VIDEO_EVENT, handle);
}
