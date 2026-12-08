import { useState } from "react";

import { assetURL } from "@/lib/api";

/**
 * The asset URL of `path` for one load of a media element. It is built once
 * per path and key, so a media ticket that arrives or is renewed later never
 * changes the URL of a source already loaded; a new key builds it again.
 */
export function useStableAssetURL(path: string | null, key: string | null) {
  const [built, setBuilt] = useState(() => ({ path, key, url: path ? assetURL(path) : null }));
  if (built.path === path && built.key === key) return built.url;
  const next = { path, key, url: path ? assetURL(path) : null };
  setBuilt(next);
  return next.url;
}
