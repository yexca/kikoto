import { useState } from "react";

import { deviceKey, localStore } from "@/lib/clientStorage";

export type RecordViewMode = "grid" | "list";

const viewModeStorageKey = deviceKey("kikoto:records-view");

function readRecordViewMode(): RecordViewMode {
  return localStore.read(viewModeStorageKey) === "list" ? "list" : "grid";
}

/** How a folder's subfolders, videos, and photos are drawn; a per-device preference. */
export function useRecordViewMode() {
  const [viewMode, setViewMode] = useState<RecordViewMode>(readRecordViewMode);
  const update = (next: RecordViewMode) => {
    setViewMode(next);
    // The view still switches for this visit when storage is unavailable.
    localStore.write(viewModeStorageKey, next);
  };
  return [viewMode, update] as const;
}
