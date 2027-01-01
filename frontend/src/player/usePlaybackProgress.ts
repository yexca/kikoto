import { useCallback, useEffect, useRef, useState } from "react";
import { api, type RecordProgress } from "@/lib/api";
import { apiSessionForPrincipal, apiSessionVersion } from "@/lib/apiSession";
import { localStore } from "@/lib/clientStorage";
import { currentClientStorageScope, type ClientPrincipalID } from "@/lib/clientStorageScope";

import { canPersistPlaybackProgress } from "./playbackStart";
import {
  RECORD_PROGRESS_SAVED_EVENT,
  RecordTrackProgressSaver,
  type RecordProgressSavedDetail,
} from "./recordTrackProgress";
import { useListeningSessionRecorder } from "./useListeningSessionRecorder";
import { usePlaybackReportScheduler } from "./usePlaybackReportScheduler";
import type { PlaybackEngine } from "./usePlaybackEngine";
import { videoResumeStorageKey, writeVideoResumePosition } from "./video/videoResume";

function writeRecordProgress(assetId: number, progress: RecordProgress) {
  void api
    .updateRecordProgress(assetId, progress)
    .then((result) => {
      // A save the server did not store leaves the tiles on the later one.
      if (result?.stored === false) return;
      const detail: RecordProgressSavedDetail = { assetId, progress };
      window.dispatchEvent(new CustomEvent(RECORD_PROGRESS_SAVED_EVENT, { detail }));
    })
    .catch(() => {
      // Progress is best effort; playback continues without it.
    });
}

/**
 * Captures eligible Resume checkpoints locally. HTTP cadence belongs to the
 * scheduler. A Record file saves its position to the Record library instead,
 * when the listener may play, and never enters listening history. The sound of
 * a work's video also moves the position its video player continues from,
 * which this browser keeps.
 */
export function usePlaybackProgress(
  engine: PlaybackEngine,
  canSaveRemotely: boolean,
  canSaveRecordProgress: boolean,
  principalID: ClientPrincipalID,
  offline = false,
) {
  const { refs, currentTrack, currentPlaybackInstanceKey, duration, durationLocationId, audioElementKey } = engine;
  const scope = canSaveRemotely ? currentClientStorageScope(principalID) : null;
  // Offline, the server has not confirmed the account, so its remembered
  // account records into its own scope and nothing is sent until it does.
  const session = offline ? apiSessionVersion() : apiSessionForPrincipal(principalID);
  const schedulerRef = usePlaybackReportScheduler(scope, session, principalID, offline);
  useListeningSessionRecorder(refs.audioRef, schedulerRef, scope, currentTrack, session, audioElementKey);
  const latestSaveRef = useRef<(completed: boolean, force?: boolean) => void>(() => {});
  const lastStageRef = useRef(0);
  const lastInstanceRef = useRef<string | null>(null);
  const [recordSaver] = useState(() => new RecordTrackProgressSaver(writeRecordProgress));

  const saveProgress = (completed: boolean, force = false) => {
    const audio = refs.audioRef.current;
    const scheduler = schedulerRef.current;
    const record = currentTrack?.record;
    if (!audio || !currentTrack) return;
    const reports = record
      ? canSaveRecordProgress
      : scheduler !== null && currentTrack.progressRecordable && currentTrack.mediaItemId > 0;
    const movesVideo = currentTrack.kind === "video" && !record;
    if (!reports && !movesVideo) return;
    if (currentPlaybackInstanceKey !== refs.currentPlaybackInstanceKeyRef.current) return;
    if (
      !canPersistPlaybackProgress(
        currentPlaybackInstanceKey,
        refs.restoredMediaItemRef.current,
        refs.listenerIntentInstanceRef.current,
      )
    )
      return;
    const now = performance.now();
    if (!force && lastInstanceRef.current === currentPlaybackInstanceKey && now - lastStageRef.current < 1000) return;
    const durationValue =
      [
        audio.duration,
        durationLocationId === currentTrack.locationId ? duration : null,
        currentTrack.durationSeconds,
        currentTrack.progress?.durationSeconds,
      ].find((value): value is number => typeof value === "number" && Number.isFinite(value) && value > 0) ?? null;
    const position = completed ? (durationValue ?? audio.currentTime) : audio.currentTime;
    if (!Number.isFinite(position) || position < 0) return;
    lastStageRef.current = now;
    lastInstanceRef.current = currentPlaybackInstanceKey;
    if (movesVideo) {
      const storageKey = videoResumeStorageKey(principalID);
      writeVideoResumePosition(localStore, storageKey, currentTrack.locationId, position, durationValue ?? 0);
    }
    if (!reports) return;
    if (record) {
      recordSaver.save(record.assetId, position, durationValue, completed, force);
      return;
    }
    if (!scheduler) return;
    scheduler.stageProgress(currentTrack.workId, {
      mediaItemId: currentTrack.mediaItemId,
      locationId: currentTrack.locationId,
      positionSeconds: position,
      durationSeconds: durationValue,
      completed,
    });
    if (force) scheduler.requestFlush();
  };
  latestSaveRef.current = saveProgress;
  const flushProgress = useCallback(() => latestSaveRef.current(false, true), []);
  const checkpointProgress = useCallback((completed: boolean) => latestSaveRef.current(completed, true), []);

  useEffect(() => {
    const hide = () => {
      flushProgress();
      schedulerRef.current?.hide();
    };
    const visibility = () => {
      if (document.visibilityState === "hidden") hide();
    };
    window.addEventListener("pagehide", hide);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.removeEventListener("pagehide", hide);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [flushProgress, schedulerRef]);
  return { saveProgress, flushProgress, checkpointProgress };
}
