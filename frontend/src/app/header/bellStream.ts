import { ApiError } from "@/lib/apiTransport";

// Waits before reopening a failed stream; the last one repeats.
const RECONNECT_DELAYS_MS = [1_000, 2_000, 5_000, 15_000, 30_000, 60_000];
// A stream the server ends sooner than this counts as a failure, so a proxy
// that closes it at once is not reopened in a tight loop. One that lived this
// long starts the reconnect delays over, however it ended.
const STREAM_HEALTHY_MS = 30_000;
// The server sends the bell's version as soon as a stream opens. A stream
// that stays silent this long is held back by a buffering proxy, and after a
// second one the bell is polled.
export const FIRST_EVENT_TIMEOUT_MS = 10_000;
const SILENT_STREAMS_BEFORE_POLLING = 2;

/** Opens one stream; resolves when the server ends it and rejects when it fails. */
export type OpenBellStream = (signal: AbortSignal, onVersion: (version: string) => void) => Promise<unknown>;

/**
 * Follows the bell's version over the server event stream and calls `refresh`
 * when it changes. The first version after a stream opens reads the bell only
 * when it differs from the last one seen, so a reopened stream costs no read
 * when nothing changed. A failed stream reads the bell once and opens again
 * after a growing delay. A server without the stream (404), or a stream held
 * silent twice, calls `onUnsupported` and stops for good. `pause` closes the
 * stream and `resume` reopens it; `stop` ends both.
 */
export function followBellStream({
  open,
  refresh,
  onUnsupported,
}: {
  open: OpenBellStream;
  refresh: () => void;
  onUnsupported: () => void;
}) {
  let version: string | null = null;
  let controller: AbortController | null = null;
  let retryTimer: ReturnType<typeof setTimeout> | undefined;
  let firstEventTimer: ReturnType<typeof setTimeout> | undefined;
  let failures = 0;
  let silentStreams = 0;
  let stopped = false;

  const connect = () => {
    if (stopped || controller) return;
    clearTimeout(retryTimer);
    const current = new AbortController();
    controller = current;
    const openedAt = Date.now();
    // Ends this attempt; a failed one reads the bell and retries later.
    const settle = (outcome: "closed" | "failed" | "silent" | "unsupported") => {
      if (controller !== current) return;
      controller = null;
      clearTimeout(firstEventTimer);
      current.abort();
      if (outcome === "silent") silentStreams += 1;
      if (outcome === "unsupported" || silentStreams >= SILENT_STREAMS_BEFORE_POLLING) {
        stopped = true;
        onUnsupported();
        return;
      }
      // A stream that lived its time was healthy, however it ended: the next
      // failure waits from the shortest delay again.
      const healthy = Date.now() - openedAt >= STREAM_HEALTHY_MS;
      if (healthy) failures = 0;
      if (outcome === "closed" && healthy) {
        connect();
        return;
      }
      refresh();
      const delay = RECONNECT_DELAYS_MS[Math.min(failures, RECONNECT_DELAYS_MS.length - 1)];
      failures += 1;
      retryTimer = setTimeout(connect, delay);
    };
    firstEventTimer = setTimeout(() => settle("silent"), FIRST_EVENT_TIMEOUT_MS);
    open(current.signal, (next) => {
      if (controller !== current) return;
      clearTimeout(firstEventTimer);
      silentStreams = 0;
      if (next === version) return;
      version = next;
      refresh();
    }).then(
      () => settle("closed"),
      (error: unknown) => settle(error instanceof ApiError && error.status === 404 ? "unsupported" : "failed"),
    );
  };

  const pause = () => {
    clearTimeout(retryTimer);
    clearTimeout(firstEventTimer);
    const current = controller;
    controller = null;
    current?.abort();
  };

  return {
    resume: connect,
    pause,
    stop: () => {
      stopped = true;
      pause();
    },
  };
}
