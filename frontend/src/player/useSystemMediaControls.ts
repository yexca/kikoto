import { useCallback, useEffect, type RefObject } from "react";

import { useOfflineSwitch } from "@/hooks/useOfflineDownloads";
import { assetURL } from "@/lib/api";
import { createEffectScope } from "@/lib/effectScope";
import { addNativeMediaListeners, stopNativeMedia, supportsNativeMedia, updateNativeMedia } from "@/lib/nativeMedia";
import { addNativeOutputLostListener } from "@/lib/nativePrivacy";
import { useOriginalFileNames } from "@/lib/originalFileNames";

import type { PlaybackSeekPreferences } from "./playbackPreferences";
import { NATIVE_MEDIA_POSITION_INTERVAL_MS } from "./playerProgress";
import { bindMediaSessionActions, type PlayerRemoteControls } from "./playerRemoteControls";
import { playerTrackArtist } from "./playerTrackArtist";
import { playerTrackTitle } from "./playerTrackTitle";
import type { PlayerTrack } from "./playerTypes";
import { systemMediaCover, systemMediaDetails, useMediaSessionContent } from "./systemMediaPrivacy";
import type { PlaybackRefs } from "./usePlaybackEngine";

function absoluteAssetURL(path: string) {
  const url = assetURL(path);
  return url ? new URL(url, window.location.href).href : "";
}

/**
 * The Android media notification. Track and control changes update it
 * immediately; while playing, the position is recalibrated on an interval
 * instead of on every clock tick.
 */
export function useNativeMediaBridge({
  refs,
  controlsRef,
  currentTrack,
  isPlaying,
  duration,
  durationLocationId,
  playbackRate,
  canPrevious,
  canNext,
  seekPreferences,
}: {
  refs: PlaybackRefs;
  controlsRef: RefObject<PlayerRemoteControls>;
  currentTrack: PlayerTrack | null;
  isPlaying: boolean;
  duration: number;
  durationLocationId: number | null;
  playbackRate: number;
  canPrevious: boolean;
  canNext: boolean;
  seekPreferences: PlaybackSeekPreferences;
}) {
  useEffect(() => {
    if (!supportsNativeMedia()) return;
    const scope = createEffectScope();
    scope.listen(
      () =>
        addNativeMediaListeners({
          onControl: (event) => {
            const controls = controlsRef.current;
            switch (event.command) {
              case "play":
                controls.play();
                break;
              case "pause":
                controls.pause();
                break;
              case "previous":
                controls.previous();
                break;
              case "next":
                controls.next();
                break;
              case "seekBackward":
                controls.seekBackward();
                break;
              case "seekForward":
                controls.seekForward();
                break;
              case "seekTo":
                controls.seekTo((event.positionMs ?? 0) / 1000);
                break;
            }
          },
        }),
      (remove) => remove(),
    );
    return scope.cancel;
  }, [controlsRef]);

  const { seekBackwardSeconds, seekForwardSeconds } = seekPreferences;
  const [originalNames] = useOriginalFileNames();
  const { manualOffline } = useOfflineSwitch();
  const syncNativeMedia = useCallback(() => {
    if (!supportsNativeMedia() || !currentTrack) return;
    const currentMediaDuration = durationLocationId === currentTrack.locationId ? duration : 0;
    const durationSeconds = [
      currentMediaDuration,
      currentTrack.durationSeconds,
      currentTrack.progress?.durationSeconds,
    ].find((value): value is number => typeof value === "number" && Number.isFinite(value) && value > 0);
    const durationMs = durationSeconds ? Math.floor(durationSeconds * 1000) : 0;
    const positionSeconds = refs.audioRef.current?.currentTime ?? 0;
    const positionMs = Math.min(Math.max(0, Math.floor(positionSeconds * 1000)), durationMs || Number.MAX_SAFE_INTEGER);
    void updateNativeMedia({
      title: playerTrackTitle(currentTrack, originalNames) || currentTrack.workTitle || "Kikoto",
      artist: playerTrackArtist(currentTrack) || "Kikoto",
      album: currentTrack.workTitle || currentTrack.workCode || "Kikoto",
      coverUrl: absoluteAssetURL(systemMediaCover(currentTrack, manualOffline)),
      playing: isPlaying,
      positionMs,
      durationMs,
      playbackRate,
      canPrevious,
      canNext,
      seekBackwardSeconds,
      seekForwardSeconds,
    });
  }, [
    canNext,
    canPrevious,
    currentTrack,
    duration,
    durationLocationId,
    isPlaying,
    manualOffline,
    originalNames,
    playbackRate,
    refs,
    seekBackwardSeconds,
    seekForwardSeconds,
  ]);
  // Seeks report their new position without waiting for the next interval.
  refs.nativeMediaSyncRef.current = syncNativeMedia;

  useEffect(() => {
    if (!supportsNativeMedia()) return;
    if (!currentTrack) {
      void stopNativeMedia();
      return;
    }
    syncNativeMedia();
  }, [currentTrack, syncNativeMedia]);

  useEffect(() => {
    if (!supportsNativeMedia() || !currentTrack || !isPlaying) return;
    const interval = window.setInterval(syncNativeMedia, NATIVE_MEDIA_POSITION_INTERVAL_MS);
    return () => window.clearInterval(interval);
  }, [currentTrack, isPlaying, syncNativeMedia]);

  useEffect(
    () => () => {
      void stopNativeMedia();
    },
    [],
  );
}

/**
 * The browser Media Session (lock screen, headset keys, OS media overlay),
 * also used by the iOS shell. A native build with its own media notification
 * owns these controls instead.
 */
export function useBrowserMediaSession({
  controlsRef,
  currentTrack,
  isPlaying,
  currentTime,
  duration,
  playbackRate,
}: {
  controlsRef: RefObject<PlayerRemoteControls>;
  currentTrack: PlayerTrack | null;
  isPlaying: boolean;
  currentTime: number;
  duration: number;
  playbackRate: number;
}) {
  const content = useMediaSessionContent();
  const [originalNames] = useOriginalFileNames();
  const { manualOffline } = useOfflineSwitch();
  const details = currentTrack ? systemMediaDetails(currentTrack, content, originalNames, manualOffline) : null;
  const title = details?.title ?? "";
  const artist = details?.artist ?? "";
  const album = details?.album ?? "";
  const coverPath = details?.coverUrl ?? "";
  const hasTrack = details !== null;

  useEffect(() => {
    if (supportsNativeMedia() || !("mediaSession" in navigator)) return;
    return bindMediaSessionActions(navigator.mediaSession, () => controlsRef.current);
  }, [controlsRef]);

  // The iOS shell reports a lost audio output, such as disconnected
  // headphones, so playback pauses instead of moving to the speaker.
  useEffect(() => {
    const scope = createEffectScope();
    scope.listen(
      () => addNativeOutputLostListener(() => controlsRef.current.pause()),
      (remove) => remove(),
    );
    return scope.cancel;
  }, [controlsRef]);

  useEffect(() => {
    if (supportsNativeMedia() || !("mediaSession" in navigator)) return;
    const coverUrl = absoluteAssetURL(coverPath);
    navigator.mediaSession.metadata = hasTrack
      ? new MediaMetadata({
          title,
          artist,
          album,
          artwork: coverUrl ? [{ src: coverUrl }] : [],
        })
      : null;
  }, [album, artist, coverPath, hasTrack, title]);

  useEffect(() => {
    if (supportsNativeMedia() || !("mediaSession" in navigator)) return;
    navigator.mediaSession.playbackState = isPlaying ? "playing" : "paused";
    if (duration > 0 && Number.isFinite(duration) && currentTime >= 0 && currentTime <= duration) {
      try {
        navigator.mediaSession.setPositionState({
          duration,
          playbackRate,
          position: Math.min(currentTime, duration),
        });
      } catch {
        // Position state support varies across browsers.
      }
    }
  }, [isPlaying, currentTime, duration, playbackRate]);
}
