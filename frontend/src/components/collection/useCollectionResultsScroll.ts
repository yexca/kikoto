import { useCallback, useEffect, useRef } from "react";

import { startResultsScroll, type PendingResultsScroll } from "@/components/collection/collectionResultsScroll";

/**
 * Returns a collection to the start of its results after a page change. `queue`
 * marks the change, `complete` applies the scroll once the new results are set,
 * and `cancel` drops it when they fail to load. `anchorRef` marks where the
 * results start on desktop layouts; `toPageTop` returns to the page top there
 * instead, so a control above the results stays on screen.
 */
export function useCollectionResultsScroll<Anchor extends HTMLElement = HTMLDivElement>() {
  const anchorRef = useRef<Anchor | null>(null);
  const pendingResultsScroll = useRef<PendingResultsScroll | null>(null);
  const pendingToPageTop = useRef(false);

  const cancel = useCallback(() => {
    pendingResultsScroll.current?.cancel();
    pendingResultsScroll.current = null;
  }, []);
  useEffect(() => () => pendingResultsScroll.current?.cancel(), []);

  const complete = useCallback(() => {
    const pending = pendingResultsScroll.current;
    pendingResultsScroll.current = null;
    const toPageTop = pendingToPageTop.current;
    pending?.complete(() => (toPageTop ? document.documentElement : anchorRef.current));
  }, []);

  const queue = useCallback(
    ({ toPageTop = false }: { toPageTop?: boolean } = {}) => {
      cancel();
      pendingToPageTop.current = toPageTop;
      pendingResultsScroll.current = startResultsScroll();
    },
    [cancel],
  );

  return { anchorRef, queue, complete, cancel };
}
