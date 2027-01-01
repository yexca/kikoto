import React, { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";

import { useAuth } from "@/auth/AuthProvider";
import { accountKey } from "@/lib/clientStorage";

import { audioElementEventProps } from "./audioElementEvents";
import type { LyricsChoice } from "./lyricsMatching";
import { nextAutoAdvanceIndex } from "./nextTrackPreload";
import {
  OBSOLETE_PLAYER_PROGRESS_STORAGE_BASE_KEY,
  PLAYBACK_MODE_STORAGE_BASE_KEY,
  PLAYER_QUEUE_STORAGE_BASE_KEY,
} from "./playerPersistence";
import type { PlayerRemoteControls } from "./playerRemoteControls";
import { supportsCompatibilityPlayback } from "./playerTrackMedia";
import type {
  LyricsPreferenceTarget,
  PlaybackMode,
  PlaybackModeScope,
  PlayerTrack,
  PlayMode,
  QueueSnapshot,
  QueueStart,
  SleepTimerState,
} from "./playerTypes";
import { usePlaybackMode, type PlaybackModeChange, type PlaybackModeChangeOptions } from "./usePlaybackMode";
import { useLoudnessNormalization, useLoudnessNormalizationMode } from "./useLoudnessNormalization";
import { usePlaybackEngine } from "./usePlaybackEngine";
import { usePlaybackProgress } from "./usePlaybackProgress";
import { usePlaybackRecovery } from "./usePlaybackRecovery";
import { usePlaybackSourcePreferences } from "./usePlaybackSourcePreferences";
import { usePlaybackSource } from "./usePlaybackSource";
import { usePlayerKeyboardShortcuts } from "./usePlayerKeyboardShortcuts";
import { usePlayerQueueActions } from "./usePlayerQueueActions";
import { usePersistPlayerQueue, useRestoredPlayerQueue, useRestoredQueueRevalidation } from "./usePlayerQueueStorage";
import { useQueueDisplayNameRefresh } from "./useQueueDisplayNameRefresh";
import { usePlaybackSeekPreferences, usePlayerSeeking } from "./usePlayerSeeking";
import { useRemoteStreamCaching } from "./useRemoteStreamCaching";
import { useSleepRewindPreference, useSleepTimer } from "./useSleepTimer";
import { SpeakerPlaybackDialog } from "./SpeakerPlaybackDialog";
import { useSpeakerPlaybackGuard } from "./useSpeakerPlaybackGuard";
import { useBrowserMediaSession, useNativeMediaBridge } from "./useSystemMediaControls";

export { lyricsPreferenceKey, preferredLyricsMediaItemID } from "./lyricsPreference";
export type {
  DockMode,
  LyricsPreferenceTarget,
  PlaybackMode,
  PlaybackModeScope,
  PlayerTrack,
  PlayerTrackLocation,
  PlayMode,
  QueueSnapshot,
  QueueStart,
  SleepTimerState,
} from "./playerTypes";

type PlayerContextValue = {
  queue: PlayerTrack[];
  currentIndex: number;
  currentTrack: PlayerTrack | null;
  isPlaying: boolean;
  isBuffering: boolean;
  duration: number;
  playbackRate: number;
  sleepTimer: SleepTimerState;
  mode: PlayMode;
  /** Plays tracks from one of them; the current queue itself moves there without loading again. */
  playQueue: (tracks: PlayerTrack[], locationId: number, start?: number | QueueStart) => void;
  selectTrack: (index: number) => void;
  togglePlay: () => void;
  /** Plays the current track from where it stands. */
  play: () => void;
  pause: () => void;
  next: () => void;
  previous: () => void;
  seekBy: (seconds: number) => void;
  seekTo: (seconds: number) => void;
  seekBackward: () => void;
  seekForward: () => void;
  seekBackwardSeconds: number;
  seekForwardSeconds: number;
  cyclePlaybackRate: () => void;
  setPlaybackRate: (rate: number) => void;
  /** The playback mode the listener chose and what it applies to. */
  playbackMode: PlaybackMode;
  playbackModeScope: PlaybackModeScope;
  /** The mode the current track plays in; "auto" where the choice does not reach it. */
  currentPlaybackMode: PlaybackMode;
  /** Whether the player chose the current mode itself after the automatic source failed. */
  playbackModeAfterFailure: boolean;
  /** How the current source is delivered: the file itself, a conversion, or null before it is decided. */
  currentPlaybackDelivery: "file" | "converted" | null;
  setPlaybackMode: (change: PlaybackModeChange, options?: PlaybackModeChangeOptions) => void;
  playNext: (track: PlayerTrack) => void;
  appendQueue: (tracks: PlayerTrack[]) => void;
  moveQueueItem: (queueItemId: string, direction: -1 | 1) => void;
  moveQueueItemTo: (queueItemId: string, targetIndex: number) => void;
  removeQueueItem: (queueItemId: string) => void;
  /** Removes several queue items at once, as removing each in turn would. */
  removeQueueItems: (queueItemIds: Iterable<string>) => void;
  clearQueue: () => void;
  /** The queue, its current item, and where playback stands, to put back with restoreQueue. */
  queueSnapshot: () => QueueSnapshot;
  /** Puts back a queue from queueSnapshot, paused at its item and position. */
  restoreQueue: (snapshot: QueueSnapshot) => void;
  /** Whether the Compact bar opens the current video instead of the full view, as after it shrank into the bar. */
  opensVideo: boolean;
  setVideoCollapsed: (collapsed: boolean) => void;
  /** Ends a video that took over from its sound here, where it stopped. */
  closeVideo: (locationId: number, positionSeconds: number) => void;
  /** Calls back with the position each time the current track starts to sound, also after a seek; returns the way to stop. */
  onSoundStart: (listener: (positionSeconds: number) => void) => () => void;
  selectLocation: (locationId: number) => void;
  /** Whether this account lets the Now Playing source label switch locations. */
  sourceSwitchingEnabled: boolean;
  setSleepTimerMinutes: (minutes: number, finishCurrentTrack: boolean) => void;
  setSleepFinishCurrentTrack: (enabled: boolean) => void;
  clearSleepTimer: () => void;
  /** Minutes to rewind within the current track when the sleep timer stops playback. */
  sleepRewindMinutes: number;
  setSleepRewindMinutes: (minutes: number) => void;
  cycleMode: () => void;
  setMode: (mode: PlayMode) => void;
  lyricsPreferenceOverrides: Record<string, number | null>;
  changeLyricsChoice: (target: LyricsPreferenceTarget, choice: LyricsChoice | null) => Promise<void>;
  /** Sets the listener's lyrics timing offset for a track, in milliseconds. */
  changeLyricsOffset: (target: LyricsPreferenceTarget, offsetMs: number) => void;
};

const PlayerContext = createContext<PlayerContextValue | null>(null);

// The playback clock changes several times a second while audio plays. It has
// its own context so components that only need controls or track state do not
// re-render on every time update; read it from the smallest leaf that shows it.
type PlayerTimeContextValue = {
  currentTime: number;
  sleepRemainingSeconds: number;
};

const PlayerTimeContext = createContext<PlayerTimeContextValue | null>(null);
type LibraryPlayerContextValue = {
  currentTrack: PlayerTrack | null;
  isPlaying: boolean;
  /** Playback stopped at the end of the current track, so the track has nothing left to continue. */
  playbackEnded: boolean;
  /** The queue saved in this browser is still refreshing, and its current track has no saved position yet. */
  isRestoringQueue: boolean;
  /** The restored queue would start its current track at the beginning, and has not played since. */
  restoredAtStart: boolean;
  currentLocationId: number | null;
  currentPlaybackKey: string | null;
  playQueue: (tracks: PlayerTrack[], locationId: number, start?: number | QueueStart) => void;
  playNext: (track: PlayerTrack) => void;
  appendQueue: (tracks: PlayerTrack[]) => void;
  lyricsPreferenceOverrides: Record<string, number | null>;
  changeLyricsChoice: (target: LyricsPreferenceTarget, choice: LyricsChoice | null) => Promise<void>;
};

const LibraryPlayerContext = createContext<LibraryPlayerContextValue | null>(null);

export const PLAYBACK_RATES = [0.75, 1, 1.25, 1.5, 2];

export function PlayerProvider({ children }: { children: React.ReactNode }) {
  const auth = useAuth();
  const principalID = auth.user?.id ?? null;
  const playerQueueStorageKey = accountKey(PLAYER_QUEUE_STORAGE_BASE_KEY, principalID);
  const obsoletePlayerProgressStorageKey = accountKey(OBSOLETE_PLAYER_PROGRESS_STORAGE_BASE_KEY, principalID);
  const playbackModeStorageKey = accountKey(PLAYBACK_MODE_STORAGE_BASE_KEY, principalID);

  const restoredQueue = useRestoredPlayerQueue(playerQueueStorageKey, obsoletePlayerProgressStorageKey);
  const [queue, setQueue] = useState<PlayerTrack[]>(restoredQueue.queue);
  const [currentIndex, setCurrentIndex] = useState(restoredQueue.currentIndex);
  const [playbackRate, setPlaybackRateState] = useState(restoredQueue.playbackRate);
  const [mode, setMode] = useState<PlayMode>(restoredQueue.mode);
  const seekPreferences = usePlaybackSeekPreferences(principalID);
  const sourcePreferences = usePlaybackSourcePreferences(principalID);

  const engine = usePlaybackEngine(queue, currentIndex);
  const {
    refs,
    audioElementKey,
    currentTrack,
    currentPlaybackKey,
    isPlaying,
    isBuffering,
    playbackEnded,
    restoredAtStart,
    currentTime,
    duration,
    durationLocationId,
    updatePlayingState,
  } = engine;
  const {
    playbackMode,
    playbackModeScope,
    currentPlaybackMode,
    playbackModeAfterFailure,
    queueWidePlaybackMode,
    setPlaybackMode,
    resetTransientPlaybackMode,
  } = usePlaybackMode(playbackModeStorageKey, engine);
  const { saveProgress, flushProgress, checkpointProgress } = usePlaybackProgress(
    engine,
    Boolean(auth.user) && !auth.demoMode && auth.hasPermission("playback:use"),
    Boolean(auth.user) && !auth.demoMode && auth.hasPermission("playback:use"),
    principalID,
    auth.offline,
  );
  const { sleepRewindMinutes, setSleepRewindMinutes } = useSleepRewindPreference(principalID);
  const {
    sleepTimer,
    sleepRemainingSeconds,
    setSleepTimerMinutes,
    setSleepFinishCurrentTrack,
    clearSleepTimer,
    stopForSleepTimer,
  } = useSleepTimer({
    initialSleepTimer: restoredQueue.sleepTimer,
    engine,
    rewindMinutes: sleepRewindMinutes,
    checkpointProgress,
  });
  const isRestoringQueue = useRestoredQueueRevalidation(
    restoredQueue,
    engine,
    setQueue,
    setCurrentIndex,
    auth.offline,
    principalID,
  );
  useQueueDisplayNameRefresh(engine.refs.queueRef, setQueue);
  usePersistPlayerQueue({
    storageKey: playerQueueStorageKey,
    queue,
    currentIndex,
    mode,
    playbackRate,
    sleepTimer,
  });

  const nextTrackIndex = nextAutoAdvanceIndex(currentIndex, queue.length, mode);
  const nextTrack = nextTrackIndex === null || sleepTimer?.waitingForTrackEnd ? null : (queue[nextTrackIndex] ?? null);
  const { currentSourceDelivery } = usePlaybackSource(engine, {
    playbackMode: currentPlaybackMode,
    playbackRate,
    nextTrack,
    nextTrackMode: supportsCompatibilityPlayback(nextTrack) ? queueWidePlaybackMode : "auto",
  });
  const currentPlaybackDelivery =
    currentSourceDelivery === null ? null : currentSourceDelivery === "direct" ? "file" : "converted";
  // After the source hook, so the element already holds the current source.
  const loudnessMode = useLoudnessNormalizationMode(principalID);
  const standbyAudio = useLoudnessNormalization(engine, loudnessMode, nextTrack);
  useRemoteStreamCaching(currentTrack, auth.demoMode, {
    cacheLocation: auth.hasPermission("remote:fetch"),
    cacheRemoteWork: auth.hasPermission("remote:fetch") && auth.hasPermission("remote:track"),
  });
  const { handlePlaybackError, resetLocationFailures } = usePlaybackRecovery(engine, {
    setQueue,
    flushProgress,
    sourceFallback: sourcePreferences.sourceFallback,
    setPlaybackMode,
  });
  const { seekTo, seekBy, seekBackward, seekForward } = usePlayerSeeking(engine, seekPreferences);
  const {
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
    opensVideo,
    setVideoCollapsed,
    closeVideo,
    selectLocation,
  } = usePlayerQueueActions({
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
  });
  const onSoundStart = useCallback(
    (listener: (positionSeconds: number) => void) => {
      const listeners = refs.soundStartListenersRef.current;
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    [refs],
  );

  const hasTrack = currentTrack !== null;
  const play = useCallback(
    () => updatePlayingState((value) => (hasTrack ? true : value)),
    [hasTrack, updatePlayingState],
  );
  const pause = useCallback(() => updatePlayingState(false), [updatePlayingState]);
  const speakerGuard = useSpeakerPlaybackGuard({ refs, play });
  const togglePlay = useCallback(
    () => updatePlayingState((value) => (hasTrack ? !value : false)),
    [hasTrack, updatePlayingState],
  );
  const cyclePlaybackRate = useCallback(
    () => setPlaybackRateState((value) => PLAYBACK_RATES[(PLAYBACK_RATES.indexOf(value) + 1) % PLAYBACK_RATES.length]),
    [],
  );
  const setPlaybackRate = useCallback((rate: number) => {
    if (PLAYBACK_RATES.includes(rate)) setPlaybackRateState(rate);
  }, []);
  const cycleMode = useCallback(
    () => setMode((value) => (value === "order" ? "loop" : value === "loop" ? "single" : "order")),
    [],
  );

  // System controls are registered once and resolve the latest controls when an action arrives.
  const remoteControls: PlayerRemoteControls = { play, pause, previous, next, seekBackward, seekForward, seekTo };
  const remoteControlsRef = useRef(remoteControls);
  useEffect(() => {
    remoteControlsRef.current = remoteControls;
  });
  useNativeMediaBridge({
    refs,
    controlsRef: remoteControlsRef,
    currentTrack,
    isPlaying,
    duration,
    durationLocationId,
    playbackRate,
    canPrevious: currentIndex > 0 || mode === "loop",
    canNext: currentIndex < queue.length - 1 || mode === "loop",
    seekPreferences,
  });
  useBrowserMediaSession({
    controlsRef: remoteControlsRef,
    currentTrack,
    isPlaying,
    currentTime,
    duration,
    playbackRate,
  });
  usePlayerKeyboardShortcuts({ hasTrack, togglePlay, seekBackward, seekForward });

  const audioEvents = audioElementEventProps(engine, {
    queueLength: queue.length,
    currentIndex,
    setCurrentIndex,
    mode,
    sleepTimer,
    stopForSleepTimer,
    saveProgress,
    onError: handlePlaybackError,
  });

  const { seekBackwardSeconds, seekForwardSeconds } = seekPreferences;
  const sourceSwitchingEnabled = sourcePreferences.sourceSwitching;
  const value = useMemo<PlayerContextValue>(
    () => ({
      queue,
      currentIndex,
      currentTrack,
      isPlaying,
      isBuffering,
      duration,
      playbackRate,
      sleepTimer,
      mode,
      playbackMode,
      playbackModeScope,
      currentPlaybackMode,
      playbackModeAfterFailure,
      currentPlaybackDelivery,
      setPlaybackMode,
      playQueue,
      selectTrack,
      togglePlay,
      play,
      pause,
      next,
      previous,
      seekBy,
      seekTo,
      seekBackward,
      seekForward,
      seekBackwardSeconds,
      seekForwardSeconds,
      cyclePlaybackRate,
      setPlaybackRate,
      playNext,
      appendQueue,
      moveQueueItem,
      moveQueueItemTo,
      removeQueueItem,
      removeQueueItems,
      clearQueue,
      queueSnapshot,
      restoreQueue,
      opensVideo,
      setVideoCollapsed,
      closeVideo,
      onSoundStart,
      selectLocation,
      sourceSwitchingEnabled,
      setSleepTimerMinutes,
      setSleepFinishCurrentTrack,
      clearSleepTimer,
      sleepRewindMinutes,
      setSleepRewindMinutes,
      cycleMode,
      setMode,
      lyricsPreferenceOverrides,
      changeLyricsChoice,
      changeLyricsOffset,
    }),
    [
      queue,
      currentIndex,
      currentTrack,
      isPlaying,
      isBuffering,
      duration,
      playbackRate,
      sleepTimer,
      mode,
      playbackMode,
      playbackModeScope,
      currentPlaybackMode,
      playbackModeAfterFailure,
      currentPlaybackDelivery,
      setPlaybackMode,
      playQueue,
      selectTrack,
      togglePlay,
      play,
      pause,
      next,
      previous,
      seekBy,
      seekTo,
      seekBackward,
      seekForward,
      seekBackwardSeconds,
      seekForwardSeconds,
      cyclePlaybackRate,
      setPlaybackRate,
      playNext,
      appendQueue,
      moveQueueItem,
      moveQueueItemTo,
      removeQueueItem,
      removeQueueItems,
      clearQueue,
      queueSnapshot,
      restoreQueue,
      opensVideo,
      setVideoCollapsed,
      closeVideo,
      onSoundStart,
      selectLocation,
      sourceSwitchingEnabled,
      setSleepTimerMinutes,
      setSleepFinishCurrentTrack,
      clearSleepTimer,
      sleepRewindMinutes,
      setSleepRewindMinutes,
      cycleMode,
      lyricsPreferenceOverrides,
      changeLyricsChoice,
      changeLyricsOffset,
    ],
  );
  const timeValue = useMemo<PlayerTimeContextValue>(
    () => ({ currentTime, sleepRemainingSeconds }),
    [currentTime, sleepRemainingSeconds],
  );
  const libraryValue = useMemo<LibraryPlayerContextValue>(
    () => ({
      currentTrack,
      isPlaying,
      playbackEnded,
      isRestoringQueue,
      restoredAtStart,
      currentLocationId: currentTrack?.locationId ?? null,
      currentPlaybackKey,
      playQueue,
      playNext,
      appendQueue,
      lyricsPreferenceOverrides,
      changeLyricsChoice,
    }),
    [
      currentPlaybackKey,
      currentTrack,
      isPlaying,
      playbackEnded,
      isRestoringQueue,
      restoredAtStart,
      playQueue,
      playNext,
      appendQueue,
      lyricsPreferenceOverrides,
      changeLyricsChoice,
    ],
  );

  return (
    <LibraryPlayerContext.Provider value={libraryValue}>
      <PlayerContext.Provider value={value}>
        <PlayerTimeContext.Provider value={timeValue}>{children}</PlayerTimeContext.Provider>
        {/* The player element stays first; the standby element takes its place when replaced. */}
        <audio key={audioElementKey} ref={refs.audioRef} preload="metadata" {...audioEvents} />
        {standbyAudio && <audio key={audioElementKey + 1} ref={refs.standbyAudioRef} preload="none" />}
        {speakerGuard.confirming && (
          <SpeakerPlaybackDialog onCancel={speakerGuard.cancel} onConfirm={speakerGuard.confirm} />
        )}
      </PlayerContext.Provider>
    </LibraryPlayerContext.Provider>
  );
}

export function usePlayer() {
  const value = useContext(PlayerContext);
  if (!value) {
    throw new Error("usePlayer must be used inside PlayerProvider");
  }
  return value;
}

/** The playback clock; changes several times a second while audio plays. */
export function usePlayerTime() {
  const value = useContext(PlayerTimeContext);
  if (!value) {
    throw new Error("usePlayerTime must be used inside PlayerProvider");
  }
  return value;
}

export function useLibraryPlayer() {
  const value = useContext(LibraryPlayerContext);
  if (!value) {
    throw new Error("useLibraryPlayer must be used inside PlayerProvider");
  }
  return value;
}
