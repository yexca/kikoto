import type { MouseEvent } from "react";

import { NAVIGATION_EVENT } from "@/lib/browserHistory";

/**
 * Opens a link in place on a plain primary click. A click with a modifier key
 * stays the browser's, which opens the link in a new tab or window; middle
 * clicks and the context menu never reach a click handler.
 */
export function openLinkInPlace(event: MouseEvent<HTMLAnchorElement>, open: () => void) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey)
    return;
  event.preventDefault();
  open();
}

/** Follows a link's own address in place, as a new entry without history state. */
export function followLinkInPlace(event: MouseEvent<HTMLAnchorElement>) {
  const href = event.currentTarget.getAttribute("href");
  openLinkInPlace(event, () => {
    window.history.pushState({}, "", href);
    window.dispatchEvent(new Event(NAVIGATION_EVENT));
  });
}
