import { useCallback, useEffect, useState } from "react";

import { api, type DLTreeSummary } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

/**
 * Whether the Listed view shows, and what it offers: read once for the page.
 * Until it answers (`loaded`), and when it fails or the account may not read
 * listings, the view stays hidden. `markSeen` records a visit and takes the answer.
 */
export function useListedSummary(enabled: boolean) {
  const [summary, setSummary] = useState<DLTreeSummary | null>(null);
  const [loaded, setLoaded] = useState(false);
  useEffect(() => {
    if (!enabled) {
      setSummary(null);
      setLoaded(true);
      return;
    }
    return startLoad(
      (signal) => api.getDLTreeSummary(signal),
      {
        onSuccess: (next) => {
          setSummary(next);
          setLoaded(true);
        },
        onError: () => {
          setSummary(null);
          setLoaded(true);
        },
      },
      { reloadAfterOutage: true },
    );
  }, [enabled]);
  const markSeen = useCallback(async () => {
    try {
      setSummary(await api.markDLTreeNewSeen());
    } catch {
      // The dot stays until a later visit records it.
    }
  }, []);
  return { summary, loaded, available: Boolean(summary?.enabled), markSeen };
}

export type ListedSummaryState = ReturnType<typeof useListedSummary>;
