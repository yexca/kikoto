import { Preferences } from "@capacitor/preferences";

import {
  offlineDownloadsSnapshot,
  offlineDownloadsUnreadable,
  offlineOptions,
  refreshOfflineDownloads,
  setOfflineOptions,
  supportsOfflineDownloads,
} from "@/lib/offlineStore";
import { setOfflineModeActive } from "@/lib/offlineSwitch";
import { offlineUserKey, parseOfflineUserSnapshot, type OfflineUserSnapshot } from "@/lib/offlineUserSnapshot";
import { getStoredServerURL } from "@/lib/serverConfig";

// Whether the app can open, or opened, in offline mode: the stored server's
// user snapshot, the downloads, and the manual offline switch at startup.

/**
 * Whether this device can open offline for the stored server: a user snapshot
 * for it and at least one download. Returns the snapshot when it can.
 */
export async function offlineEntry(): Promise<OfflineUserSnapshot | null> {
  return (await readOfflineEntry()).snapshot;
}

/**
 * offlineEntry, telling apart a device that has nothing to open offline from
 * one whose account snapshot or downloads could not be read just now.
 */
async function readOfflineEntry(): Promise<{ snapshot: OfflineUserSnapshot | null; unreadable: boolean }> {
  if (!supportsOfflineDownloads()) return { snapshot: null, unreadable: false };
  const serverUrl = getStoredServerURL();
  if (!serverUrl) return { snapshot: null, unreadable: false };
  const [stored] = await Promise.all([
    Preferences.get({ key: offlineUserKey(serverUrl) }).catch(() => undefined),
    refreshOfflineDownloads(),
  ]);
  if (stored === undefined) return { snapshot: null, unreadable: true };
  const snapshot = parseOfflineUserSnapshot(stored.value);
  if (!snapshot) return { snapshot: null, unreadable: false };
  if (offlineDownloadsUnreadable()) return { snapshot: null, unreadable: true };
  return { snapshot: offlineDownloadsSnapshot().works.length > 0 ? snapshot : null, unreadable: false };
}

/**
 * Turns offline mode on or off by hand. It turns on only where offline mode
 * could open on its own: a stored server, a user snapshot for it, and at
 * least one download; otherwise it resolves false and nothing changes.
 */
export async function setManualOffline(on: boolean): Promise<boolean> {
  if (!supportsOfflineDownloads()) return false;
  if (on && !(await offlineEntry())) return false;
  await setOfflineOptions({ manualOffline: on });
  return true;
}

let offlineStart = false;

/**
 * At startup, before anything asks the server: whether the app opens in
 * offline mode the user turned on. When offline mode could no longer open
 * (no stored server, account snapshot, or download), the switch turns off
 * and the app starts as usual. When the device could not tell, the switch
 * stays on and the app opens offline, so it still asks the server nothing.
 */
export async function startInManualOffline(): Promise<boolean> {
  if (!supportsOfflineDownloads()) return false;
  const options = await offlineOptions().catch(() => null);
  if (!options?.manualOffline) return false;
  const entry = await readOfflineEntry().catch(() => ({ snapshot: null, unreadable: true }));
  if (entry.snapshot || entry.unreadable) {
    markOfflineStart();
    return true;
  }
  await setOfflineOptions({ manualOffline: false }).catch(() => {});
  return false;
}

/** The server gate found the server unreachable and let the app open offline. */
export function markOfflineStart() {
  offlineStart = true;
  setOfflineModeActive(true);
}

/** Whether the app opened offline; asked once, by the first sign-in check. */
export function consumeOfflineStart() {
  const value = offlineStart;
  offlineStart = false;
  return value;
}

/** Restores module state between tests. */
export function resetOfflineEntryForTests() {
  offlineStart = false;
}
