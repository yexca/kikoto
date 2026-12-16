import { Capacitor, registerPlugin, type PluginListenerHandle } from "@capacitor/core";
import { Preferences } from "@capacitor/preferences";

import type { CurrentUser } from "@/lib/accountApi";
import type { TimedLyricsResult } from "@/lib/mediaApi";
import {
  applyOfflineSwitches,
  downloadedCopiesPreferred,
  IOS_OFFLINE_ORIGIN,
  isOfflineURL,
  OFFLINE_URL_PATH,
  setOfflineModeActive,
} from "@/lib/offlineSwitch";
import {
  offlineUserKey,
  offlineUserSnapshot,
  parseOfflineUserSnapshot,
  type OfflineUserSnapshot,
} from "@/lib/offlineUserSnapshot";
import { getStoredServerURL } from "@/lib/serverConfig";

// The KikotoOfflineStore contract the mobile shells implement. A device keeps
// downloaded works by primary code; the server identities each file has on a
// server address live in a private mapping the native side keeps beside them.

export type OfflineLocation = { kind: "private" } | { kind: "sdcard" } | { kind: "tree"; uri: string; label: string };

/** The work information written into the download folder's manifest. */
export type OfflineWorkInfo = {
  title: string;
  circle: string;
  voiceActors: string[];
  tags: string[];
  releaseDate: string | null;
  ageRating: string;
  durationSeconds: number | null;
  description: string;
};

export type OfflineFileKind = "audio" | "text";

export type OfflineFileRequest = {
  treePath: string;
  kind: OfflineFileKind;
  /** The size the server records, which may be unknown. */
  size: number | null;
  /** Server-relative: /api/media/<locationId>/download */
  source: string;
  /** Server-relative: /api/media/<locationId>/text?format=lyrics */
  parsedLyrics?: string;
  /** The tree paths of an audio file's lyrics, in the order playback tries them. */
  lyrics?: string[];
};

export type OfflineServerFile = { mediaItemId: number; locationId: number };

export type OfflineServerMapping = {
  serverUrl: string;
  workId: number;
  mediaWorkId: number;
  /** Keyed by tree path. */
  files: Record<string, OfflineServerFile>;
};

export type OfflineFile = {
  treePath: string;
  kind: OfflineFileKind;
  size: number | null;
  state: "pending" | "complete" | "failed";
  lyrics?: string[];
  hasParsedLyrics: boolean;
};

export type OfflineWorkState =
  | "queued"
  | "downloading"
  | "paused"
  | "waiting-network"
  | "needs-login"
  | "complete"
  | "failed"
  | "location-unavailable"
  /** Waiting while offline mode is turned on by hand. */
  | "offline-mode";

export type OfflineErrorCode =
  | "insufficient-space"
  | "location-unavailable"
  | "location-required"
  | "busy"
  | "target-exists"
  | "needs-login"
  | "invalid-request"
  | "http"
  | "size-mismatch"
  | "io";

/** A work being moved to another download location; it plays from its old place until the move switches over. */
export type OfflineMove = {
  location: OfflineLocation;
  state: "queued" | "moving" | "failed";
  copiedBytes: number;
  totalBytes: number;
  error: OfflineErrorCode | null;
};

export type OfflineWorkSummary = {
  primaryCode: string;
  title: string;
  circle: string;
  location: OfflineLocation;
  state: OfflineWorkState;
  error: OfflineErrorCode | null;
  downloadedBytes: number;
  totalBytes: number | null;
  fileCount: number;
  completeFileCount: number;
  hasCover: boolean;
  downloadedAt: string;
  /** The server address the work was found unavailable on, when it was. */
  serverUnavailable: string | null;
  move?: OfflineMove | null;
};

export type OfflineWork = OfflineWorkSummary & {
  work: OfflineWorkInfo;
  files: OfflineFile[];
  /** The private detail snapshot; null for a work recovered from a folder after a reinstall. */
  detail: unknown | null;
  servers: Record<string, OfflineServerMapping & { checkedAt: string }>;
};

export type OfflineProgress = {
  primaryCode: string;
  state: OfflineWorkState;
  downloadedBytes: number;
  totalBytes: number | null;
  currentTreePath: string | null;
  error: OfflineErrorCode | null;
  move?: OfflineMove | null;
};

export type OfflineEnqueueRequest = {
  primaryCode: string;
  work: OfflineWorkInfo;
  detail: unknown;
  mapping: OfflineServerMapping;
  files: OfflineFileRequest[];
  cover?: string;
};

export type OfflineLocations = {
  /** Null until a location is chosen. */
  current: OfflineLocation | null;
  /** Whether the chosen location can be written now. */
  currentAvailable: boolean;
  sdcardAvailable: boolean;
  /** Whether the shell offers hiding a chosen folder from a shared media library. */
  hideFromMediaSupported?: boolean;
  trees: OfflineLocation[];
  free: number | null;
};

export type OfflineOptions = {
  hideFromMedia: boolean;
  wifiOnly: boolean;
  /** Offline mode turned on by hand. */
  manualOffline: boolean;
  /** Whether downloaded files play while the server is reachable. */
  readLocal: boolean;
};

export type OfflineUsage = { total: number; byWork: Record<string, number>; free: number | null };

export type OfflineOwner = { serverUrl: string; userId: number };

// Capacitor passes one object to a plugin method: each positional parameter
// of the contract travels as a field of the same name. An object parameter's
// fields also travel at the top level, so either reading of it works.
type KikotoOfflineStoreBridge = {
  locations(): Promise<OfflineLocations>;
  pickTree(): Promise<unknown>;
  setLocation(options: { location: OfflineLocation } & Record<string, unknown>): Promise<void>;
  options(): Promise<OfflineOptions>;
  setOptions(options: { options: Partial<OfflineOptions> } & Partial<OfflineOptions>): Promise<void>;
  setOwner(options: { owner: OfflineOwner | null } & Partial<OfflineOwner>): Promise<void>;
  enqueue(options: { request: OfflineEnqueueRequest } & OfflineEnqueueRequest): Promise<void>;
  pause(options: { primaryCode: string }): Promise<void>;
  resume(options: { primaryCode: string }): Promise<void>;
  remove(options: { primaryCode: string }): Promise<void>;
  list(): Promise<{ works?: OfflineWorkSummary[] }>;
  work(options: { primaryCode: string }): Promise<{ work?: OfflineWork | null }>;
  remap(options: { primaryCode: string; mapping: OfflineServerMapping; detail: unknown }): Promise<void>;
  setServerUnavailable(options: { primaryCode: string; serverUrl: string | null }): Promise<void>;
  move(options: { primaryCode: string; location: OfflineLocation }): Promise<void>;
  cancelMove(options: { primaryCode: string }): Promise<void>;
  usage(): Promise<OfflineUsage>;
  addListener(event: "progress", listener: (event: OfflineProgress) => void): Promise<PluginListenerHandle>;
  addListener(
    event: "locationUnavailable",
    listener: (event: { location: OfflineLocation }) => void,
  ): Promise<PluginListenerHandle>;
};

const PLUGIN_NAME = "KikotoOfflineStore";
const KikotoOfflineStore = registerPlugin<KikotoOfflineStoreBridge>(PLUGIN_NAME);

/** Whether the running shell provides the native offline downloads plugin. */
export function supportsOfflineDownloads() {
  return Capacitor.isPluginAvailable(PLUGIN_NAME);
}

/** The rejection code of a failed plugin call, when it is one of the contract's codes. */
export function offlineErrorCode(error: unknown): OfflineErrorCode | null {
  const code = (error as { code?: unknown } | null)?.code;
  return typeof code === "string" && OFFLINE_ERROR_CODES.has(code as OfflineErrorCode)
    ? (code as OfflineErrorCode)
    : null;
}

const OFFLINE_ERROR_CODES = new Set<OfflineErrorCode>([
  "insufficient-space",
  "location-unavailable",
  "location-required",
  "busy",
  "target-exists",
  "needs-login",
  "invalid-request",
  "http",
  "size-mismatch",
  "io",
]);

// Offline URLs. Android answers them on the WebView's own origin
// (http://localhost); iOS uses the app-owned kikoto-asset://offline origin
// because capacitor://localhost is served by Capacitor itself.

function offlineBase(primaryCode: string) {
  const origin = Capacitor.getPlatform() === "ios" ? IOS_OFFLINE_ORIGIN : globalThis.location.origin;
  return `${origin}${OFFLINE_URL_PATH}${encodeURIComponent(primaryCode)}`;
}

function encodeTreePath(treePath: string) {
  return treePath.split("/").map(encodeURIComponent).join("/");
}

/** A downloaded file. */
export function offlineFileURL(primaryCode: string, treePath: string) {
  return `${offlineBase(primaryCode)}/file/${encodeTreePath(treePath)}`;
}

/** The server's parsed result of a downloaded lyrics or subtitle file, as JSON. */
export function offlineLyricsURL(primaryCode: string, treePath: string) {
  return `${offlineBase(primaryCode)}/lyrics/${encodeTreePath(treePath)}`;
}

/**
 * An offline address that answers 404 on this device. A track without a
 * download plays from it while offline mode is on by hand, so it fails here
 * instead of asking the server.
 */
export function offlineUnavailableURL() {
  return `${offlineBase("-")}/file/-`;
}

/** A downloaded work's cover. */
export function offlineCoverURL(primaryCode: string) {
  return `${offlineBase(primaryCode)}/cover`;
}

export { isOfflineURL };

// The downloaded works this device keeps, held in memory so a playback source
// can be decided without waiting on the bridge. Detail snapshots stay native
// and are read when a view needs one.

type IndexedFile = { primaryCode: string; file: OfflineFile; treePath: string };

type OfflineState = {
  loaded: boolean;
  works: OfflineWorkSummary[];
  progress: Record<string, OfflineProgress>;
};

let state: OfflineState = { loaded: false, works: [], progress: {} };
const records = new Map<string, OfflineWork>();
const listeners = new Set<() => void>();
let indexServer: string | null = null;
let byLocation = new Map<number, IndexedFile>();
let byMediaItem = new Map<number, IndexedFile>();
let refreshing: Promise<void> | null = null;
// Whether the last refresh could not read the list of downloads, as opposed to reading none.
let downloadsUnreadable = false;
const changedDuringRefresh = new Set<string>();
const pendingReads = new Map<string, Promise<OfflineWork | null>>();
let eventsAttached = false;

function publishOfflineState(next: Partial<OfflineState>) {
  state = { ...state, ...next };
  listeners.forEach((listener) => listener());
}

export function subscribeOfflineDownloads(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** The downloaded works and the progress of running downloads; a new object after every change. */
export function offlineDownloadsSnapshot() {
  return state;
}

function rebuildIndex(serverUrl: string) {
  const location = new Map<number, IndexedFile>();
  const mediaItem = new Map<number, IndexedFile>();
  for (const record of records.values()) {
    const mapping = serverUrl ? record.servers?.[serverUrl] : undefined;
    if (!mapping) continue;
    for (const file of record.files ?? []) {
      const ids = mapping.files?.[file.treePath];
      if (!ids) continue;
      const entry = { primaryCode: record.primaryCode, file, treePath: file.treePath };
      if (ids.locationId > 0) location.set(ids.locationId, entry);
      if (ids.mediaItemId > 0) mediaItem.set(ids.mediaItemId, entry);
    }
  }
  indexServer = serverUrl;
  byLocation = location;
  byMediaItem = mediaItem;
}

function ensureIndex() {
  const server = getStoredServerURL();
  if (server !== indexServer) rebuildIndex(server);
}

function lean(work: OfflineWork): OfflineWork {
  return { ...work, detail: null };
}

async function readWork(primaryCode: string): Promise<OfflineWork | null> {
  const result = await KikotoOfflineStore.work({ primaryCode });
  return result?.work ?? null;
}

/**
 * Reads the downloaded works again from the native store. Concurrent callers
 * share one read; it resolves once the list and the server mappings are known.
 */
export function refreshOfflineDownloads(): Promise<void> {
  if (!supportsOfflineDownloads()) return Promise.resolve();
  attachEvents();
  refreshing ??= (async () => {
    try {
      await readOfflineOptions().catch(() => null);
      let listed: Awaited<ReturnType<typeof KikotoOfflineStore.list>>;
      try {
        listed = await KikotoOfflineStore.list();
        downloadsUnreadable = false;
      } catch (error) {
        downloadsUnreadable = true;
        throw error;
      }
      const works = Array.isArray(listed?.works) ? listed.works : [];
      const full = await Promise.all(works.map((work) => readWork(work.primaryCode).catch(() => null)));
      // Keep individual updates (including removals) that landed while the bridge was reading the list.
      for (const code of records.keys()) {
        if (!changedDuringRefresh.has(code)) records.delete(code);
      }
      full.forEach((work) => {
        if (work && !changedDuringRefresh.has(work.primaryCode)) records.set(work.primaryCode, lean(work));
      });
      rebuildIndex(getStoredServerURL());
      const unchanged = works.filter((work) => !changedDuringRefresh.has(work.primaryCode));
      const updated = state.works.filter((work) => changedDuringRefresh.has(work.primaryCode));
      publishOfflineState({ loaded: true, works: [...unchanged, ...updated] });
    } catch {
      publishOfflineState({ loaded: true });
    } finally {
      changedDuringRefresh.clear();
      refreshing = null;
    }
  })();
  return refreshing;
}

/**
 * Resolves once the downloaded works have been read at least once, so a
 * source decided at startup, such as a restored queue's track, sees them.
 */
export function offlineDownloadsReady(): Promise<void> {
  if (!supportsOfflineDownloads() || state.loaded) return Promise.resolve();
  return refreshOfflineDownloads();
}

async function refreshOne(primaryCode: string) {
  const read = readWork(primaryCode);
  pendingReads.set(primaryCode, read);
  const work = await read.catch(() => null);
  if (pendingReads.get(primaryCode) !== read) return;
  pendingReads.delete(primaryCode);
  if (refreshing) changedDuringRefresh.add(primaryCode);
  if (work) records.set(primaryCode, lean(work));
  else records.delete(primaryCode);
  rebuildIndex(getStoredServerURL());
  const summary = work ? summaryOf(work) : null;
  const works = state.works.filter((item) => item.primaryCode !== primaryCode);
  publishOfflineState({ works: summary ? [...works, summary] : works });
}

function summaryOf(work: OfflineWork): OfflineWorkSummary {
  return {
    primaryCode: work.primaryCode,
    title: work.title,
    circle: work.circle,
    location: work.location,
    state: work.state,
    error: work.error,
    downloadedBytes: work.downloadedBytes,
    totalBytes: work.totalBytes,
    fileCount: work.fileCount,
    completeFileCount: work.completeFileCount,
    hasCover: work.hasCover,
    downloadedAt: work.downloadedAt,
    serverUnavailable: work.serverUnavailable,
    move: work.move ?? null,
  };
}

function attachEvents() {
  if (eventsAttached) return;
  eventsAttached = true;
  void KikotoOfflineStore.addListener("progress", (event) => {
    if (!event?.primaryCode) return;
    const previous = state.progress[event.primaryCode];
    publishOfflineState({
      progress: { ...state.progress, [event.primaryCode]: event },
      works: state.works.map((work) =>
        work.primaryCode === event.primaryCode
          ? {
              ...work,
              state: event.state,
              error: event.error,
              downloadedBytes: event.downloadedBytes,
              totalBytes: event.totalBytes,
              ...(event.move === undefined ? {} : { move: event.move }),
            }
          : work,
      ),
    });
    // A finished file or work, or a move that switched, changes which files can play locally.
    if (
      event.state !== previous?.state ||
      event.currentTreePath !== previous?.currentTreePath ||
      event.move?.state !== previous?.move?.state ||
      (event.move === null && previous?.move)
    ) {
      void refreshOne(event.primaryCode);
    }
  }).catch(() => {
    eventsAttached = false;
  });
  void KikotoOfflineStore.addListener("locationUnavailable", () => {
    void refreshOfflineDownloads();
  }).catch(() => {});
}

/** The downloaded work with this primary code, when the device keeps one. */
export function offlineWorkSummary(primaryCode: string | null | undefined) {
  if (!primaryCode) return null;
  const code = primaryCode.toUpperCase();
  return state.works.find((work) => work.primaryCode.toUpperCase() === code) ?? null;
}

/** The whole downloaded work, with its private detail snapshot and server mappings. */
export async function readOfflineWork(primaryCode: string): Promise<OfflineWork | null> {
  if (!supportsOfflineDownloads()) return null;
  return readWork(primaryCode);
}

/** The server identities a downloaded work's files have on the current server address. */
export function offlineMappingOnCurrentServer(primaryCode: string) {
  const server = getStoredServerURL();
  return (server && records.get(primaryCode)?.servers?.[server]) || null;
}

/** Whether a downloaded work's location can be read now; a removed card or a revoked folder cannot. */
function locationReadable(primaryCode: string) {
  return offlineWorkSummary(primaryCode)?.state !== "location-unavailable";
}

function indexedFile(match: { locationId?: number | null; mediaItemId?: number | null }) {
  if (!supportsOfflineDownloads()) return null;
  ensureIndex();
  const byLocationMatch =
    typeof match.locationId === "number" && match.locationId > 0 ? byLocation.get(match.locationId) : undefined;
  const entry =
    byLocationMatch ??
    (typeof match.mediaItemId === "number" && match.mediaItemId > 0 ? byMediaItem.get(match.mediaItemId) : undefined);
  // A copy that cannot be read now leaves the track to the server.
  return entry && locationReadable(entry.primaryCode) ? entry : null;
}

/**
 * The downloaded file an offline file or lyrics URL names, while the device
 * still keeps it and its location can be read; a removed download, or a file
 * that never finished, names nothing.
 */
function fileNamedByOfflineURL(url: string, route: "file" | "lyrics") {
  const start = url.indexOf(OFFLINE_URL_PATH);
  if (start < 0) return null;
  const match = new RegExp(`^([^/?#]+)/${route}/([^?#]+)$`, "u").exec(url.slice(start + OFFLINE_URL_PATH.length));
  if (!match) return null;
  let primaryCode: string;
  let treePath: string;
  try {
    primaryCode = decodeURIComponent(match[1]);
    treePath = match[2].split("/").map(decodeURIComponent).join("/");
  } catch {
    return null;
  }
  const file = records.get(primaryCode)?.files?.find((candidate) => candidate.treePath === treePath);
  if (!file || file.state !== "complete" || !locationReadable(primaryCode)) return null;
  return file;
}

/**
 * Where a track plays from on this device: a track built from a download
 * names its offline URL itself, while that file is still downloaded, and a
 * library track plays its downloaded copy when the current server's mapping
 * has a complete file for its location (or, failing that, for its media
 * item), unless the listener turned off reading downloads while online.
 */
export function offlineAudioURL(track: { locationId: number; mediaItemId: number; streamUrl: string }) {
  if (!supportsOfflineDownloads()) return null;
  if (isOfflineURL(track.streamUrl)) {
    return fileNamedByOfflineURL(track.streamUrl, "file")?.kind === "audio" ? track.streamUrl : null;
  }
  if (!downloadedCopiesPreferred()) return null;
  const entry = indexedFile(track);
  if (!entry || entry.file.kind !== "audio" || entry.file.state !== "complete") return null;
  return offlineFileURL(entry.primaryCode, entry.treePath);
}

/** The local parsed lyrics of a lyrics location, or of a choice built from a download. */
export function offlineLyricsURLFor(choice: { locationId: number | null; url?: string }) {
  if (!supportsOfflineDownloads()) return null;
  if (choice.url && isOfflineURL(choice.url)) {
    return fileNamedByOfflineURL(choice.url, "lyrics")?.hasParsedLyrics ? choice.url : null;
  }
  if (!downloadedCopiesPreferred()) return null;
  const entry = indexedFile({ locationId: choice.locationId });
  if (!entry || entry.file.state !== "complete" || !entry.file.hasParsedLyrics) return null;
  return offlineLyricsURL(entry.primaryCode, entry.treePath);
}

/** The downloaded cover of a track's work, when the device keeps one. */
export function offlineTrackCoverURL(track: { workCode?: string | null }) {
  if (!supportsOfflineDownloads()) return null;
  const summary = offlineWorkSummary(track.workCode);
  return summary?.hasCover && locationReadable(summary.primaryCode) ? offlineCoverURL(summary.primaryCode) : null;
}

/** Reads a downloaded parsed lyrics result. */
export async function readOfflineLyrics(url: string, signal?: AbortSignal): Promise<TimedLyricsResult> {
  const response = await fetch(url, { signal });
  if (!response.ok) throw new Error(`Offline lyrics failed with ${response.status}`);
  const value = (await response.json()) as Partial<TimedLyricsResult>;
  return {
    timed: value.timed === true,
    lines: Array.isArray(value.lines) ? value.lines : [],
    tags: Array.isArray(value.tags) ? value.tags : [],
    sparse: value.sparse === true,
    ...(typeof value.text === "string" ? { text: value.text } : {}),
  };
}

// Plugin calls.

export async function offlineLocations() {
  return KikotoOfflineStore.locations();
}

/** Opens the system folder picker; null when the listener cancels. */
export async function pickOfflineTree(): Promise<OfflineLocation | null> {
  const result = (await KikotoOfflineStore.pickTree()) as
    (Partial<OfflineLocation> & { location?: OfflineLocation | null }) | null | undefined;
  if (!result) return null;
  if (result.location !== undefined) return result.location ?? null;
  return result.kind === "tree" ? (result as OfflineLocation) : null;
}

export async function setOfflineLocation(location: OfflineLocation) {
  await KikotoOfflineStore.setLocation({ ...location, location });
  // A folder picked again, as after a reinstall, brings back the works it holds.
  await refreshOfflineDownloads();
}

async function readOfflineOptions(): Promise<OfflineOptions> {
  const options = await KikotoOfflineStore.options();
  const read = {
    hideFromMedia: options?.hideFromMedia === true,
    wifiOnly: options?.wifiOnly === true,
    manualOffline: options?.manualOffline === true,
    readLocal: options?.readLocal !== false,
  };
  applyOfflineSwitches(read);
  return read;
}

/** The device's download options; reading them also refreshes the offline switches. */
export async function offlineOptions(): Promise<OfflineOptions> {
  return readOfflineOptions();
}

/** Changes the named options and keeps the others. */
export async function setOfflineOptions(options: Partial<OfflineOptions>) {
  await KikotoOfflineStore.setOptions({ ...options, options });
  applyOfflineSwitches(options);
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

/** Whether downloaded files play while the server is reachable. */
export async function setReadLocalWhileOnline(on: boolean) {
  await setOfflineOptions({ readLocal: on });
}

export async function offlineUsage(): Promise<OfflineUsage> {
  const usage = await KikotoOfflineStore.usage();
  return {
    total: typeof usage?.total === "number" ? usage.total : 0,
    byWork: usage?.byWork && typeof usage.byWork === "object" ? usage.byWork : {},
    free: typeof usage?.free === "number" ? usage.free : null,
  };
}

export async function enqueueOfflineWork(request: OfflineEnqueueRequest) {
  await KikotoOfflineStore.enqueue({ ...request, request });
  await refreshOne(request.primaryCode);
}

export async function pauseOfflineWork(primaryCode: string) {
  await KikotoOfflineStore.pause({ primaryCode });
  await refreshOne(primaryCode);
}

export async function resumeOfflineWork(primaryCode: string) {
  await KikotoOfflineStore.resume({ primaryCode });
  await refreshOne(primaryCode);
}

export async function removeOfflineWork(primaryCode: string) {
  await KikotoOfflineStore.remove({ primaryCode });
  const progress = { ...state.progress };
  delete progress[primaryCode];
  publishOfflineState({ progress });
  await refreshOne(primaryCode);
}

/** Moves a downloaded work to another download location in the background. */
export async function moveOfflineWork(primaryCode: string, location: OfflineLocation) {
  await KikotoOfflineStore.move({ primaryCode, location });
  await refreshOne(primaryCode);
}

/** Stops a queued or running move; the work stays where it was. */
export async function cancelOfflineMove(primaryCode: string) {
  await KikotoOfflineStore.cancelMove({ primaryCode });
  await refreshOne(primaryCode);
}

/** Records a downloaded work's identities on a server address after it was opened there. */
export async function remapOfflineWork(primaryCode: string, mapping: OfflineServerMapping, detail: unknown) {
  await KikotoOfflineStore.remap({ primaryCode, mapping, detail });
  await refreshOne(primaryCode);
}

/** Marks a downloaded work unavailable on a server address, or clears the mark with null. */
export async function setOfflineServerUnavailable(primaryCode: string, serverUrl: string | null) {
  await KikotoOfflineStore.setServerUnavailable({ primaryCode, serverUrl });
  await refreshOne(primaryCode);
}

// The account the native downloader acts for, and the user snapshot that
// lets this device enter offline mode for a server.

// Every confirmation is sent, including a repeat: the native side resumes
// downloads it paused when the server refused its credentials.
async function sendOwner(owner: OfflineOwner | null) {
  await KikotoOfflineStore.setOwner(owner ? { ...owner, owner } : { owner: null }).catch(() => {});
}

/** The server confirmed who is signed in: remember them for offline mode and let their downloads run. */
export async function confirmOfflineAccount(serverUrl: string, user: CurrentUser) {
  if (!supportsOfflineDownloads() || !serverUrl || user.demoMode) return;
  const snapshot = JSON.stringify(offlineUserSnapshot(user));
  await Promise.all([
    Preferences.set({ key: offlineUserKey(serverUrl), value: snapshot }).catch(() => {}),
    sendOwner({ serverUrl, userId: user.id }),
  ]);
}

/** Signing out or leaving a server: offline entry ends, downloads stay and wait for a sign-in. */
export async function forgetOfflineAccount(serverUrl: string) {
  if (!supportsOfflineDownloads()) return;
  await Promise.all([
    serverUrl ? Preferences.remove({ key: offlineUserKey(serverUrl) }).catch(() => {}) : Promise.resolve(),
    sendOwner(null),
  ]);
}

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
  if (downloadsUnreadable) return { snapshot: null, unreadable: true };
  return { snapshot: state.works.length > 0 ? snapshot : null, unreadable: false };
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
  const options = await readOfflineOptions().catch(() => null);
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
export function resetOfflineStoreForTests() {
  pendingReads.clear();
  changedDuringRefresh.clear();
  state = { loaded: false, works: [], progress: {} };
  records.clear();
  listeners.clear();
  indexServer = null;
  byLocation = new Map();
  byMediaItem = new Map();
  refreshing = null;
  downloadsUnreadable = false;
  eventsAttached = false;
  offlineStart = false;
}
