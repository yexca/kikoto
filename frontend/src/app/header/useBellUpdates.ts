import { useEffect, useState } from "react";

import { followBellStream } from "@/app/header/bellStream";
import { api } from "@/lib/api";

const IDLE_POLL_MS = 30_000;
// While the panel shows a running job, its progress refreshes at the Activity cadence.
const RUNNING_POLL_MS = 5_000;

/**
 * Keeps the header bell current. The server event stream says when the bell
 * changed and `refresh` reads it then (see `followBellStream`); a hidden
 * document closes the stream until it is shown again. A server without the
 * stream, or a proxy that holds its events back, is polled every 30 seconds
 * instead. Either way, the open panel over a running job reads every 5
 * seconds for its progress.
 */
export function useBellUpdates({
  refresh,
  page,
  pageSize,
  pollFast,
  sessionKey,
}: {
  refresh: () => void;
  page: number;
  pageSize: number;
  /** The panel is open over a running job. */
  pollFast: boolean;
  /** Changes when the account or what it may see changes, which starts over. */
  sessionKey: string;
}) {
  // The session that fell back to polling; a new one tries the stream again.
  const [pollingSession, setPollingSession] = useState<string | null>(null);
  const streaming = pollingSession !== sessionKey;

  useEffect(() => {
    if (!streaming) return;
    const stream = followBellStream({
      open: (signal, onVersion) => api.streamServerEvents(page, pageSize, signal, onVersion),
      refresh,
      onUnsupported: () => setPollingSession(sessionKey),
    });
    const handleVisibilityChange = () => {
      if (document.visibilityState === "visible") stream.resume();
      else stream.pause();
    };
    handleVisibilityChange();
    document.addEventListener("visibilitychange", handleVisibilityChange);
    return () => {
      document.removeEventListener("visibilitychange", handleVisibilityChange);
      stream.stop();
    };
  }, [streaming, page, pageSize, refresh, sessionKey]);

  const pollMs = pollFast ? RUNNING_POLL_MS : streaming ? null : IDLE_POLL_MS;
  useEffect(() => {
    if (pollMs === null) return;
    // A polled bell reads at once; a streamed one already read when the panel opened.
    if (!streaming) refresh();
    // Background tabs and a backgrounded native app skip polling and catch up on return.
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") refresh();
    }, pollMs);
    const handleVisibilityChange = () => {
      if (!streaming && document.visibilityState === "visible") refresh();
    };
    document.addEventListener("visibilitychange", handleVisibilityChange);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    };
  }, [pollMs, streaming, page, refresh, sessionKey]);
}
