import { useCallback, useEffect, useState } from "react";

import { isActiveRunStatus } from "@/features/workflows/runPresentation";
import { api, type FileSource, type FileSourcePresenceCheck } from "@/lib/api";
import { createEffectScope } from "@/lib/effectScope";

const busyPollMs = 4000;

/**
 * Each checkable remote source's latest library work check and next scheduled
 * one, read again every few seconds while a check is queued or running or a
 * DLTree source is syncing. Both record the source's health when they end,
 * so every read of the list is also handed to `onSources`.
 */
export function useSourcePresenceChecks(enabled: boolean, onSources?: (sources: FileSource[]) => void) {
  const [checks, setChecks] = useState<Record<number, FileSourcePresenceCheck>>({});
  const [syncing, setSyncing] = useState(false);
  const [revision, setRevision] = useState(0);
  const busy =
    syncing || Object.values(checks).some((check) => check.lastRun && isActiveRunStatus(check.lastRun.status));

  useEffect(() => {
    if (!enabled) return;
    const scope = createEffectScope();
    const load = () =>
      scope.load(() => api.listFileSources(), {
        onSuccess: (sources) => {
          setChecks(
            Object.fromEntries(
              sources.flatMap((source) => (source.presenceCheck ? [[source.id, source.presenceCheck] as const] : [])),
            ),
          );
          setSyncing(sources.some((source) => source.enabled && source.sync?.syncing));
          onSources?.(sources);
        },
      });
    load();
    const timer = busy ? window.setInterval(load, busyPollMs) : null;
    return () => {
      scope.cancel();
      if (timer !== null) window.clearInterval(timer);
    };
  }, [busy, enabled, onSources, revision]);

  const refresh = useCallback(() => setRevision((value) => value + 1), []);
  return { checks, refresh };
}
