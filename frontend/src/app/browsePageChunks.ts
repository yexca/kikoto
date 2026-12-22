import { memo, type ComponentType } from "react";

import type { AppPage } from "@/lib/appRoutes";
import { preloadableComponent } from "@/lib/preloadableComponent";

// A workspace that stays hidden skips renders driven by the shell; the active
// workspace, and one being shown or hidden, render normally. Context updates
// still reach hidden workspaces.
function renderOnlyWhileActive<Props extends { active?: boolean }>(Page: ComponentType<Props>) {
  return memo(Page, (previous, next) => previous.active === false && next.active === false);
}

// Browse workspaces share the bottom navigation, so their chunks are preloaded
// once the shell is idle, and the current location's workspace as soon as the
// app loads, instead of suspending on the first render or tap.
export const libraryPage = preloadableComponent(() =>
  import("@/pages/LibraryPage").then((module) => renderOnlyWhileActive(module.LibraryPage)),
);
export const favoritesPage = preloadableComponent(() =>
  import("@/pages/FavoritesPage").then((module) => renderOnlyWhileActive(module.FavoritesPage)),
);
export const circlesPage = preloadableComponent(() =>
  import("@/pages/CirclesPage").then((module) => renderOnlyWhileActive(module.CirclesPage)),
);
export const creatorWorksPage = preloadableComponent(() =>
  import("@/pages/CreatorWorksPage").then((module) => renderOnlyWhileActive(module.CreatorWorksPage)),
);

const cachedBrowsePages = ["library", "favorites", "circles", "voice-actors"] as const;
export type CachedBrowsePage = (typeof cachedBrowsePages)[number];
export const browsePages: Record<CachedBrowsePage, { preload: () => Promise<unknown> }> = {
  library: libraryPage,
  favorites: favoritesPage,
  circles: circlesPage,
  "voice-actors": creatorWorksPage,
};

export function isCachedBrowsePage(page: AppPage): page is CachedBrowsePage {
  return cachedBrowsePages.includes(page as CachedBrowsePage);
}
