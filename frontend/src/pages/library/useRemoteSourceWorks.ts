import { useEffect, useRef, useState } from "react";

import { useStableCallback } from "@/hooks/useStableCallback";
import {
  api,
  type LibrarySort,
  type LibrarySource,
  type RemoteCardMetadata,
  type RemoteWork,
  type RemoteWorksResponse,
  type SortDirection,
} from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

import { defaultRemoteSourceViewState, remoteLibrarySort, type RemoteSourceViewState } from "./libraryBrowseModel";
import type { LibraryTab } from "./libraryRoutes";
import { cardPauseDelay, cardRefreshDelay, trackCardFill, type CardFillProgress } from "./remoteCardFill";

/** The card fill of the page shown, and what the page can do about it. */
export type RemoteCardFill = {
  state: RemoteCardMetadata | undefined;
  /** No card arrived for a while, so the page stopped reading itself again while cards were still pending. */
  stalled: boolean;
  /** Asks again at once for the cards whose request failed, and reads the page again. */
  retry: () => void;
};

function unavailableRemoteWorks(
  sourceId: number,
  page: number,
  pageSize: number,
  sort: LibrarySort,
  direction: SortDirection,
): RemoteWorksResponse {
  return {
    sourceId,
    works: [],
    page,
    pageSize,
    total: 0,
    status: "unavailable",
    error: {
      code: "unavailable",
      message: "",
      retryable: true,
    },
    sort: remoteLibrarySort(sort),
    direction,
    sortApplied: false,
  };
}

/** What the Library keeps of a remote source tab: its page, loading, and card fill. */
export type RemoteSourceWorks = ReturnType<typeof useRemoteSourceWorks>;

/**
 * The page of a remote source's catalog that matches the browse controls. A
 * failed request becomes an unavailable result, so the source reports its own
 * failure without affecting the local list.
 */
export function useRemoteSourceWorks({
  visible,
  ready,
  isRestorePending,
  tab,
  sourceStates,
  query,
  sort,
  direction,
  randomSeed,
  inlineRecommendations,
  recommendationSessionId,
  onResultsShown,
}: {
  /** The Library list is the surface on screen. */
  visible: boolean;
  /** The browse controls of the current route are in place. */
  ready: boolean;
  /** A restored browse state has not reached the controls yet. */
  isRestorePending: () => boolean;
  tab: LibraryTab;
  sourceStates: Record<number, RemoteSourceViewState>;
  /** The remote form of the search query. */
  query: string;
  sort: LibrarySort;
  direction: SortDirection;
  randomSeed: number;
  inlineRecommendations: boolean;
  recommendationSessionId: string;
  onResultsShown: () => void;
}) {
  const [result, setResult] = useState<RemoteWorksResponse | null>(null);
  // Why Kikoto itself gave no answer; a source that failed reports it in its result.
  const [loadError, setLoadError] = useState<unknown>(null);
  const [isLoading, setIsLoading] = useState(false);
  const requestSeq = useRef(0);
  const loadedRequestKey = useRef("");
  const skipNextEffect = useRef(false);
  const currentResultSourceId = useStableCallback(() => result?.sourceId);

  useEffect(() => {
    if (!visible || !ready || isRestorePending()) return;
    if (tab.kind !== "source") {
      setResult(null);
      setIsLoading(false);
      return;
    }
    if (skipNextEffect.current) {
      skipNextEffect.current = false;
      return;
    }
    const sourceState = sourceStates[tab.source.id] ?? defaultRemoteSourceViewState;
    const requestKey = JSON.stringify([
      tab.source.id,
      sourceState.page,
      sourceState.pageSize,
      query,
      sort,
      direction,
      randomSeed,
      inlineRecommendations,
      recommendationSessionId,
    ]);
    // Switching to a local tab clears the remote result. The request key can
    // still match a previous successful load, so only reuse it while that
    // result is still present for the active source.
    if (loadedRequestKey.current === requestKey && currentResultSourceId() === tab.source.id) return;
    const seq = ++requestSeq.current;
    setResult((current) => (current?.sourceId === tab.source.id ? current : null));
    setIsLoading(true);
    return startLoad(
      (signal) =>
        api.listRemoteSourceWorks(
          tab.source.id,
          sourceState.page,
          sourceState.pageSize,
          query,
          remoteLibrarySort(sort),
          direction,
          randomSeed,
          inlineRecommendations,
          signal,
          recommendationSessionId,
        ),
      {
        onSuccess: (loaded) => {
          if (seq !== requestSeq.current) return;
          loadedRequestKey.current = requestKey;
          setResult(loaded);
          setLoadError(null);
          onResultsShown();
        },
        onError: (error) => {
          if (error instanceof DOMException && error.name === "AbortError") return;
          if (seq !== requestSeq.current) return;
          setResult(unavailableRemoteWorks(tab.source.id, sourceState.page, sourceState.pageSize, sort, direction));
          setLoadError(error);
        },
        onSettled: () => {
          if (seq === requestSeq.current) setIsLoading(false);
        },
      },
    );
  }, [
    visible,
    ready,
    isRestorePending,
    tab,
    sourceStates,
    query,
    sort,
    direction,
    randomSeed,
    inlineRecommendations,
    recommendationSessionId,
    currentResultSourceId,
    onResultsShown,
  ]);

  // An immediate load replaces the displayed results without going through the
  // request effect, so the effect's last loaded key no longer describes them.
  const loadNow = (source: LibrarySource, nextQuery: string, page = 1, options: { clearResult?: boolean } = {}) => {
    const sourceState = sourceStates[source.id] ?? defaultRemoteSourceViewState;
    const seq = ++requestSeq.current;
    loadedRequestKey.current = "";
    setIsLoading(true);
    if (options.clearResult !== false && result?.sourceId !== source.id) setResult(null);
    api
      .listRemoteSourceWorks(
        source.id,
        page,
        sourceState.pageSize,
        nextQuery,
        remoteLibrarySort(sort),
        direction,
        randomSeed,
        inlineRecommendations,
        undefined,
        recommendationSessionId,
      )
      .then((loaded) => {
        if (seq !== requestSeq.current) return;
        setResult(loaded);
        setLoadError(null);
        onResultsShown();
      })
      .catch((error) => {
        if (seq !== requestSeq.current) return;
        setResult(unavailableRemoteWorks(source.id, page, sourceState.pageSize, sort, direction));
        setLoadError(error);
      })
      .finally(() => {
        if (seq === requestSeq.current) setIsLoading(false);
      });
  };

  // While the server still fills the cards of a source without a catalog, the
  // shown page is read again without a loading state, as `remoteCardFill`
  // paces it, so the cards fill in. When the provider limits requests the page
  // asks again once the pause ends. A failed read keeps the page and is paced
  // as one that brought nothing, and any other load started meanwhile wins.
  const cardProgress = useRef<CardFillProgress | null>(null);
  const pauseAskedFor = useRef<number | undefined>(undefined);
  const [stalledKey, setStalledKey] = useState("");
  const [failedRefreshes, setFailedRefreshes] = useState(0);
  const refreshShown = useStableCallback((retryCards: boolean) => {
    if (tab.kind !== "source" || result?.sourceId !== tab.source.id) return;
    const sourceState = sourceStates[tab.source.id] ?? defaultRemoteSourceViewState;
    const seq = ++requestSeq.current;
    const failed = () => {
      if (seq === requestSeq.current) setFailedRefreshes((count) => count + 1);
    };
    api
      .listRemoteSourceWorks(
        tab.source.id,
        result.page,
        sourceState.pageSize,
        query,
        remoteLibrarySort(sort),
        direction,
        randomSeed,
        inlineRecommendations,
        undefined,
        recommendationSessionId,
        retryCards,
      )
      .then((loaded) => {
        if (loaded.status !== "ok") failed();
        else if (seq === requestSeq.current) setResult(loaded);
      })
      .catch(failed);
  });
  const cardMetadata = visible && result?.status === "ok" ? result.cardMetadata : undefined;
  const metadataPending = cardMetadata?.pending ?? 0;
  const metadataRetryAt = metadataPending === 0 && cardMetadata?.failed ? cardMetadata.retryAt : undefined;
  const metadataKey = `${result?.sourceId ?? 0}:${result?.page ?? 0}:${query}`;
  useEffect(() => {
    if (isLoading) return;
    let timer: number;
    if (metadataPending > 0) {
      const now = Date.now();
      cardProgress.current = trackCardFill(cardProgress.current, metadataKey, metadataPending, now);
      const delay = cardRefreshDelay(cardProgress.current, now);
      if (delay === null) {
        setStalledKey(metadataKey);
        return;
      }
      // A page shown again after it stalled starts over.
      setStalledKey((key) => (key === metadataKey ? "" : key));
      timer = window.setTimeout(() => refreshShown(false), delay);
    } else if (metadataRetryAt !== undefined) {
      cardProgress.current = null;
      // Every read brings a new pause end, so the same one again means the last read failed.
      const askedBefore = pauseAskedFor.current === metadataRetryAt;
      timer = window.setTimeout(
        () => {
          pauseAskedFor.current = metadataRetryAt;
          refreshShown(true);
        },
        cardPauseDelay(metadataRetryAt, Date.now(), askedBefore),
      );
    } else {
      cardProgress.current = null;
      pauseAskedFor.current = undefined;
      return;
    }
    return () => window.clearTimeout(timer);
  }, [isLoading, failedRefreshes, metadataKey, metadataPending, metadataRetryAt, refreshShown, result]);
  const cardFill: RemoteCardFill = {
    state: cardMetadata,
    stalled: metadataPending > 0 && stalledKey === metadataKey,
    retry: () => {
      cardProgress.current = null;
      setStalledKey("");
      refreshShown(true);
    },
  };

  const patchWork = (
    primaryCode: string,
    patch: Partial<Pick<RemoteWork, "workId" | "favorite" | "listeningStatus">>,
  ) => {
    setResult((current) =>
      current
        ? {
            ...current,
            works: current.works.map((item) => (item.primaryCode === primaryCode ? { ...item, ...patch } : item)),
          }
        : current,
    );
  };

  return {
    result,
    loadError,
    isLoading,
    cardFill,
    loadNow,
    /** The request effect leaves the next control change to a `loadNow` that already covers it. */
    skipNextLoad: () => {
      skipNextEffect.current = true;
    },
    patchWork,
  };
}
