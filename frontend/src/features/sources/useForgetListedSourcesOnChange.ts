import { useEffect, useRef } from "react";

import { forgetListedSources } from "@/components/work-card/listedSources";
import type { FileSource } from "@/lib/api";

/**
 * Which sources can list a work, and how current their lists are: the sources
 * present, whether each is enabled, and when each DLTree sync last completed.
 */
function listingSignature(sources: FileSource[]) {
  return sources
    .map((source) => `${source.id}:${source.enabled}:${source.sourceType}:${source.sync?.lastSuccessAt ?? ""}`)
    .join("|");
}

/**
 * Work cards keep "Listed in" answers for a while. Adding, enabling, disabling,
 * or deleting a source, or a DLTree sync that finishes in the background, makes
 * those answers stale, so cards ask again.
 */
export function useForgetListedSourcesOnChange(sources: FileSource[]) {
  const signature = listingSignature(sources);
  const seen = useRef(signature);
  useEffect(() => {
    if (seen.current === signature) return;
    seen.current = signature;
    forgetListedSources();
  }, [signature]);
}
