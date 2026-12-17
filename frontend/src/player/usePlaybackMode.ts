import { useCallback, useEffect, useRef, useState } from "react";

import type { StorageKey } from "@/lib/clientStorage";

import { loadPersistedPlaybackMode, persistPlaybackMode } from "./playerPersistence";
import { supportsCompatibilityPlayback } from "./playerTrackMedia";
import type { PlaybackMode, PlaybackModeScope, PlayerTrack } from "./playerTypes";
import type { PlaybackEngine } from "./usePlaybackEngine";

/**
 * The listener's playback mode and what it applies to. `target` names the
 * track or queue session a "track" or "queue" choice belongs to. `afterFailure`
 * marks a choice the player made itself after the automatic source failed.
 */
type PlaybackModeChoice = {
  mode: PlaybackMode;
  scope: PlaybackModeScope;
  target: string | null;
  afterFailure: boolean;
};

export type PlaybackModeChange = { mode?: PlaybackMode; scope?: PlaybackModeScope };
export type PlaybackModeChangeOptions = { resume?: boolean; afterFailure?: boolean };

function createPlaybackSessionID() {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return crypto.randomUUID();
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

function playbackModeTrackKey(track: PlayerTrack | null) {
  return track ? (track.queueItemId ?? `media:${track.mediaItemId}:${track.workCode}`) : null;
}

function restoredChoice(storageKey: StorageKey): PlaybackModeChoice {
  const mode = loadPersistedPlaybackMode(storageKey);
  return { mode, scope: mode === "auto" ? "track" : "always", target: null, afterFailure: false };
}

/**
 * The playback mode of files the server reads (local, cached, and Record
 * files). A mode other than "auto" lasts for one track, one queue session, or
 * always; only "always" is persisted. A new queue ends a "track" or "queue"
 * choice, and moving to another track ends a "track" choice.
 */
export function usePlaybackMode(storageKey: StorageKey, engine: PlaybackEngine) {
  const { refs, currentTrack, carriedPlaybackPosition, cancelPlaybackErrorCheck, updatePlayingState } = engine;
  const [choice, setChoice] = useState<PlaybackModeChoice>(() => restoredChoice(storageKey));
  const [loadedKey, setLoadedKey] = useState(storageKey);
  const [initialQueueSession] = useState(createPlaybackSessionID);
  const queueSessionRef = useRef(initialQueueSession);
  const choiceRef = useRef(choice);
  const storageKeyRef = useRef(storageKey);
  choiceRef.current = choice;

  const trackKey = playbackModeTrackKey(currentTrack);
  const scopeLoaded = loadedKey === storageKey;
  const queueWide =
    scopeLoaded &&
    choice.mode !== "auto" &&
    (choice.scope === "always" || (choice.scope === "queue" && choice.target === queueSessionRef.current));
  const applies = queueWide || (scopeLoaded && choice.scope === "track" && choice.target === trackKey);
  const currentPlaybackMode: PlaybackMode =
    applies && supportsCompatibilityPlayback(currentTrack) ? choice.mode : "auto";
  refs.playbackModeRef.current = currentPlaybackMode;

  const commit = useCallback((next: PlaybackModeChoice) => {
    choiceRef.current = next;
    setChoice(next);
  }, []);

  const setPlaybackMode = useCallback(
    (change: PlaybackModeChange, options: PlaybackModeChangeOptions = {}) => {
      const track = refs.currentTrackRef.current;
      const current = choiceRef.current;
      const mode = change.mode ?? current.mode;
      const scope = change.scope ?? current.scope;
      if (mode !== "auto" && scope !== "always" && !track) return;
      const target =
        mode === "auto" || scope === "always"
          ? null
          : scope === "track"
            ? playbackModeTrackKey(track)
            : queueSessionRef.current;
      const nextMode = track && supportsCompatibilityPlayback(track) ? mode : "auto";
      if (nextMode !== refs.playbackModeRef.current && track?.queueItemId) {
        refs.pendingPlaybackStartRef.current = {
          queueItemId: track.queueItemId,
          positionSeconds: carriedPlaybackPosition(),
        };
      }
      commit({ mode, scope, target, afterFailure: Boolean(options.afterFailure) && mode !== "auto" });
      cancelPlaybackErrorCheck();
      if (options.resume && track) updatePlayingState(true);
    },
    [cancelPlaybackErrorCheck, carriedPlaybackPosition, commit, refs, updatePlayingState],
  );

  // A new queue starts a new session, so "track" and "queue" choices end with it.
  const resetTransientPlaybackMode = useCallback(() => {
    queueSessionRef.current = createPlaybackSessionID();
    const current = choiceRef.current;
    if (current.scope === "always" || current.mode === "auto") return;
    commit({ mode: "auto", scope: current.scope, target: null, afterFailure: false });
  }, [commit]);

  useEffect(() => {
    if (storageKeyRef.current !== storageKey) {
      storageKeyRef.current = storageKey;
      commit(restoredChoice(storageKey));
      setLoadedKey(storageKey);
      return;
    }
    persistPlaybackMode(storageKey, choice.mode, choice.scope);
  }, [choice.mode, choice.scope, commit, loadedKey, storageKey]);

  useEffect(() => {
    if (choice.mode === "auto" || choice.scope !== "track" || choice.target === trackKey) return;
    commit({ mode: "auto", scope: "track", target: null, afterFailure: false });
  }, [choice.mode, choice.scope, choice.target, commit, trackKey]);

  return {
    /** The mode the listener chose, shown by the player's options. */
    playbackMode: choice.mode,
    playbackModeScope: choice.scope,
    /** The mode the current track plays in: "auto" where the choice does not reach it. */
    currentPlaybackMode,
    /** Whether the player chose the current mode itself after the automatic source failed. */
    playbackModeAfterFailure: choice.afterFailure && currentPlaybackMode !== "auto",
    /** The mode the next queued item plays in, where the server reads it. */
    queueWidePlaybackMode: queueWide ? choice.mode : ("auto" as PlaybackMode),
    setPlaybackMode,
    resetTransientPlaybackMode,
  };
}
