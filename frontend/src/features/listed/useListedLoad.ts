import { useEffect, useRef, useState } from "react";

import { useStableCallback } from "@/hooks/useStableCallback";
import { startLoad } from "@/lib/effectScope";

/** How long a page that shows mirror-only cards waits before it reads again, and how often it does. */
const LISTING_REREAD_MS = 10_000;
const LISTING_REREADS = 6;

/**
 * Reads what `key` names, keeping the last answer on screen while the next
 * one loads, so changing a filter never blanks the section. While the answer
 * still shows codes the server is filling cards for (`pending`), it is read
 * again a few times, quietly, so their cards replace the mirror's details.
 */
export function useListedLoad<T>(
  key: string,
  load: (signal: AbortSignal) => Promise<T>,
  pending: (value: T) => boolean = () => false,
) {
  const [data, setData] = useState<T | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const [reread, setReread] = useState(0);
  const run = useStableCallback(load);
  const isPending = useStableCallback(pending);
  const rereads = useRef(0);

  useEffect(() => {
    rereads.current = 0;
    setReread(0);
  }, [key]);

  useEffect(() => {
    setLoading(true);
    setError(null);
    return startLoad((signal) => run(signal), {
      onSuccess: (next) => {
        setData(next);
        setLoading(false);
      },
      onError: (loadError) => {
        setError(loadError);
        setLoading(false);
      },
    });
  }, [key, attempt, run]);

  useEffect(() => {
    if (!data || loading || rereads.current >= LISTING_REREADS || !isPending(data)) return;
    const timer = window.setTimeout(() => {
      rereads.current += 1;
      setReread((value) => value + 1);
    }, LISTING_REREAD_MS);
    return () => window.clearTimeout(timer);
  }, [data, loading, isPending]);

  useEffect(() => {
    if (reread === 0) return;
    return startLoad((signal) => run(signal), { onSuccess: setData });
  }, [reread, run]);

  return { data, setData, loading, error, retry: () => setAttempt((value) => value + 1) };
}
