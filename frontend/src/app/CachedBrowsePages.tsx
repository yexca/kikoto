import { Suspense, useEffect, useLayoutEffect, useRef, useState } from "react";

import {
  browsePages,
  circlesPage,
  creatorWorksPage,
  favoritesPage,
  isCachedBrowsePage,
  libraryPage,
  type CachedBrowsePage,
} from "@/app/browsePageChunks";
import { RouteLoading } from "@/app/RouteLoading";
import { whenIdle } from "@/app/whenIdle";
import { pageHomeLocation } from "@/app/workspaceNavigation";
import { PageActiveProvider } from "@/components/pageHeader";
import type { AppPage } from "@/lib/appRoutes";
import { historyScrollY, restoreCurrentHistoryScroll } from "@/lib/browserHistory";
import { WorkDetailPage } from "@/pages/WorkDetailPage";

const LibraryPage = libraryPage.Component;
const FavoritesPage = favoritesPage.Component;
const CirclesPage = circlesPage.Component;
const CreatorWorksPage = creatorWorksPage.Component;

export function CachedBrowsePages({
  activePage,
  workDetailOpen,
  storageScope,
}: {
  activePage: AppPage | null;
  workDetailOpen: boolean;
  storageScope: string;
}) {
  // Work detail hides the page it was opened from and leaves it mounted. A page
  // first reached through a detail mounts once its own location is shown.
  const shownPage = workDetailOpen ? null : activePage;
  const [visitedPages, setVisitedPages] = useState<readonly CachedBrowsePage[]>(() =>
    shownPage && isCachedBrowsePage(shownPage) ? [shownPage] : [],
  );
  const pageToMount = shownPage && isCachedBrowsePage(shownPage) ? shownPage : null;
  const mountedPages = new Set(pageToMount ? [...visitedPages, pageToMount] : visitedPages);
  const detailActive = workDetailOpen && activePage !== null && activePage !== "not-found";
  const shownSurface = detailActive ? "work-detail" : shownPage;
  const previousSurface = useRef(shownSurface);

  useEffect(() => {
    if (!pageToMount) return;
    setVisitedPages((current) => (current.includes(pageToMount) ? current : [...current, pageToMount]));
  }, [pageToMount]);

  // Every browse page shares the window scroll position. A retained page already
  // has its content, so place the entry's scroll position before the first paint
  // instead of showing the previous page's offset and correcting it later.
  useLayoutEffect(() => {
    const previous = previousSurface.current;
    previousSurface.current = shownSurface;
    if (!pageToMount || previous === shownSurface || !visitedPages.includes(pageToMount)) return;
    restoreCurrentHistoryScroll(historyScrollY(window.history.state));
  }, [shownSurface, pageToMount, visitedPages]);

  useEffect(
    () =>
      whenIdle(() => {
        for (const component of Object.values(browsePages)) void component.preload().catch(() => {});
      }),
    [],
  );

  return (
    <>
      {/* One work detail serves every page; it stays mounted so opening a work is a route change, not a mount. */}
      <PageActiveProvider value={detailActive}>
        <WorkDetailPage
          active={detailActive}
          ownerPage={detailActive ? activePage : "library"}
          fallbackLocation={pageHomeLocation(detailActive ? activePage : "library", storageScope)}
        />
      </PageActiveProvider>
      {mountedPages.has("library") && (
        <div data-browse-page="library" hidden={shownPage !== "library"}>
          <PageActiveProvider value={shownPage === "library"}>
            <Suspense fallback={<RouteLoading />}>
              <LibraryPage active={shownPage === "library"} />
            </Suspense>
          </PageActiveProvider>
        </div>
      )}
      {mountedPages.has("favorites") && (
        <div data-browse-page="favorites" hidden={shownPage !== "favorites"}>
          <PageActiveProvider value={shownPage === "favorites"}>
            <Suspense fallback={<RouteLoading />}>
              <FavoritesPage active={shownPage === "favorites"} />
            </Suspense>
          </PageActiveProvider>
        </div>
      )}
      {mountedPages.has("circles") && (
        <div data-browse-page="circles" hidden={shownPage !== "circles"}>
          <PageActiveProvider value={shownPage === "circles"}>
            <Suspense fallback={<RouteLoading />}>
              <CirclesPage active={shownPage === "circles"} />
            </Suspense>
          </PageActiveProvider>
        </div>
      )}
      {mountedPages.has("voice-actors") && (
        <div data-browse-page="voice-actors" hidden={shownPage !== "voice-actors"}>
          <PageActiveProvider value={shownPage === "voice-actors"}>
            <Suspense fallback={<RouteLoading />}>
              <CreatorWorksPage kind="voice" active={shownPage === "voice-actors"} />
            </Suspense>
          </PageActiveProvider>
        </div>
      )}
    </>
  );
}
