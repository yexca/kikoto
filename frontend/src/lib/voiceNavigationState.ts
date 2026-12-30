import i18n from "@/i18n";
import { NAVIGATION_EVENT, historyStateWithReturn, normalizeInternalLocation } from "@/lib/browserHistory";
import { accountScopeKey, sessionStore } from "@/lib/clientStorage";
import { voiceDetailPath, voiceRouteKeyFromPath } from "@/lib/voiceRoute";
import { isWorkCodePath } from "@/lib/workCode";

const lastVoiceListLocationName = "kikoto:voice-list-location:v1";

export function isVoiceListLocation(location: string) {
  const normalized = normalizeInternalLocation(location);
  if (!normalized) return false;
  try {
    return /^\/voices\/?$/i.test(new URL(normalized, "https://kikoto.invalid").pathname);
  } catch {
    return false;
  }
}

export function readLastVoiceListLocation(storageScope: string) {
  const value = sessionStore.read(voiceNavigationStorageKey(storageScope));
  return value && isVoiceListLocation(value) ? normalizeInternalLocation(value) : null;
}

// Navigation remains usable when session storage is unavailable.
export function writeLastVoiceListLocation(storageScope: string, location: string) {
  const normalized = normalizeInternalLocation(location);
  if (!normalized || !isVoiceListLocation(normalized)) return;
  sessionStore.write(voiceNavigationStorageKey(storageScope), normalized);
}

function voiceNavigationStorageKey(storageScope: string) {
  return accountScopeKey(lastVoiceListLocationName, storageScope);
}

/** Opens the voice detail page a server-reported route key addresses. */
export function openVoiceRoute(routeKey: string | null | undefined) {
  const path = voiceDetailPath(routeKey);
  if (!path) return;
  const returnTo = currentVoiceReturnPath();
  window.history.pushState(historyStateWithReturn(returnTo, voiceReturnLabelForLocation(returnTo)), "", path);
  window.dispatchEvent(new Event(NAVIGATION_EVENT));
}

/**
 * Replaces a voice detail URL that is still open at the requested route key
 * with the person's canonical key, keeping the entry's query, hash, and state.
 */
export function replaceVoiceRouteKey(requestedKey: string, canonicalKey: string) {
  const path = voiceDetailPath(canonicalKey);
  if (!path || requestedKey === canonicalKey || voiceRouteKeyFromPath(window.location.pathname) !== requestedKey)
    return;
  window.history.replaceState(window.history.state, "", `${path}${window.location.search}${window.location.hash}`);
  window.dispatchEvent(new Event(NAVIGATION_EVENT));
}

export function currentVoiceReturnPath() {
  return `${window.location.pathname}${window.location.search}${window.location.hash}`;
}

/** Names where Back leads from the open detail page: its recorded return location, or the list. */
export function voiceReturnLabel() {
  const state = window.history.state as { returnTo?: unknown } | null;
  return typeof state?.returnTo === "string" ? voiceReturnLabelForLocation(state.returnTo) : i18n.t("returnTo.voices");
}

export function voiceReturnLabelForLocation(location: string) {
  try {
    const pathname = new URL(location, window.location.origin).pathname;
    if (pathname === "/" || pathname === "") return i18n.t("returnTo.library");
    if (/^\/favorites\/?$/i.test(pathname)) return i18n.t("returnTo.favorites");
    if (/^\/circles(?:\/|$)/i.test(pathname)) return i18n.t("returnTo.circles");
    if (/^\/voices\/?$/i.test(pathname)) return i18n.t("returnTo.voices");
    if (/^\/settings\/?$/i.test(pathname)) return i18n.t("returnTo.settings");
    if (isWorkCodePath(pathname)) return i18n.t("returnTo.work");
  } catch {
    // Fall through to the generic label for malformed history state.
  }
  return i18n.t("common.back");
}
