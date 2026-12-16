// The device's offline switches, kept apart from the offline store so the API
// transport can consult them without loading the plugin bridge.
//
// - Offline mode turned on by hand: the app behaves as in automatic offline
//   mode, and no request reaches the server until it is turned off.
// - Reading downloaded files while the server is reachable (on by default).
// - Whether the app is in offline mode now, automatic or by hand; offline mode
//   always plays the downloads.

export const OFFLINE_URL_PATH = "/_kikoto_offline/";
export const IOS_OFFLINE_ORIGIN = "kikoto-asset://offline";

/** Whether a URL points at a device-local offline download route rather than a server route. */
export function isOfflineURL(url: string | null | undefined) {
  if (!url) return false;
  const pageOrigin = globalThis.location?.origin;
  return (
    url.startsWith(OFFLINE_URL_PATH) ||
    Boolean(pageOrigin && url.startsWith(`${pageOrigin}${OFFLINE_URL_PATH}`)) ||
    url.startsWith(`${IOS_OFFLINE_ORIGIN}${OFFLINE_URL_PATH}`)
  );
}

type OfflineSwitchState = {
  manualOffline: boolean;
  readLocal: boolean;
  offlineMode: boolean;
};

let state: OfflineSwitchState = { manualOffline: false, readLocal: true, offlineMode: false };
const listeners = new Set<() => void>();

function publishSwitches(next: Partial<OfflineSwitchState>) {
  const merged = { ...state, ...next };
  if (
    merged.manualOffline === state.manualOffline &&
    merged.readLocal === state.readLocal &&
    merged.offlineMode === state.offlineMode
  )
    return;
  state = merged;
  listeners.forEach((listener) => listener());
}

export function subscribeOfflineSwitch(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** The switches as one object; a new object after every change. */
export function offlineSwitchSnapshot() {
  return state;
}

/** Whether the user turned offline mode on, so nothing may be requested from the server. */
export function manualOfflineOn() {
  return state.manualOffline;
}

/** Records the switches as the device stores them. */
export function applyOfflineSwitches(next: { manualOffline?: boolean; readLocal?: boolean }) {
  publishSwitches({
    ...(next.manualOffline === undefined ? {} : { manualOffline: next.manualOffline }),
    ...(next.readLocal === undefined ? {} : { readLocal: next.readLocal }),
    ...(next.manualOffline ? { offlineMode: true } : {}),
  });
}

/** Records whether the app shows offline mode now. */
export function setOfflineModeActive(offlineMode: boolean) {
  publishSwitches({ offlineMode: offlineMode || state.manualOffline });
}

/** Whether a downloaded copy plays before anything the server offers: always offline, and online unless turned off. */
export function downloadedCopiesPreferred() {
  return state.offlineMode || state.manualOffline || state.readLocal;
}

/** The error a server request meets while offline mode is on by hand; nothing was sent. */
// A TypeError, as a fetch that cannot reach the server rejects with, so every
// caller treats it as the server being out of reach.
export class ManualOfflineError extends TypeError {
  constructor() {
    super("Offline mode is on.");
    this.name = "ManualOfflineError";
  }
}

/** Throws before a server request while offline mode is on by hand. */
export function assertServerRequestsAllowed() {
  if (state.manualOffline) throw new ManualOfflineError();
}

/** Restores the switches between tests. */
export function resetOfflineSwitchForTests() {
  state = { manualOffline: false, readLocal: true, offlineMode: false };
  listeners.clear();
}
