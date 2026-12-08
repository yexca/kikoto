import { apiSessionVersion, subscribeApiSession } from "@/lib/apiSession";
import { getStoredSessionToken, isAndroidApp } from "@/lib/serverConfig";

/** A short-lived credential the server derives from the native session for media streams. */
export type MediaTicket = { ticket: string; expiresAt: string };

const MEDIA_TICKET_QUERY = "ticket";
// A ticket lives 12 hours; one with less than half left is replaced, so a
// newly built media URL stays valid for at least 6 hours.
const REFRESH_REMAINING_MS = 6 * 60 * 60 * 1000;
const CHECK_INTERVAL_MS = 15 * 60 * 1000;
const REFUSAL_CHECK_TIMEOUT_MS = 3000;
// The server accepts a ticket on these routes only, and the Android shell
// lets the WebView load them itself; all three keep the same list.
const MEDIA_TICKET_ROUTE =
  /^\/api\/(?:(?:media|records\/assets)\/[1-9][0-9]*\/(?:stream|hls\/(?:index\.m3u8|init\.m4s|segment-[0-9]{6}\.(?:ts|m4s)))|remote-sources\/[1-9][0-9]*\/works\/[^/]+\/media)$/;

type HeldTicket = { ticket: string; expiresAt: number; version: number };

let held: HeldTicket | null = null;
let requester: (() => Promise<MediaTicket>) | null = null;
let pending: { version: number; promise: Promise<boolean> } | null = null;

export function isMediaTicketRoute(path: string) {
  return MEDIA_TICKET_ROUTE.test(path);
}

function usableTicket(now: number) {
  if (!held || held.version !== apiSessionVersion() || held.expiresAt <= now) return null;
  return held;
}

/** The ticket media URLs carry now, or "" when there is none for this session. */
export function currentMediaTicket(now = Date.now()) {
  return usableTicket(now)?.ticket ?? "";
}

/**
 * Adds the current media ticket to a media stream URL on the configured
 * server, so the Android WebView loads it without the native transport. Any
 * other URL, or any URL while no ticket is held, is returned unchanged and
 * keeps the native transport's bearer session.
 */
export function withMediaTicket(url: string, serverURL: string) {
  if (!url || !serverURL || !isAndroidApp() || !url.startsWith(`${serverURL}/`)) return url;
  const ticket = currentMediaTicket();
  if (!ticket) return url;
  const hashIndex = url.indexOf("#");
  const beforeHash = hashIndex < 0 ? url : url.slice(0, hashIndex);
  const hash = hashIndex < 0 ? "" : url.slice(hashIndex);
  const queryIndex = beforeHash.indexOf("?");
  const route = (queryIndex < 0 ? beforeHash : beforeHash.slice(0, queryIndex)).slice(serverURL.length);
  const query = queryIndex < 0 ? "" : beforeHash.slice(queryIndex + 1);
  if (!isMediaTicketRoute(route) || new URLSearchParams(query).has(MEDIA_TICKET_QUERY)) return url;
  const base = queryIndex < 0 ? beforeHash : beforeHash.slice(0, queryIndex);
  const nextQuery = `${query ? `${query}&` : ""}${MEDIA_TICKET_QUERY}=${encodeURIComponent(ticket)}`;
  return `${base}?${nextQuery}${hash}`;
}

/** Whether a media URL authenticates with a ticket instead of the native transport. */
export function carriesMediaTicket(url: string) {
  if (!url) return false;
  try {
    return new URL(url).searchParams.has(MEDIA_TICKET_QUERY);
  } catch {
    return false;
  }
}

/**
 * Gets a new ticket when none is held or the held one has under 6 hours left,
 * or always with `force`. Resolves whether a ticket is held afterwards; a
 * failed request keeps the current state and is retried on the next check.
 */
export function refreshMediaTicket({ force = false } = {}): Promise<boolean> {
  if (!requester || !isAndroidApp() || !getStoredSessionToken()) return Promise.resolve(false);
  const version = apiSessionVersion();
  const current = usableTicket(Date.now());
  if (!force && current && current.expiresAt - Date.now() > REFRESH_REMAINING_MS) return Promise.resolve(true);
  if (pending?.version === version) return pending.promise;
  const promise = requester()
    .then(
      (result) => {
        const expiresAt = Date.parse(result.expiresAt);
        if (version !== apiSessionVersion() || !result.ticket || !Number.isFinite(expiresAt)) return false;
        held = { ticket: result.ticket, expiresAt, version };
        return true;
      },
      () => false,
    )
    .finally(() => {
      if (pending?.promise === promise) pending = null;
    });
  pending = { version, promise };
  return promise;
}

/**
 * After a media element fails on a ticketed URL, asks the server whether it
 * still accepts the ticket; one it refuses, after a restart or an expiry, is
 * replaced. A media element's error has no HTTP status, so the check is a
 * HEAD request. Resolves whether the caller should build the URL again and
 * retry once.
 */
export async function renewRefusedMediaTicket(url: string): Promise<boolean> {
  if (!carriesMediaTicket(url) || typeof fetch !== "function") return false;
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), REFUSAL_CHECK_TIMEOUT_MS);
  let status = 0;
  try {
    status = (await fetch(url, { method: "HEAD", credentials: "omit", cache: "no-store", signal: controller.signal }))
      .status;
  } catch {
    return false;
  } finally {
    clearTimeout(timeout);
  }
  return status === 401 && refreshMediaTicket({ force: true });
}

/**
 * Keeps a ticket for the Android shell's session: requested once the session
 * is known and after each session change, checked on a timer and whenever the
 * app returns to the foreground. Returns the cleanup.
 */
export function startMediaTicketLifecycle(request: () => Promise<MediaTicket>) {
  if (!isAndroidApp()) return () => {};
  requester = request;
  let soon: ReturnType<typeof setTimeout> | undefined;
  // A sign-in changes the session several times in a row; request once after.
  const refreshSoon = () => {
    clearTimeout(soon);
    soon = setTimeout(() => void refreshMediaTicket(), 0);
  };
  const unsubscribe = subscribeApiSession(() => {
    held = null;
    refreshSoon();
  });
  const interval = setInterval(() => void refreshMediaTicket(), CHECK_INTERVAL_MS);
  const onVisibilityChange = () => {
    if (document.visibilityState === "visible") void refreshMediaTicket();
  };
  document.addEventListener("visibilitychange", onVisibilityChange);
  refreshSoon();
  return () => {
    unsubscribe();
    clearTimeout(soon);
    clearInterval(interval);
    document.removeEventListener("visibilitychange", onVisibilityChange);
    if (requester === request) requester = null;
    held = null;
    pending = null;
  };
}
