import { isNativeApp } from "@/lib/serverConfig";

// Whether the browser can reach its Kikoto server at all. One failed request
// says little, so a request that got no answer only asks: the server counts as
// unreachable once a public route does not answer either. It is then asked
// again until it does. The native shells keep their own connection state
// (`app/MobileRuntime`), so nothing here runs in them.

export type ServerReachabilityStatus =
  | "online"
  /** A request got no answer and the server is being asked whether it is there. */
  | "checking"
  | "unreachable";

export type ServerReachability = {
  status: ServerReachabilityStatus;
  /** Counts the times the server came back after being unreachable. */
  returns: number;
  /** The one status bar says that the server is unreachable, so nothing else repeats it. */
  announced: boolean;
  /** The viewer asked to try again and the answer is still out. */
  retrying: boolean;
};

const PROBE_TIMEOUT_MS = 5_000;
// A restart that is over within this time never reports an outage.
const CONFIRM_AFTER_MS = 1_000;
const RETRY_DELAYS_MS = [2_000, 4_000, 8_000, 15_000];

// Under /api/ because the service worker answers other routes from its cache,
// and public in every access mode and during maintenance.
const PROBE_PATH = `${import.meta.env.VITE_API_BASE_URL ?? ""}/api/runtime-settings`;

const initial: ServerReachability = { status: "online", returns: 0, announced: false, retrying: false };

let state = initial;
let announcers = 0;
/** Identifies the current check or wait; a later one makes an older one's answer moot. */
let round = 0;
let failures = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
const listeners = new Set<() => void>();

export function subscribeServerReachability(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function serverReachability() {
  return state;
}

function publishReachability(next: Partial<ServerReachability>) {
  state = { ...state, ...next };
  [...listeners].forEach((listener) => listener());
}

/**
 * Whether Kikoto itself answers. Any JSON answer counts, an error included; a
 * gateway's own error page or a sign-in page in front of the server does not.
 * It carries the credentials of every other request, which a proxy that asks
 * for a sign-in needs to let it through.
 */
async function serverAnswers() {
  try {
    const response = await fetch(PROBE_PATH, {
      cache: "no-store",
      credentials: "include",
      redirect: "error",
      headers: { Accept: "application/json" },
      signal: AbortSignal.timeout(PROBE_TIMEOUT_MS),
    });
    await response.json();
    return true;
  } catch {
    return false;
  }
}

function wait(ms: number) {
  return new Promise<void>((resolve) => {
    globalThis.setTimeout(resolve, ms);
  });
}

function markOnline() {
  failures = 0;
  publishReachability({
    status: "online",
    retrying: false,
    returns: state.status === "unreachable" ? state.returns + 1 : state.returns,
  });
}

async function check() {
  globalThis.clearTimeout(timer);
  const current = ++round;
  const startedAt = Date.now();
  let answers = await serverAnswers();
  if (!answers && state.status === "checking") {
    const remaining = CONFIRM_AFTER_MS - (Date.now() - startedAt);
    if (remaining > 0) {
      await wait(remaining);
      if (current === round) answers = await serverAnswers();
    }
  }
  if (current !== round) return;
  if (answers) {
    markOnline();
    return;
  }
  publishReachability({ status: "unreachable", retrying: false });
  timer = globalThis.setTimeout(() => void check(), RETRY_DELAYS_MS[Math.min(failures, RETRY_DELAYS_MS.length - 1)]);
  failures += 1;
}

/** Reports a request to the server that got no answer, which starts a check unless one is under way. */
export function reportUnansweredRequest() {
  if (isNativeApp() || state.status !== "online") return;
  publishReachability({ status: "checking" });
  void check();
}

/** Reports an answer that Kikoto itself gave to a request, which ends a check or an outage at once. */
export function reportAnsweredRequest() {
  if (state.status === "online") return;
  round += 1;
  globalThis.clearTimeout(timer);
  markOnline();
}

/** Asks an unreachable server again now instead of at the next automatic attempt. */
export function retryServerNow() {
  if (state.status !== "unreachable" || state.retrying) return;
  publishReachability({ retrying: true });
  void check();
}

/**
 * Marks the outage as announced while the status bar that announces it is on
 * screen, and follows the browser's own network events for as long.
 */
export function announceServerReachability() {
  if (isNativeApp()) return () => {};
  const onVisible = () => {
    if (document.visibilityState === "visible") retryServerNow();
  };
  announcers += 1;
  publishReachability({ announced: true });
  window.addEventListener("offline", reportUnansweredRequest);
  window.addEventListener("online", retryServerNow);
  document.addEventListener("visibilitychange", onVisible);
  return () => {
    announcers -= 1;
    if (announcers === 0) publishReachability({ announced: false });
    window.removeEventListener("offline", reportUnansweredRequest);
    window.removeEventListener("online", retryServerNow);
    document.removeEventListener("visibilitychange", onVisible);
  };
}

/**
 * Runs `callback` once when the server comes back from the outage that is
 * being checked or under way now. A check that finds the server there drops
 * it: that request failed alone.
 */
export function onServerReturn(callback: () => void, signal: AbortSignal) {
  if (state.status === "online" || signal.aborted) return;
  const { returns } = state;
  const stop = subscribeServerReachability(() => {
    if (state.status !== "online") return;
    stop();
    signal.removeEventListener("abort", stop);
    if (state.returns !== returns) callback();
  });
  signal.addEventListener("abort", stop, { once: true });
}

/** Whether a failure to reach the server stays unsaid: the check is still out, or the status bar says it. */
export function connectionFailureHeld(reachability: ServerReachability = state) {
  return reachability.status === "checking" || (reachability.status === "unreachable" && reachability.announced);
}

/** Restores the first state between tests. */
export function resetServerReachabilityForTests() {
  globalThis.clearTimeout(timer);
  round += 1;
  failures = 0;
  announcers = 0;
  state = initial;
  listeners.clear();
}
