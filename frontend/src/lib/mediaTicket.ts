import { apiSessionVersion, subscribeApiSession } from "@/lib/apiSession";
import { manualOfflineOn } from "@/lib/offlineSwitch";
import { getStoredSessionToken, isAndroidApp } from "@/lib/serverConfig";

/**
 * A short-lived credential the server derives from the native session for
 * media streams. `expiresIn` is its lifetime in seconds as issued; `expiresAt`,
 * on the server's clock, is read only from a server that sends no `expiresIn`.
 */
export type MediaTicket = { ticket: string; expiresAt: string; expiresIn?: number };

const MEDIA_TICKET_QUERY = "ticket";
// A ticket lives 12 hours; one with less than half left is replaced, so a
// newly built media URL stays valid for at least 6 hours.
const REFRESH_REMAINING_MS = 6 * 60 * 60 * 1000;
const CHECK_INTERVAL_MS = 15 * 60 * 1000;
const REFUSAL_CHECK_TIMEOUT_MS = 3000;
// A source refused again within this long of its renewal fails instead of
// renewing in a loop; a later refusal, a ticket's expiry in a long session,
// renews again.
const REFUSAL_RENEWAL_INTERVAL_MS = 60 * 1000;
// The server accepts a ticket on these routes only, and the Android shell
// lets the WebView load them itself; all three keep the same list.
const MEDIA_TICKET_ROUTE =
  /^\/api\/(?:(?:media|records\/assets)\/[1-9][0-9]*\/(?:stream|hls\/(?:index\.m3u8|init\.m4s|segment-[0-9]{6}\.(?:ts|m4s)))|remote-sources\/[1-9][0-9]*\/works\/[^/]+\/media)$/;

// `expiresAt` is on the device clock: when the ticket arrived plus the
// lifetime the server gave it, so a device clock that disagrees with the
// server's neither discards a fresh ticket nor keeps an expired one.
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
        const expiresAt = localExpiry(result, Date.now());
        if (version !== apiSessionVersion() || !result.ticket || expiresAt === null) return false;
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

function localExpiry(result: MediaTicket, receivedAt: number) {
  if (typeof result.expiresIn === "number" && Number.isFinite(result.expiresIn) && result.expiresIn > 0) {
    return receivedAt + result.expiresIn * 1000;
  }
  const expiresAt = Date.parse(result.expiresAt);
  return Number.isFinite(expiresAt) ? expiresAt : null;
}

/** The ticket a media URL carries, or "". */
export function mediaTicketOf(url: string) {
  if (!url) return "";
  try {
    return new URL(url).searchParams.get(MEDIA_TICKET_QUERY) ?? "";
  } catch {
    return "";
  }
}

/**
 * `url` carrying `ticket` in place of its own, so a check asks about the
 * ticket a failed source loaded with rather than the one held now. Without a
 * ticket, `url` is returned unchanged.
 */
export function withTicket(url: string, ticket: string) {
  if (!url || !ticket) return url;
  try {
    const parsed = new URL(url);
    parsed.searchParams.set(MEDIA_TICKET_QUERY, ticket);
    return parsed.toString();
  } catch {
    return url;
  }
}

/** A ticket renewal after a refusal: the source it was for, and when. */
export type MediaTicketRenewal = { source: unknown; at: number };

/**
 * Whether a refusal on `source` may renew the ticket: the first time, and
 * again once a minute has passed since the last renewal for it.
 */
export function mayRenewRefusedTicket(last: MediaTicketRenewal | null, source: unknown, now = Date.now()) {
  return !last || last.source !== source || Math.abs(now - last.at) >= REFUSAL_RENEWAL_INTERVAL_MS;
}

/**
 * After a media element fails on a ticketed URL, asks the server whether it
 * still accepts the ticket; one it refuses, after a restart or an expiry, is
 * replaced. A media element's error has no HTTP status, so the check is a
 * HEAD request. Resolves whether the caller should build the URL again and
 * retry once.
 */
export async function renewRefusedMediaTicket(url: string): Promise<boolean> {
  if (!carriesMediaTicket(url) || typeof fetch !== "function" || manualOfflineOn()) return false;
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
 * app returns to the foreground. With `ready`, nothing is requested until it
 * settles, as when offline mode turned on by hand is not known yet. Returns
 * the cleanup.
 */
export function startMediaTicketLifecycle(request: () => Promise<MediaTicket>, ready?: Promise<unknown>) {
  if (!isAndroidApp()) return () => {};
  let started = false;
  let stopped = false;
  let soon: ReturnType<typeof setTimeout> | undefined;
  // A sign-in changes the session several times in a row; request once after.
  const refreshSoon = () => {
    if (!started) return;
    clearTimeout(soon);
    soon = setTimeout(() => void refreshMediaTicket(), 0);
  };
  const begin = () => {
    if (stopped) return;
    started = true;
    requester = request;
    refreshSoon();
  };
  const unsubscribe = subscribeApiSession(() => {
    held = null;
    refreshSoon();
  });
  const interval = setInterval(() => {
    if (started) void refreshMediaTicket();
  }, CHECK_INTERVAL_MS);
  const onVisibilityChange = () => {
    if (started && document.visibilityState === "visible") void refreshMediaTicket();
  };
  document.addEventListener("visibilitychange", onVisibilityChange);
  if (ready) void ready.then(begin, begin);
  else begin();
  return () => {
    stopped = true;
    unsubscribe();
    clearTimeout(soon);
    clearInterval(interval);
    document.removeEventListener("visibilitychange", onVisibilityChange);
    if (requester === request) requester = null;
    held = null;
    pending = null;
  };
}
