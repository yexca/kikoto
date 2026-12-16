import { useEffect, useSyncExternalStore } from "react";

import {
  offlineDownloadsSnapshot,
  refreshOfflineDownloads,
  subscribeOfflineDownloads,
  supportsOfflineDownloads,
  type OfflineWorkState,
} from "@/lib/offlineStore";
import { offlineSwitchSnapshot, subscribeOfflineSwitch } from "@/lib/offlineSwitch";

/** The works downloaded to this device and their running downloads; empty outside the Android shell. */
export function useOfflineDownloads() {
  const snapshot = useSyncExternalStore(subscribeOfflineDownloads, offlineDownloadsSnapshot);
  const supported = supportsOfflineDownloads();
  useEffect(() => {
    if (supported && !offlineDownloadsSnapshot().loaded) void refreshOfflineDownloads();
  }, [supported]);
  return { supported, ...snapshot };
}

/** The device's offline switches: offline mode turned on by hand, reading downloads online, and offline mode now. */
export function useOfflineSwitch() {
  return useSyncExternalStore(subscribeOfflineSwitch, offlineSwitchSnapshot);
}

/** The download of one work on this device, if there is one. */
export function useOfflineWork(primaryCode: string | null | undefined) {
  const { works } = useOfflineDownloads();
  if (!primaryCode) return null;
  const code = primaryCode.toUpperCase();
  return works.find((work) => work.primaryCode.toUpperCase() === code) ?? null;
}

function workState(primaryCode: string | null | undefined) {
  if (!primaryCode) return null;
  const code = primaryCode.toUpperCase();
  return offlineDownloadsSnapshot().works.find((work) => work.primaryCode.toUpperCase() === code)?.state ?? null;
}

/**
 * The download state of one work, for views that list many works: a view
 * renders again only when that work's state changes, not on every progress
 * report.
 */
export function useOfflineWorkState(primaryCode: string | null | undefined): OfflineWorkState | null {
  const state = useSyncExternalStore(subscribeOfflineDownloads, () => workState(primaryCode));
  const supported = supportsOfflineDownloads();
  useEffect(() => {
    if (supported && !offlineDownloadsSnapshot().loaded) void refreshOfflineDownloads();
  }, [supported]);
  return state;
}
