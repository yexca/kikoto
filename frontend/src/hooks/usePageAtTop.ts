import { useSyncExternalStore } from "react";

function subscribe(listener: () => void) {
  window.addEventListener("scroll", listener, { passive: true });
  return () => window.removeEventListener("scroll", listener);
}

/** Whether the page rests at its top, with nothing scrolled under the app header. */
export function usePageAtTop() {
  return useSyncExternalStore(
    subscribe,
    () => window.scrollY <= 0,
    () => true,
  );
}
