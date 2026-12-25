import { useEffect, useRef, useState } from "react";

import { api, type CurrentUser, type FavoriteList } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

/**
 * The signed-in user's favorite lists, read once per user while the page is
 * active.
 */
export function useFavoriteLists({ active, user }: { active: boolean; user: CurrentUser | null }) {
  const principalID = user?.id ?? null;
  const [favoriteLists, setFavoriteLists] = useState<FavoriteList[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [loadError, setLoadError] = useState<unknown>(null);
  const [reloadToken, setReloadToken] = useState(0);
  const loadedFor = useRef<number | null>(null);

  useEffect(() => {
    if (!user) {
      loadedFor.current = null;
      setFavoriteLists([]);
      setLoadError(null);
      setIsLoading(false);
      return;
    }
    if (!active || loadedFor.current === principalID) return;
    setIsLoading(true);
    setLoadError(null);
    return startLoad((signal) => api.listFavoriteLists(signal), {
      onSuccess: (lists) => {
        loadedFor.current = principalID;
        setFavoriteLists(lists);
      },
      onError: setLoadError,
      onSettled: () => setIsLoading(false),
    });
  }, [active, user, principalID, reloadToken]);

  return {
    setFavoriteLists,
    isLoading,
    loadError,
    reload: () => setReloadToken((value) => value + 1),
    markedList: favoriteLists.find((list) => list.kind === "marked") ?? null,
    userLists: favoriteLists.filter((list) => list.kind !== "marked"),
  };
}
