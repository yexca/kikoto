import { NAVIGATION_EVENT, historyStateWithReturn, normalizeInternalLocation } from "@/lib/browserHistory";
import { accountScopeKey, sessionStore } from "@/lib/clientStorage";

const lastCircleListLocationName = "kikoto:circle-list-location:v1";

export function isCircleListLocation(location: string) {
  const normalized = normalizeInternalLocation(location);
  if (!normalized) return false;
  try {
    return /^\/circles\/?$/i.test(new URL(normalized, "https://kikoto.invalid").pathname);
  } catch {
    return false;
  }
}

export function readLastCircleListLocation(storageScope: string) {
  const value = sessionStore.read(circleNavigationStorageKey(storageScope));
  return value && isCircleListLocation(value) ? normalizeInternalLocation(value) : null;
}

// Navigation remains usable when session storage is unavailable.
export function writeLastCircleListLocation(storageScope: string, location: string) {
  const normalized = normalizeInternalLocation(location);
  if (!normalized || !isCircleListLocation(normalized)) return;
  sessionStore.write(circleNavigationStorageKey(storageScope), normalized);
}

function circleNavigationStorageKey(storageScope: string) {
  return accountScopeKey(lastCircleListLocationName, storageScope);
}

/**
 * Opens a circle's page. `availability` opens its catalog works filtered,
 * such as `listed` for the works a list source lists.
 */
export function openCircleRoute(externalId: string, options: { availability?: string } = {}) {
  const returnTo = currentCircleReturnPath();
  const query = options.availability ? `?${new URLSearchParams({ availability: options.availability })}` : "";
  window.history.pushState(
    historyStateWithReturn(returnTo, circleReturnLabelForLocation(returnTo)),
    "",
    `/circles/${encodeURIComponent(externalId)}${query}`,
  );
  window.dispatchEvent(new Event(NAVIGATION_EVENT));
}

export function openCircleSeriesRoute(externalId: string, seriesCode?: string | null) {
  const suffix = seriesCode ? `/series/${encodeURIComponent(seriesCode)}` : "/series";
  const returnTo = currentCircleReturnPath();
  window.history.pushState(
    historyStateWithReturn(returnTo, circleReturnLabelForLocation(returnTo)),
    "",
    `/circles/${encodeURIComponent(externalId)}${suffix}`,
  );
  window.dispatchEvent(new Event(NAVIGATION_EVENT));
}

export function currentCircleReturnPath() {
  return `${window.location.pathname}${window.location.search}${window.location.hash}`;
}

export function circleReturnLabelForLocation(location: string) {
  try {
    const pathname = new URL(location, window.location.origin).pathname;
    if (pathname === "/" || pathname === "") return "Back to library";
    if (/^\/favorites\/?$/i.test(pathname)) return "Back to favorites";
    if (/^\/circles\/?$/i.test(pathname)) return "Back to circles";
    if (/^\/voices(?:\/|$)/i.test(pathname)) return "Back to voice actors";
    if (/^\/settings\/?$/i.test(pathname)) return "Back to settings";
    if (/^\/RJ|^\/BJ|^\/VJ|^\/CC/i.test(pathname)) return "Back to work";
  } catch {
    // Fall through to the generic label for malformed history state.
  }
  return "Back";
}
