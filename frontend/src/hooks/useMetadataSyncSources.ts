import { useEffect, useState } from "react";

import { api, type LibrarySource } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

/** Uses the public capability list; metadata operators need no settings access. */
export function useMetadataSyncSources(enabled = true) {
  const [sources, setSources] = useState<LibrarySource[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!enabled) return;
    return startLoad((signal) => api.listLibrarySources(signal), {
      onSuccess: (result) => {
        setSources(result);
        setError(null);
      },
      onError: setError,
    });
  }, [enabled, revision]);
  return { sources, error, retry: () => setRevision((value) => value + 1) };
}
