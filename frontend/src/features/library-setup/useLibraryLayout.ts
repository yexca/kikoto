import { useEffect, useState } from "react";

import { api, type LibraryLayout } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

/** The saved library layout, loaded once enabled; the editor replaces it after each save. */
export function useLibraryLayout(enabled: boolean) {
  const [layout, setLayout] = useState<LibraryLayout | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!enabled) return;
    return startLoad((signal) => api.getLibraryLayout(signal), {
      onSuccess: (next) => {
        setLayout(next);
        setError(null);
      },
      onError: setError,
    });
  }, [attempt, enabled]);

  return { layout, error, setLayout, reload: () => setAttempt((value) => value + 1) };
}
