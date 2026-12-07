import { useEffect } from "react";

import { claimShortcutKey, shortcutKeyClass, type ShortcutClaim } from "@/lib/shortcutClaim";
import { isShortcutKeyEvent, shortcutFocus } from "@/lib/shortcutFocus";

// Focus inside one of these owns Space and the arrows; an open modal layer anywhere does too.
const layerSelector = "[aria-modal='true'], [role=dialog], [role=menu], [role=listbox]";

function playerShortcutClaim(event: KeyboardEvent): ShortcutClaim | null {
  if (!isShortcutKeyEvent(event)) return null;
  if (event.key !== " " && event.key !== "ArrowLeft" && event.key !== "ArrowRight") return null;
  const target = event.target;
  const layer =
    (target instanceof Element && target.closest(layerSelector) !== null) ||
    document.querySelector("[aria-modal='true']") !== null;
  return claimShortcutKey(shortcutKeyClass(event.key), shortcutFocus(target, layer));
}

/**
 * Space toggles playback and the left and right arrows seek, as
 * `claimShortcutKey` allows: a control keeps the keys it uses only while it
 * has keyboard focus. A control a pointer press focused loses the key before
 * its own handlers see it, and its focus, so no focus ring appears on it.
 */
export function usePlayerKeyboardShortcuts({
  hasTrack,
  togglePlay,
  seekBackward,
  seekForward,
}: {
  hasTrack: boolean;
  togglePlay: () => void;
  seekBackward: () => void;
  seekForward: () => void;
}) {
  useEffect(() => {
    if (!hasTrack) return;
    const run = (event: KeyboardEvent) => {
      event.preventDefault();
      if (event.key === " ") {
        if (!event.repeat) togglePlay();
      } else if (event.key === "ArrowLeft") seekBackward();
      else seekForward();
    };
    const handleBeforeFocusedElement = (event: KeyboardEvent) => {
      if (!playerShortcutClaim(event)?.intercept) return;
      event.stopPropagation();
      if (event.target instanceof HTMLElement) event.target.blur();
      run(event);
    };
    const handleAfterFocusedElement = (event: KeyboardEvent) => {
      if (event.defaultPrevented || !playerShortcutClaim(event)) return;
      run(event);
    };
    window.addEventListener("keydown", handleBeforeFocusedElement, true);
    window.addEventListener("keydown", handleAfterFocusedElement);
    return () => {
      window.removeEventListener("keydown", handleBeforeFocusedElement, true);
      window.removeEventListener("keydown", handleAfterFocusedElement);
    };
  }, [hasTrack, seekBackward, seekForward, togglePlay]);
}
