import { useEffect, useRef, useSyncExternalStore } from "react";

import { useStableCallback } from "@/hooks/useStableCallback";
import { serverReachability, subscribeServerReachability } from "@/lib/serverReachability";

export function useServerReachability() {
  return useSyncExternalStore(subscribeServerReachability, serverReachability, serverReachability);
}

/**
 * Loads again what an outage kept from loading, once the server is back.
 * `FailureNotice` does this for the failure it shows; use the hook where a
 * failed part has no notice of its own.
 */
export function useReloadAfterOutage(failed: boolean, reload: (() => void) | undefined) {
  const { returns } = useServerReachability();
  const seenReturns = useRef(returns);
  const reloadLatest = useStableCallback(() => reload?.());
  useEffect(() => {
    if (seenReturns.current === returns) return;
    seenReturns.current = returns;
    if (failed) reloadLatest();
  }, [failed, reloadLatest, returns]);
}
