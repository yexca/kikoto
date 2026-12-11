import { useEffect, useState } from "react";

import { api } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

/** The pauses before each new try of a server-made thumbnail that failed to load. */
const thumbnailRetryDelaysMs = [2_000, 6_000, 15_000];

type RetryState = { url: string; attempt: number; waiting: boolean };

/**
 * Loads a server-made thumbnail the server may still be busy making, as a
 * large gallery asks for many at once: a failed load tries again after a
 * pause, a few times. The first failure also asks the server whether a
 * thumbnail can come at all, and gives up at once for one that never will,
 * such as a file that is not a scalable image. `src` is empty while it waits
 * and once it gives up, so the caller shows its placeholder then.
 */
export function useThumbnailRetry(url: string) {
  const [state, setState] = useState<RetryState>({ url, attempt: 0, waiting: false });
  const current = state.url === url ? state : { url, attempt: 0, waiting: false };
  if (current !== state) setState(current);
  const exhausted = current.attempt > thumbnailRetryDelaysMs.length;

  useEffect(() => {
    if (!current.waiting) return;
    const timer = window.setTimeout(
      () =>
        setState((previous) =>
          previous.url === url ? { url, attempt: previous.attempt + 1, waiting: false } : previous,
        ),
      thumbnailRetryDelaysMs[current.attempt],
    );
    return () => window.clearTimeout(timer);
  }, [current.waiting, current.attempt, url]);

  useEffect(() => {
    if (!current.waiting || current.attempt !== 0) return;
    // A failed check leaves the pause running, as for a busy server.
    return startLoad((signal) => api.mediaThumbnailMayLoad(url, signal), {
      onSuccess: (mayLoad) => {
        if (mayLoad) return;
        setState((previous) =>
          previous.url === url ? { url, attempt: thumbnailRetryDelaysMs.length + 1, waiting: false } : previous,
        );
      },
    });
  }, [current.waiting, current.attempt, url]);

  const src =
    !url || current.waiting || exhausted
      ? ""
      : current.attempt === 0
        ? url
        : `${url}${url.includes("?") ? "&" : "?"}retry=${current.attempt}`;
  const onError = () =>
    setState((previous) => {
      if (previous.url !== url || previous.waiting) return previous;
      // The last try failed too: give up for good.
      if (previous.attempt >= thumbnailRetryDelaysMs.length) return { ...previous, attempt: previous.attempt + 1 };
      return { ...previous, waiting: true };
    });
  return { src, onError };
}
