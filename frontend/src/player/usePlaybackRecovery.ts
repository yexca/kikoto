import { useCallback, useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { useTranslation } from "react-i18next";

import { useToast } from "@/components/ui/toast";
import { assetURL } from "@/lib/api";
import {
  carriesMediaTicket,
  mayRenewRefusedTicket,
  mediaTicketOf,
  refreshMediaTicket,
  withTicket,
  type MediaTicketRenewal,
} from "@/lib/mediaTicket";
import { manualOfflineOn } from "@/lib/offlineSwitch";
import { reportUnansweredRequest } from "@/lib/serverReachability";
import { originalFileNamesShown } from "@/lib/originalFileNames";

import { audioSourceCheckURL, forgetAudioSource } from "./audioPlaybackSource";
import { supportsCompatibilityPlayback } from "./playerTrackMedia";
import { playerTrackTitle } from "./playerTrackTitle";
import { probePlaybackStorageOffline, type PlaybackStorageOfflineCode } from "./playbackStorageOffline";
import type { PlayerTrack } from "./playerTypes";
import {
  applyTrackLocation,
  createTrackLocationFailureState,
  recordTrackLocationFailure,
  resetTrackLocationFailures,
} from "./trackLocations";
import type { PlaybackEngine } from "./usePlaybackEngine";
import type { PlaybackModeChange, PlaybackModeChangeOptions } from "./usePlaybackMode";

/**
 * Handles a failed source: a file on an offline library or storage pool pauses
 * with a notice that says so, when source fallback is enabled a missing file
 * moves to the item's next location, a file the server reads that the browser
 * cannot decode plays converted on its own in automatic mode and offers
 * automatic mode back in direct mode, and a track with no usable location
 * stops with a retry action.
 */
export function usePlaybackRecovery(
  engine: PlaybackEngine,
  {
    setQueue,
    flushProgress,
    setPlaybackMode,
    sourceFallback,
  }: {
    setQueue: Dispatch<SetStateAction<PlayerTrack[]>>;
    flushProgress: () => void;
    setPlaybackMode: (change: PlaybackModeChange, options?: PlaybackModeChangeOptions) => void;
    sourceFallback: boolean;
  },
) {
  const { t } = useTranslation();
  const toast = useToast();
  const { refs, currentTrack, carriedPlaybackPosition, reloadPlayback, setIsBuffering, updatePlayingState } = engine;
  const [locationFailures] = useState(createTrackLocationFailureState);
  // The track location whose media ticket was last renewed after a failure, and when.
  const ticketRenewal = useRef<MediaTicketRenewal | null>(null);
  const currentQueueItemId = currentTrack?.queueItemId;
  const currentMediaItemId = currentTrack?.mediaItemId;

  const resetLocationFailures = useCallback(() => resetTrackLocationFailures(locationFailures), [locationFailures]);

  useEffect(() => {
    resetTrackLocationFailures(locationFailures);
    ticketRenewal.current = null;
  }, [currentMediaItemId, currentQueueItemId, locationFailures]);

  /** Stops on the failed track with a notice whose action reloads it from the position it reached. */
  const stopWithRetry = useCallback(
    (activeTrack: PlayerTrack, instanceKey: string, message: string, kind: "warning" | "error", unanswered = false) => {
      refs.sourceLoadingRef.current = false;
      updatePlayingState(false);
      const failureSequence = refs.playbackErrorSequenceRef.current;
      toast.notify({
        kind,
        message,
        persistent: true,
        ...(unanswered ? { afterOutage: "show" as const } : {}),
        actionLabel: t("common.retry"),
        onAction: () => {
          if (
            refs.currentPlaybackInstanceKeyRef.current !== instanceKey ||
            refs.playbackErrorSequenceRef.current !== failureSequence
          )
            return;
          resetTrackLocationFailures(locationFailures);
          if (activeTrack.queueItemId) {
            refs.pendingPlaybackStartRef.current = {
              queueItemId: activeTrack.queueItemId,
              positionSeconds: carriedPlaybackPosition(),
            };
          }
          reloadPlayback();
          updatePlayingState(true);
        },
      });
    },
    [carriedPlaybackPosition, locationFailures, refs, reloadPlayback, t, toast, updatePlayingState],
  );

  /** The disk holding the file is not mounted: another location would only hide that, so playback pauses. */
  const pauseForOfflineStorage = useCallback(
    (failedTrack: PlayerTrack, instanceKey: string, code: PlaybackStorageOfflineCode) => {
      if (refs.currentPlaybackInstanceKeyRef.current !== instanceKey) return;
      const activeTrack = refs.currentTrackRef.current;
      if (!activeTrack || activeTrack.locationId !== failedTrack.locationId) return;
      stopWithRetry(activeTrack, instanceKey, t(`libraryOffline.${code}`), "warning");
    },
    [refs, stopWithRetry, t],
  );

  const switchAfterLocationFailure = useCallback(
    (failedTrack: PlayerTrack, instanceKey: string | null, unanswered: boolean) => {
      if (!instanceKey || refs.currentPlaybackInstanceKeyRef.current !== instanceKey) return;
      const activeTrack = refs.currentTrackRef.current;
      if (!activeTrack || activeTrack.locationId !== failedTrack.locationId) return;
      const carryPosition = () => {
        if (!activeTrack.queueItemId) return;
        refs.pendingPlaybackStartRef.current = {
          queueItemId: activeTrack.queueItemId,
          positionSeconds: carriedPlaybackPosition(),
        };
      };
      const result = recordTrackLocationFailure(activeTrack, locationFailures, { allowFallback: sourceFallback });
      if (result.kind === "ignored") {
        refs.sourceLoadingRef.current = false;
        updatePlayingState(false);
        return;
      }
      if (result.kind === "terminal") {
        stopWithRetry(
          activeTrack,
          instanceKey,
          t("player.playbackFailed", { title: playerTrackTitle(activeTrack, originalFileNamesShown()) }),
          "error",
          unanswered,
        );
        return;
      }
      const nextLocation = result.location;
      flushProgress();
      carryPosition();
      refs.playbackGenerationRef.current += 1;
      refs.playbackErrorSequenceRef.current += 1;
      refs.sourceLoadingRef.current = true;
      setQueue((items) =>
        items.map((item, index) =>
          index === refs.currentIndexRef.current && item.locationId === activeTrack.locationId
            ? applyTrackLocation(item, nextLocation)
            : item,
        ),
      );
      updatePlayingState(true);
      toast.notify({
        kind: "warning",
        message: t("player.sourceFailed", {
          source:
            nextLocation.sourceName ||
            t(`player.locationTypes.${nextLocation.locationType}`, { defaultValue: nextLocation.locationType }),
        }),
        ...(unanswered ? { afterOutage: "drop" as const } : {}),
      });
    },
    [
      carriedPlaybackPosition,
      flushProgress,
      locationFailures,
      refs,
      setQueue,
      sourceFallback,
      stopWithRetry,
      t,
      toast,
      updatePlayingState,
    ],
  );

  const handlePlaybackError = useCallback(() => {
    const failedTrack = refs.currentTrackRef.current;
    const instanceKey = refs.currentPlaybackInstanceKeyRef.current;
    const audio = refs.audioRef.current;
    if (!failedTrack || !instanceKey || !audio) return;
    const sequence = refs.playbackErrorSequenceRef.current;
    refs.playbackErrorAbortRef.current?.abort();
    const controller = new AbortController();
    refs.playbackErrorAbortRef.current = controller;
    let timedOut = false;
    const timeout = window.setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, 3_000);
    // An HLS playlist played through Media Source Extensions has a blob: source;
    // the check then asks with the media ticket its sections carry, which may
    // be older than the one held now.
    const elementSource = audio.currentSrc.startsWith("blob:") ? "" : audio.currentSrc;
    const playbackMode = refs.playbackModeRef.current;
    // A playlist or a prepared file is already a conversion, which converting again would repeat.
    const convertedSource =
      refs.loadedSourceDeliveryRef.current !== null && refs.loadedSourceDeliveryRef.current !== "direct";
    const sourceURL =
      elementSource ||
      withTicket(
        assetURL(audioSourceCheckURL(failedTrack, playbackMode)),
        mediaTicketOf(refs.loadedSourceURLRef.current),
      );
    const wasPlaying = refs.isPlayingRef.current;
    // A retry asks the server again rather than reuse a decision that just failed.
    forgetAudioSource(failedTrack, playbackMode);
    refs.sourceLoadingRef.current = false;
    setIsBuffering(false);
    updatePlayingState(false);

    void (async () => {
      let status: number | null = null;
      let alreadyTranscoded = false;
      let offline: PlaybackStorageOfflineCode | null = null;
      try {
        if (typeof fetch === "function" && !manualOfflineOn()) {
          const response = await fetch(sourceURL, {
            method: "HEAD",
            credentials: "include",
            cache: "no-store",
            headers: { Accept: "*/*" },
            signal: controller.signal,
          });
          status = response.status;
          alreadyTranscoded = response.headers.get("X-Kikoto-Playback-Delivery") === "transcoded";
          if (status === 409) offline = await probePlaybackStorageOffline(sourceURL, controller.signal);
        }
      } catch {
        if (controller.signal.aborted && !timedOut) return;
      } finally {
        window.clearTimeout(timeout);
      }
      if (
        sequence !== refs.playbackErrorSequenceRef.current ||
        refs.currentPlaybackInstanceKeyRef.current !== instanceKey
      )
        return;
      refs.playbackErrorAbortRef.current = null;
      // A media ticket the server no longer accepts, after a restart or an
      // expiry, is renewed and the track loads again where it was. A track
      // refused again straight after its renewal goes on to the usual handling.
      const ticketKey = `${failedTrack.queueItemId ?? failedTrack.mediaItemId}:${failedTrack.locationId}`;
      if (status === 401 && carriesMediaTicket(sourceURL) && mayRenewRefusedTicket(ticketRenewal.current, ticketKey)) {
        ticketRenewal.current = { source: ticketKey, at: Date.now() };
        const renewed = await refreshMediaTicket({ force: true });
        if (
          sequence !== refs.playbackErrorSequenceRef.current ||
          refs.currentPlaybackInstanceKeyRef.current !== instanceKey
        )
          return;
        if (renewed) {
          if (failedTrack.queueItemId) {
            refs.pendingPlaybackStartRef.current = {
              queueItemId: failedTrack.queueItemId,
              positionSeconds: carriedPlaybackPosition(),
            };
          }
          reloadPlayback();
          if (wasPlaying) updatePlayingState(true);
          return;
        }
      }
      if (offline) {
        pauseForOfflineStorage(failedTrack, instanceKey, offline);
        return;
      }
      if (status === 404) {
        switchAfterLocationFailure(failedTrack, instanceKey, false);
        return;
      }
      // The status bar reports an outage; the notices below only repeat it.
      const unanswered = status === null && !manualOfflineOn();
      if (unanswered) reportUnansweredRequest();
      const outage = unanswered ? { afterOutage: "drop" as const } : {};
      if (supportsCompatibilityPlayback(failedTrack) && !alreadyTranscoded && !convertedSource) {
        const title = playerTrackTitle(failedTrack, originalFileNamesShown());
        // The file itself failed in automatic mode: this track plays converted.
        if (playbackMode === "auto") {
          setPlaybackMode({ mode: "compatible", scope: "track" }, { resume: wasPlaying, afterFailure: true });
          toast.notify({ kind: "info", message: t("player.compatibilityFallback", { title }), ...outage });
          return;
        }
        if (playbackMode === "direct") {
          toast.notify({
            kind: "error",
            message: t("player.trackFailed", { title }),
            ...(unanswered ? { afterOutage: "show" as const } : {}),
            actionLabel: t("player.playbackModes.auto"),
            onAction: () => {
              if (refs.currentPlaybackInstanceKeyRef.current !== instanceKey) return;
              setPlaybackMode({ mode: "auto" }, { resume: true });
            },
          });
          return;
        }
      }
      switchAfterLocationFailure(failedTrack, instanceKey, unanswered);
    })();
  }, [
    carriedPlaybackPosition,
    pauseForOfflineStorage,
    refs,
    reloadPlayback,
    setIsBuffering,
    setPlaybackMode,
    switchAfterLocationFailure,
    t,
    toast,
    updatePlayingState,
  ]);

  // play() rejections reach the handler through the engine, which is created first.
  refs.playbackErrorHandlerRef.current = handlePlaybackError;

  return { handlePlaybackError, resetLocationFailures };
}
