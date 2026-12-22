import { useEffect } from "react";

/**
 * Runs `preload` once the main thread is idle after `ready` turns true, or
 * after a short delay where idle callbacks are unsupported. `preload` keeps one
 * identity across renders.
 */
export function useIdlePreload(ready: boolean, preload: () => void) {
  useEffect(() => {
    if (!ready) return;
    if (typeof window.requestIdleCallback === "function") {
      const handle = window.requestIdleCallback(() => preload(), { timeout: 4000 });
      return () => window.cancelIdleCallback(handle);
    }
    const timer = window.setTimeout(preload, 1500);
    return () => window.clearTimeout(timer);
  }, [preload, ready]);
}
