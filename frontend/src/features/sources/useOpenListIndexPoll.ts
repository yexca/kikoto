import { useEffect, useState } from "react";

import { useStableCallback } from "@/hooks/useStableCallback";
import { api, type OpenListIndexState } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

import { OPENLIST_INDEX_POLL_MS } from "./openListIndexModel";

/**
 * Reads an OpenList source's index every couple of seconds while a run is
 * active and hands each answer to `onState`; it stops once an answer says
 * the run ended. A failed read keeps what the caller shows and tries again.
 */
export function useOpenListIndexPoll(sourceId: number, running: boolean, onState: (state: OpenListIndexState) => void) {
  const [tick, setTick] = useState(0);
  const apply = useStableCallback(onState);
  useEffect(() => {
    if (!running) return;
    return startLoad(
      (signal) => api.getOpenListIndex(sourceId, signal),
      {
        onSuccess: apply,
        onSettled: () => setTick((value) => value + 1),
      },
      { delayMs: OPENLIST_INDEX_POLL_MS },
    );
  }, [sourceId, running, tick, apply]);
}
