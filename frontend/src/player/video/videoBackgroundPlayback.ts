import { useEffect, useState } from "react";

import { accountKey, localStore } from "@/lib/clientStorage";
import type { ClientPrincipalID } from "@/lib/clientStorageScope";
import { appleMobileWebKit } from "@/player/mediaPlayback";

const STORAGE_BASE_KEY = "kikoto:video-background-playback:v1";
const CHANGE_EVENT = "kikoto:video-background-playback-change";

type ChangeDetail = { storageKey: string; enabled: boolean };

/**
 * Whether this platform pauses a playing video once the page is hidden, as
 * Android and iOS do when the screen turns off or another app comes forward.
 * Desktop browsers keep a hidden video playing, so they need no handoff.
 */
export function pausesHiddenVideo() {
  if (typeof navigator === "undefined") return false;
  return appleMobileWebKit() || /Android/i.test(navigator.userAgent);
}

// A pause this soon after the page hides is the system's, not the viewer's.
const HIDDEN_PAUSE_WINDOW_MS = 3000;

/**
 * Whether a pause is the system stopping a playing video in a hidden page.
 * `hiddenAt` is when the page hid, or null when the pause arrived before the
 * page's visibility event. A pause the player asked
 * for, an ending, a visible page, or a pause long after hiding, such as one
 * from lock screen controls, is not.
 */
export function pausedByHiddenPage({
  wantedPlayback,
  ended,
  hidden,
  hiddenAt,
  now,
}: {
  wantedPlayback: boolean;
  ended: boolean;
  hidden: boolean;
  hiddenAt: number | null;
  now: number;
}) {
  return wantedPlayback && !ended && hidden && (hiddenAt === null || now - hiddenAt < HIDDEN_PAUSE_WINDOW_MS);
}

function storageKeyOf(principalID: ClientPrincipalID) {
  return accountKey(STORAGE_BASE_KEY, principalID);
}

/** Whether a video's sound continues in the audio player when the system pauses it; on unless turned off. */
export function storedVideoBackgroundPlayback(principalID: ClientPrincipalID) {
  return localStore.readJSON(storageKeyOf(principalID)) !== false;
}

export function storeVideoBackgroundPlayback(principalID: ClientPrincipalID, enabled: boolean) {
  const storageKey = storageKeyOf(principalID);
  // The choice still applies to this page when browser storage is unavailable or full.
  localStore.writeJSON(storageKey, enabled);
  window.dispatchEvent(new CustomEvent<ChangeDetail>(CHANGE_EVENT, { detail: { storageKey, enabled } }));
}

/** The account's background playback choice, kept in step across players and tabs. */
export function useVideoBackgroundPlayback(principalID: ClientPrincipalID) {
  const storageKey = storageKeyOf(principalID);
  const [enabled, setEnabled] = useState(() => storedVideoBackgroundPlayback(principalID));

  useEffect(() => {
    setEnabled(storedVideoBackgroundPlayback(principalID));
    const syncCustomEvent = (event: Event) => {
      const detail = (event as CustomEvent<ChangeDetail>).detail;
      if (detail?.storageKey === storageKey) setEnabled(detail.enabled);
    };
    const syncStorageEvent = (event: StorageEvent) => {
      if (event.key === storageKey) setEnabled(storedVideoBackgroundPlayback(principalID));
    };
    window.addEventListener(CHANGE_EVENT, syncCustomEvent);
    window.addEventListener("storage", syncStorageEvent);
    return () => {
      window.removeEventListener(CHANGE_EVENT, syncCustomEvent);
      window.removeEventListener("storage", syncStorageEvent);
    };
  }, [principalID, storageKey]);

  const change = (next: boolean) => {
    setEnabled(next);
    storeVideoBackgroundPlayback(principalID, next);
  };
  return [enabled, change] as const;
}
