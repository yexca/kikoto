import { useCallback, useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { useTranslation } from "react-i18next";

import { currentPlaybackOrigin } from "@/lib/playingWorkNavigation";
import { toastFromError, useToast } from "@/components/ui/toast";
import { useStableCallback } from "@/hooks/useStableCallback";
import { api } from "@/lib/api";

import type { LyricsChoice } from "./lyricsMatching";
import { isOnlyFromVideo, nextCollapsedVideo } from "./collapsedVideo";
import {
  applyLyricsChoiceToTrack,
  applyLyricsOffsetOverride,
  applyLyricsPreferenceOverride,
  clampLyricsOffset,
  lyricsPreferenceKey,
  lyricsPreferencePersists,
} from "./lyricsPreference";
import { normalizePlaybackStartPosition } from "./playbackStart";
import { withQueueIdentity } from "./playbackIdentity";
import type {
  CollapsedVideo,
  LyricsPreferenceTarget,
  PlayerTrack,
  PlayMode,
  QueueSnapshot,
  QueueStart,
} from "./playerTypes";
import { moveQueueItemToIndex, removeQueueItemsById, stepQueueIndex } from "./queueOrder";
import { switchTrackLocation } from "./trackLocations";
import type { PlaybackEngine } from "./usePlaybackEngine";

const LYRICS_OFFSET_SAVE_DELAY_MS = 700;

/**
 * Queue and lyrics-preference operations. Every operation keeps a stable
 * identity and reads the latest queue state, so a caller that registered one
 * earlier (a context consumer, a system media control) never acts on a stale
 * queue, index, or play mode.
 */
export function usePlayerQueueActions({
  engine,
  queue,
  setQueue,
  currentIndex,
  setCurrentIndex,
  mode,
  flushProgress,
  resetLocationFailures,
  resetTransientPlaybackMode,
  clearSleepTimer,
  seekTo,
}: {
  engine: PlaybackEngine;
  queue: PlayerTrack[];
  setQueue: Dispatch<SetStateAction<PlayerTrack[]>>;
  currentIndex: number;
  setCurrentIndex: Dispatch<SetStateAction<number>>;
  mode: PlayMode;
  flushProgress: () => void;
  resetLocationFailures: () => void;
  resetTransientPlaybackMode: () => void;
  clearSleepTimer: () => void;
  seekTo: (seconds: number) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const {
    refs,
    currentTrack,
    carriedPlaybackPosition,
    invalidatePlaybackRequests,
    requestStartPosition,
    setEndedQueueItemId,
    setRestoredAtStart,
    updatePlayingState,
  } = engine;
  // Set while the queue came from a video player that shrank into the Compact bar.
  const [collapsedVideo, setCollapsedVideo] = useState<CollapsedVideo | null>(null);
  const [lyricsPreferenceOverrides, setLyricsPreferenceOverrides] = useState<Record<string, number | null>>({});
  const lyricsPreferenceOverridesRef = useRef(lyricsPreferenceOverrides);
  lyricsPreferenceOverridesRef.current = lyricsPreferenceOverrides;
  // Offsets changed in this session, by preference key; page data loaded
  // earlier may still carry the previous value.
  const lyricsOffsetOverridesRef = useRef<Record<string, number>>({});
  const lyricsOffsetSaveTimersRef = useRef<Record<string, number>>({});

  const prepareTrack = (track: PlayerTrack) =>
    withQueueIdentity(
      applyLyricsOffsetOverride(
        applyLyricsPreferenceOverride(
          track.originPage ? track : { ...track, ...currentPlaybackOrigin() },
          lyricsPreferenceOverridesRef.current,
        ),
        lyricsOffsetOverridesRef.current,
      ),
    );

  /** The queue as it stands now, to put back later with restoreQueue. */
  const queueSnapshot = useStableCallback((): QueueSnapshot => ({
    queue,
    currentIndex,
    positionSeconds: carriedPlaybackPosition(),
    collapsedVideo,
  }));

  /** Plays or pauses an item of the queue at a position; the source that is loaded only seeks. */
  const moveInQueue = (index: number, positionSeconds: number, playing: boolean) => {
    const track = queue[index];
    if (!track) return;
    const loaded =
      index === currentIndex &&
      refs.unappliedStartRef.current === null &&
      (refs.audioRef.current?.readyState ?? 0) >= HTMLMediaElement.HAVE_METADATA;
    if (loaded) {
      seekTo(positionSeconds);
    } else {
      if (index !== currentIndex) {
        flushProgress();
        invalidatePlaybackRequests();
      }
      refs.pendingPlaybackStartRef.current = track.queueItemId
        ? { queueItemId: track.queueItemId, positionSeconds: normalizePlaybackStartPosition(positionSeconds) }
        : null;
      setCurrentIndex(index);
      requestStartPosition();
    }
    updatePlayingState(playing);
  };

  /**
   * Plays tracks from one of them, at a position or as `from` describes. The
   * current queue itself moves to that track without loading it again.
   */
  const playQueue = useStableCallback((tracks: PlayerTrack[], locationId: number, from?: number | QueueStart) => {
    if (tracks.length === 0) return;
    const start: QueueStart = typeof from === "object" ? from : { positionSeconds: from ?? 0 };
    const playing = start.playing ?? true;
    if (start.sounding) refs.acceptSpeakerRef.current();
    setCollapsedVideo(
      start.collapsedVideo ? nextCollapsedVideo(collapsedVideo, tracks === queue ? null : queueSnapshot()) : null,
    );
    const queued = tracks === queue ? queue.findIndex((track) => track.locationId === locationId) : -1;
    if (queued >= 0) {
      moveInQueue(queued, start.positionSeconds, playing);
      return;
    }
    resetTransientPlaybackMode();
    invalidatePlaybackRequests();
    resetLocationFailures();
    flushProgress();
    const normalizedTracks = tracks.map(prepareTrack);
    const nextIndex = Math.max(
      0,
      normalizedTracks.findIndex((track) => track.locationId === locationId),
    );
    const startTrack = normalizedTracks[nextIndex];
    refs.pendingPlaybackStartRef.current = startTrack?.queueItemId
      ? {
          queueItemId: startTrack.queueItemId,
          positionSeconds: normalizePlaybackStartPosition(start.positionSeconds),
        }
      : null;
    setQueue(normalizedTracks);
    setCurrentIndex(nextIndex);
    if (!playing) {
      setEndedQueueItemId(null);
      setRestoredAtStart(false);
    }
    updatePlayingState(playing);
  });

  const selectTrack = useStableCallback((index: number) => {
    if (index < 0 || index >= queue.length) return;
    if (index !== currentIndex) {
      flushProgress();
      invalidatePlaybackRequests();
    }
    setCurrentIndex(index);
    updatePlayingState(true);
  });

  const step = (direction: -1 | 1) => {
    if (queue.length === 0) return;
    const nextIndex = stepQueueIndex(currentIndex, queue.length, mode, direction);
    if (nextIndex !== currentIndex) {
      flushProgress();
      invalidatePlaybackRequests();
    }
    setCurrentIndex(nextIndex);
    updatePlayingState(true);
  };
  const next = useStableCallback(() => step(1));
  const previous = useStableCallback(() => step(-1));

  const playNext = useStableCallback((track: PlayerTrack) => {
    const nextTrack = prepareTrack(track);
    setQueue((items) => {
      const nextItems = [...items];
      nextItems.splice(Math.min(items.length, currentIndex + 1), 0, nextTrack);
      return nextItems;
    });
  });

  const appendQueue = useStableCallback((tracks: PlayerTrack[]) => {
    if (tracks.length === 0) return;
    setQueue((items) => [...items, ...tracks.map(prepareTrack)]);
  });

  const moveQueueItemTo = useStableCallback((queueItemId: string, targetIndex: number) => {
    setQueue((items) => {
      const nextItems = moveQueueItemToIndex(items, queueItemId, targetIndex);
      if (nextItems === items) return items;
      const currentQueueItemId = items[currentIndex]?.queueItemId;
      if (currentQueueItemId) setCurrentIndex(nextItems.findIndex((item) => item.queueItemId === currentQueueItemId));
      return nextItems;
    });
  });

  const moveQueueItem = useStableCallback((queueItemId: string, direction: -1 | 1) => {
    const from = queue.findIndex((item) => item.queueItemId === queueItemId);
    const to = from + direction;
    if (from < 0 || to < 0 || to >= queue.length) return;
    moveQueueItemTo(queueItemId, to);
  });

  // The queue as the last removal left it. A render resets it to the
  // committed queue, so removals made before the next render, such as one per
  // deleted file, build on each other instead of on the same stale queue.
  const removalBaseRef = useRef({ queue, currentIndex });
  removalBaseRef.current = { queue, currentIndex };

  const removeQueueItems = useStableCallback((queueItemIds: Iterable<string>) => {
    const base = removalBaseRef.current;
    const ids = Array.from(queueItemIds);
    const removal = removeQueueItemsById(base.queue, base.currentIndex, ids);
    if (!removal) return;
    if (removal.removedCurrent) {
      flushProgress();
      invalidatePlaybackRequests();
    }
    removalBaseRef.current = { queue: removal.items, currentIndex: removal.currentIndex };
    const removedIds = new Set(ids);
    // A change queued in the same tick, such as an added item, is kept: the
    // removal applies to whatever queue that change left.
    setQueue((current) =>
      current === base.queue
        ? removal.items
        : current.filter((item) => !item.queueItemId || !removedIds.has(item.queueItemId)),
    );
    setCurrentIndex(removal.currentIndex);
    // Removing the playing item when it is last stops playback; the player
    // keeps showing the items that remain, with the new last one current.
    if (removal.stop) updatePlayingState(false);
  });

  const removeQueueItem = useStableCallback((queueItemId: string) => removeQueueItems([queueItemId]));

  const clearQueue = useStableCallback(() => {
    flushProgress();
    resetTransientPlaybackMode();
    invalidatePlaybackRequests();
    setQueue([]);
    setCurrentIndex(0);
    setCollapsedVideo(null);
    updatePlayingState(false);
    clearSleepTimer();
  });

  /** Puts back a queue from queueSnapshot, paused at its item and position. */
  const restoreQueue = useStableCallback((snapshot: QueueSnapshot) => {
    const track = snapshot.queue[snapshot.currentIndex];
    if (!track) {
      clearQueue();
      return;
    }
    setCollapsedVideo(snapshot.collapsedVideo);
    // The queue never changed, so its source stays loaded.
    if (snapshot.queue === queue) {
      moveInQueue(snapshot.currentIndex, snapshot.positionSeconds, false);
      return;
    }
    resetTransientPlaybackMode();
    invalidatePlaybackRequests();
    resetLocationFailures();
    flushProgress();
    refs.pendingPlaybackStartRef.current = track.queueItemId
      ? { queueItemId: track.queueItemId, positionSeconds: normalizePlaybackStartPosition(snapshot.positionSeconds) }
      : null;
    setQueue(snapshot.queue);
    setCurrentIndex(snapshot.currentIndex);
    updatePlayingState(false);
  });

  /** Says whether the Compact bar leads back to the video whose sound plays; playback goes on untouched. */
  const setVideoCollapsed = useStableCallback((collapsed: boolean) =>
    setCollapsedVideo(collapsed ? nextCollapsedVideo(collapsedVideo, null) : null),
  );

  /**
   * Ends a video that took over from its sound here. The queue the video
   * replaced when it shrank into the Compact bar comes back, unless files from
   * elsewhere have joined the queue since; otherwise the queue stays, paused
   * where the video stopped.
   */
  const closeVideo = useStableCallback((locationId: number, positionSeconds: number) => {
    const before = collapsedVideo?.before;
    if (before && isOnlyFromVideo(queue)) {
      restoreQueue(before);
      return;
    }
    setCollapsedVideo(null);
    const index = queue.findIndex((track) => track.locationId === locationId);
    if (index >= 0) moveInQueue(index, positionSeconds, false);
  });

  const selectLocation = useStableCallback((locationId: number) => {
    // Only a real switch reloads the source and consumes a start position.
    if (!currentTrack || !switchTrackLocation(currentTrack, locationId)) return;
    flushProgress();
    invalidatePlaybackRequests();
    if (currentTrack.queueItemId) {
      refs.pendingPlaybackStartRef.current = {
        queueItemId: currentTrack.queueItemId,
        positionSeconds: carriedPlaybackPosition(),
      };
    }
    resetLocationFailures();
    setQueue((items) =>
      items.map((item, index) => (index === currentIndex ? (switchTrackLocation(item, locationId) ?? item) : item)),
    );
  });

  const changeLyricsChoice = useCallback(
    async (target: LyricsPreferenceTarget, choice: LyricsChoice | null) => {
      const preferenceKey = lyricsPreferenceKey(target);
      setLyricsPreferenceOverrides((current) => {
        const nextOverrides = { ...current, [preferenceKey]: choice?.mediaItemId ?? null };
        lyricsPreferenceOverridesRef.current = nextOverrides;
        return nextOverrides;
      });
      setQueue((items) =>
        items.map((item) =>
          lyricsPreferenceKey(item) === preferenceKey ? applyLyricsChoiceToTrack(item, target, choice) : item,
        ),
      );

      if (!lyricsPreferencePersists(target)) return;
      try {
        if (choice && choice.mediaItemId > 0) {
          await api.setMediaLyricsPreference(target.mediaItemId, choice.mediaItemId);
        } else {
          await api.clearMediaLyricsPreference(target.mediaItemId);
        }
      } catch (error) {
        // The choice still applies in this session, so a failed save warns.
        toast.notify({ ...toastFromError(error, t("failure.lyricsChoice")), kind: "warning" });
      }
    },
    [setQueue, t, toast],
  );

  /**
   * Moves the track's lyrics timing for this listener. The queue follows at
   * once; a burst of adjustments is saved once it settles.
   */
  const changeLyricsOffset = useCallback(
    (target: LyricsPreferenceTarget, offsetMs: number) => {
      const preferenceKey = lyricsPreferenceKey(target);
      const offset = clampLyricsOffset(offsetMs);
      lyricsOffsetOverridesRef.current = { ...lyricsOffsetOverridesRef.current, [preferenceKey]: offset };
      setQueue((items) =>
        items.map((item) => (lyricsPreferenceKey(item) === preferenceKey ? { ...item, lyricsOffsetMs: offset } : item)),
      );
      if (!lyricsPreferencePersists(target)) return;
      const timers = lyricsOffsetSaveTimersRef.current;
      if (timers[preferenceKey] !== undefined) window.clearTimeout(timers[preferenceKey]);
      timers[preferenceKey] = window.setTimeout(() => {
        delete timers[preferenceKey];
        api.setMediaLyricsOffset(target.mediaItemId, offset).catch((error: unknown) => {
          // The timing still applies in this session, so a failed save warns.
          toast.notify({ ...toastFromError(error, t("player.lyricsTimingSaveFailed")), kind: "warning" });
        });
      }, LYRICS_OFFSET_SAVE_DELAY_MS);
    },
    [setQueue, t, toast],
  );

  useEffect(
    () => () => {
      for (const timer of Object.values(lyricsOffsetSaveTimersRef.current)) window.clearTimeout(timer);
    },
    [],
  );

  return {
    lyricsPreferenceOverrides,
    changeLyricsChoice,
    changeLyricsOffset,
    playQueue,
    selectTrack,
    next,
    previous,
    playNext,
    appendQueue,
    moveQueueItemTo,
    moveQueueItem,
    removeQueueItem,
    removeQueueItems,
    clearQueue,
    queueSnapshot,
    restoreQueue,
    opensVideo: collapsedVideo !== null,
    setVideoCollapsed,
    closeVideo,
    selectLocation,
  };
}
