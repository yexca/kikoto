import { useCallback, useLayoutEffect, useRef } from "react";

import { useCollectionResultsScroll } from "@/components/collection/useCollectionResultsScroll";
import { restoreCurrentHistoryScroll } from "@/lib/browserHistory";

/**
 * Scroll position of the Library results. A control change returns to the
 * start of the new results once they render, except a search change, which
 * returns to the page top to keep the search field on screen, and a new order,
 * direction, or reshuffle, which keeps the page where it is; a restored browse
 * state reapplies its saved offset instead. `visible` is whether the list is the
 * surface on screen.
 */
export function useLibraryResultsScroll(visible: boolean) {
  const { anchorRef, queue: queueResults, complete, cancel } = useCollectionResultsScroll();
  const pendingScrollRestore = useRef<number | null>(null);

  useLayoutEffect(() => {
    if (!visible) return;
    const scrollY = pendingScrollRestore.current;
    if (scrollY === null) return;

    pendingScrollRestore.current = null;
    restoreCurrentHistoryScroll(scrollY);
  });

  /** Scrolls to the start of the results when the next ones render. */
  const queue = useCallback(
    (options?: { toPageTop?: boolean }) => {
      pendingScrollRestore.current = null;
      queueResults(options);
    },
    [queueResults],
  );

  /** Returns to the page top when the next results render. */
  const queueSearch = useCallback(() => queue({ toPageTop: true }), [queue]);

  /** Reapplies a saved offset once the list renders. */
  const restore = useCallback(
    (scrollY: number) => {
      pendingScrollRestore.current = scrollY;
      cancel();
    },
    [cancel],
  );

  return { anchorRef, queue, queueSearch, complete, cancel, restore };
}
