import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";

import { api } from "@/lib/api";
import type { StorageKey } from "@/lib/clientStorage";
import { currentClientStorageScope, type ClientPrincipalID } from "@/lib/clientStorageScope";
import { startLoad } from "@/lib/effectScope";
import { offlineAudioURL, offlineDownloadsReady, offlineTrackCoverURL } from "@/lib/offlineStore";

import { discardObsoletePlayerState, loadPersistedQueue, persistQueue } from "./playerPersistence";
import {
  keepPlayingTrackLocation,
  restoredQueueStart,
  restoreQueueFromDownloads,
  revalidatePersistedQueue,
} from "./playerQueueRestore";
import type { PlayerTrack, PlayMode, SleepTimerState } from "./playerTypes";
import type { PlaybackEngine } from "./usePlaybackEngine";

type RestoredPlayerQueue = ReturnType<typeof loadPersistedQueue>;

/** Reads the persisted queue once, before the first render uses it as initial state. */
export function useRestoredPlayerQueue(queueStorageKey: StorageKey, obsoleteProgressStorageKey: StorageKey) {
  const restoredRef = useRef<RestoredPlayerQueue | null>(null);
  if (restoredRef.current === null) {
    discardObsoletePlayerState(obsoleteProgressStorageKey);
    restoredRef.current = loadPersistedQueue(queueStorageKey);
  }

  useEffect(() => {
    discardObsoletePlayerState(obsoleteProgressStorageKey);
  }, [obsoleteProgressStorageKey]);

  return restoredRef.current;
}

/**
 * Refreshes a restored queue against the library once after startup, in one
 * request however long the queue is. The result
 * is dropped if the listener already changed the queue, and the restored item
 * continues its Resume cursor unless the listener has already acted on it.
 * Offline, the downloads on this device decide what can play instead.
 * Returns whether the refresh is still running: until it ends, the restored
 * item does not have its saved position yet.
 */
export function useRestoredQueueRevalidation(
  restored: RestoredPlayerQueue,
  engine: PlaybackEngine,
  setQueue: Dispatch<SetStateAction<PlayerTrack[]>>,
  setCurrentIndex: Dispatch<SetStateAction<number>>,
  offline: boolean,
  principalID: ClientPrincipalID,
) {
  const offlineAtStart = useRef(offline ? currentClientStorageScope(principalID) : null);
  const [isRestoring, setIsRestoring] = useState(restored.queue.length > 0);
  const { refs, invalidatePlaybackRequests, requestStartPosition, setEndedQueueItemId, setRestoredAtStart } = engine;

  // Every dependency is fixed for the provider's lifetime, so this runs once after startup.
  useEffect(() => {
    const restoredTracks = restored.queue;
    if (restoredTracks.length === 0) return;
    const offlineScope = offlineAtStart.current;
    const savedItemId = restoredTracks[restored.currentIndex]?.queueItemId;
    return startLoad(
      async () => {
        if (offlineScope) await offlineDownloadsReady();
        const refreshed = offlineScope
          ? restoreQueueFromDownloads(restoredTracks, offlineAudioURL, offlineTrackCoverURL)
          : await revalidatePersistedQueue(restoredTracks, api.resolvePlaybackQueue);
        const start = await restoredQueueStart(refreshed, savedItemId, offlineScope);
        return { refreshed, start };
      },
      {
        onSuccess: ({ refreshed, start }) => {
          const current = refs.queueRef.current;
          if (
            current.length !== restoredTracks.length ||
            current.some((track, index) => track.queueItemId !== restoredTracks[index]?.queueItemId)
          )
            return;
          const currentQueueItemID = current[refs.currentIndexRef.current]?.queueItemId;
          // An item the listener has started keeps playing from where it is.
          const playbackStarted =
            refs.isPlayingRef.current ||
            (refs.listenerIntentInstanceRef.current !== null &&
              refs.listenerIntentInstanceRef.current === refs.currentPlaybackInstanceKeyRef.current);
          const validated = playbackStarted
            ? keepPlayingTrackLocation(refreshed, current[refs.currentIndexRef.current])
            : refreshed;
          const resume = !playbackStarted && currentQueueItemID === savedItemId ? start : null;
          const selectedId = resume?.queueItemId ?? currentQueueItemID;
          const validatedIndex = Math.max(
            0,
            validated.findIndex((track) => track.queueItemId === selectedId),
          );
          if (resume && resume.positionSeconds > 0) {
            refs.pendingPlaybackStartRef.current = resume;
            refs.restoredMediaItemRef.current = null;
            requestStartPosition();
            setRestoredAtStart(false);
          }
          if (resume && validated[validatedIndex]?.progress?.completed) setEndedQueueItemId(resume.queueItemId);
          invalidatePlaybackRequests();
          setQueue(validated);
          setCurrentIndex(validatedIndex);
        },
        onSettled: () => setIsRestoring(false),
      },
      { reloadAfterOutage: true },
    );
  }, [
    invalidatePlaybackRequests,
    refs,
    requestStartPosition,
    restored,
    setCurrentIndex,
    setEndedQueueItemId,
    setQueue,
    setRestoredAtStart,
  ]);
  return isRestoring;
}

/** Persists the recordable part of the queue and the listener's playback choices. */
export function usePersistPlayerQueue({
  storageKey,
  queue,
  currentIndex,
  mode,
  playbackRate,
  sleepTimer,
}: {
  storageKey: StorageKey;
  queue: PlayerTrack[];
  currentIndex: number;
  mode: PlayMode;
  playbackRate: number;
  sleepTimer: SleepTimerState;
}) {
  useEffect(() => {
    const persistentQueue = queue
      .filter((track) => track.mediaItemId > 0 && track.progressRecordable)
      .map((track) => ({ ...track, progress: null }));
    const currentQueueItemId = queue[currentIndex]?.queueItemId ?? "";
    const persistedCurrentIndex = Math.max(
      0,
      persistentQueue.findIndex((track) => track.queueItemId === currentQueueItemId),
    );
    persistQueue(storageKey, {
      version: 1,
      queue: persistentQueue,
      currentIndex: persistedCurrentIndex,
      mode,
      playbackRate,
      sleepTimer,
    });
  }, [queue, currentIndex, mode, playbackRate, storageKey, sleepTimer]);
}
