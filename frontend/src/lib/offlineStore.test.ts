import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { CurrentUser } from "@/lib/accountApi";

const pluginAvailable = vi.hoisted(() => vi.fn(() => true));
const platform = vi.hoisted(() => vi.fn(() => "android"));
const getStoredServerURL = vi.hoisted(() => vi.fn(() => "https://server-a.example.invalid"));
const preferences = vi.hoisted(() => new Map<string, string>());
const plugin = vi.hoisted(() => ({
  list: vi.fn(),
  work: vi.fn(),
  setOwner: vi.fn(),
  setLocation: vi.fn(),
  options: vi.fn(),
  setOptions: vi.fn(),
  enqueue: vi.fn(),
  remove: vi.fn(),
  addListener: vi.fn(),
}));

vi.mock("@capacitor/core", () => ({
  Capacitor: {
    isPluginAvailable: pluginAvailable,
    getPlatform: platform,
  },
  registerPlugin: () => plugin,
}));
vi.mock("@capacitor/preferences", () => ({
  Preferences: {
    get: async ({ key }: { key: string }) => ({ value: preferences.get(key) ?? null }),
    set: async ({ key, value }: { key: string; value: string }) => void preferences.set(key, value),
    remove: async ({ key }: { key: string }) => void preferences.delete(key),
  },
}));
vi.mock("@/lib/serverConfig", () => ({ getStoredServerURL }));

import {
  assertServerRequestsAllowed,
  manualOfflineOn,
  resetOfflineSwitchForTests,
  setOfflineModeActive,
} from "./offlineSwitch";
import {
  confirmOfflineAccount,
  enqueueOfflineWork,
  forgetOfflineAccount,
  isOfflineURL,
  offlineAudioURL,
  offlineCoverURL,
  offlineDownloadsSnapshot,
  offlineFileURL,
  offlineLyricsURL,
  offlineErrorCode,
  offlineLyricsURLFor,
  offlineTrackCoverURL,
  offlineUnavailableURL,
  refreshOfflineDownloads,
  removeOfflineWork,
  resetOfflineStoreForTests,
  setOfflineLocation,
  type OfflineOptions,
  type OfflineWork,
} from "./offlineStore";
import { offlineUserKey } from "./offlineUserSnapshot";
import {
  consumeOfflineStart,
  offlineEntry,
  resetOfflineEntryForTests,
  setManualOffline,
  startInManualOffline,
} from "./offlineEntry";

const SERVER_A = "https://server-a.example.invalid";
const SERVER_B = "https://server-b.example.invalid";
const ORIGIN = "http://localhost";

function downloadedWork(): OfflineWork {
  return {
    primaryCode: "RJ00000000",
    title: "Example Work",
    circle: "Example Circle",
    location: { kind: "private" },
    state: "downloading",
    error: null,
    downloadedBytes: 100,
    totalBytes: 200,
    fileCount: 3,
    completeFileCount: 2,
    hasCover: false,
    downloadedAt: "2026-01-01T00:00:00Z",
    serverUnavailable: null,
    work: {
      title: "Example Work",
      circle: "Example Circle",
      voiceActors: [],
      tags: [],
      releaseDate: null,
      ageRating: "all",
      durationSeconds: null,
      description: "",
    },
    files: [
      { treePath: "Disc 1/01 #intro.mp3", kind: "audio", size: 100, state: "complete", hasParsedLyrics: false },
      { treePath: "Disc 1/02.mp3", kind: "audio", size: 100, state: "pending", hasParsedLyrics: false },
      { treePath: "Disc 1/01 #intro.vtt", kind: "text", size: 10, state: "complete", hasParsedLyrics: true },
    ],
    detail: null,
    servers: {
      [SERVER_A]: {
        serverUrl: SERVER_A,
        workId: 1,
        mediaWorkId: 1,
        checkedAt: "2026-01-01T00:00:00Z",
        files: {
          "Disc 1/01 #intro.mp3": { mediaItemId: 11, locationId: 21 },
          "Disc 1/02.mp3": { mediaItemId: 12, locationId: 22 },
          "Disc 1/01 #intro.vtt": { mediaItemId: 13, locationId: 23 },
        },
      },
    },
  };
}

const accountManaged: CurrentUser["passwordManagedBy"] = "account";

function user(overrides: Partial<CurrentUser> = {}): CurrentUser {
  return {
    id: 7,
    username: "synthetic-user",
    displayName: "Example Listener",
    uiLocale: "auto",
    role: "user",
    permissions: ["library:read", "playback:use"],
    devMode: false,
    demoMode: false,
    passwordManagedBy: accountManaged,
    ...overrides,
  };
}

function storeOptions(options: Partial<OfflineOptions>) {
  let stored: OfflineOptions = {
    hideFromMedia: true,
    wifiOnly: false,
    manualOffline: false,
    readLocal: true,
    ...options,
  };
  plugin.options.mockImplementation(async () => stored);
  plugin.setOptions.mockImplementation(async ({ options: change }: { options: Partial<OfflineOptions> }) => {
    stored = { ...stored, ...change };
  });
}

function storeWorks(works: OfflineWork[]) {
  plugin.list.mockResolvedValue({ works });
  plugin.work.mockImplementation(async ({ primaryCode }: { primaryCode: string }) => ({
    work: works.find((work) => work.primaryCode === primaryCode) ?? null,
  }));
}

describe("offline store", () => {
  beforeEach(() => {
    vi.stubGlobal("location", { origin: ORIGIN });
    resetOfflineStoreForTests();
    resetOfflineEntryForTests();
    resetOfflineSwitchForTests();
    preferences.clear();
    for (const method of Object.values(plugin)) method.mockReset();
    plugin.addListener.mockResolvedValue({ remove: vi.fn() });
    plugin.setOwner.mockResolvedValue(undefined);
    pluginAvailable.mockReturnValue(true);
    platform.mockReturnValue("android");
    getStoredServerURL.mockReturnValue(SERVER_A);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("builds offline URLs on the page origin on Android and on kikoto-asset://offline on iOS", () => {
    expect(offlineFileURL("RJ00000000", "Disc 1/01 #intro.mp3")).toBe(
      `${ORIGIN}/_kikoto_offline/RJ00000000/file/Disc%201/01%20%23intro.mp3`,
    );
    expect(offlineLyricsURL("RJ00000000", "Disc 1/01 #intro.vtt")).toBe(
      `${ORIGIN}/_kikoto_offline/RJ00000000/lyrics/Disc%201/01%20%23intro.vtt`,
    );
    expect(offlineCoverURL("RJ00000000")).toBe(`${ORIGIN}/_kikoto_offline/RJ00000000/cover`);
    expect(isOfflineURL(`${ORIGIN}/_kikoto_offline/RJ00000000/cover`)).toBe(true);

    platform.mockReturnValue("ios");
    const iosFile = offlineFileURL("RJ00000000", "Disc 1/01 #intro.mp3");
    const iosLyrics = offlineLyricsURL("RJ00000000", "Disc 1/01 #intro.vtt");
    const iosCover = offlineCoverURL("RJ00000000");
    expect(iosFile).toBe("kikoto-asset://offline/_kikoto_offline/RJ00000000/file/Disc%201/01%20%23intro.mp3");
    expect(iosLyrics).toBe("kikoto-asset://offline/_kikoto_offline/RJ00000000/lyrics/Disc%201/01%20%23intro.vtt");
    expect(iosCover).toBe("kikoto-asset://offline/_kikoto_offline/RJ00000000/cover");
    expect(offlineUnavailableURL()).toBe("kikoto-asset://offline/_kikoto_offline/-/file/-");
    expect(isOfflineURL(iosFile)).toBe(true);
    expect(isOfflineURL(iosCover)).toBe(true);
    expect(isOfflineURL("kikoto-asset://asset/api/assets/covers/RJ00000000/main.jpg")).toBe(false);
  });

  it("merges changes made while a full list is in flight, including the playback index", async () => {
    const queued = { ...downloadedWork(), state: "waiting-network" as const };
    const removed = { ...downloadedWork(), primaryCode: "RJ00000001" };
    const other = { ...downloadedWork(), primaryCode: "RJ00000002", servers: {} };
    storeWorks([removed, other]);
    let finish!: () => void;
    plugin.work.mockImplementationOnce(() => new Promise((resolve) => (finish = () => resolve({ work: removed }))));
    const refresh = refreshOfflineDownloads();
    await vi.waitFor(() => expect(plugin.work).toHaveBeenCalledTimes(2));
    storeWorks([queued, other]);
    await removeOfflineWork(removed.primaryCode);
    await enqueueOfflineWork({
      primaryCode: queued.primaryCode,
      work: queued.work,
      detail: null,
      mapping: queued.servers[SERVER_A],
      files: [],
    });
    finish();
    await refresh;

    expect(offlineDownloadsSnapshot().works.map((work) => [work.primaryCode, work.state])).toEqual([
      [other.primaryCode, other.state],
      [queued.primaryCode, "waiting-network"],
    ]);
    expect(offlineAudioURL({ locationId: 21, mediaItemId: 11, streamUrl: "" })).toContain(queued.primaryCode);
  });

  it("plays a finished download for a location the current server mapped", async () => {
    storeWorks([downloadedWork()]);
    await refreshOfflineDownloads();

    const intro = `${ORIGIN}/_kikoto_offline/RJ00000000/file/Disc%201/01%20%23intro.mp3`;
    expect(offlineAudioURL({ locationId: 21, mediaItemId: 11, streamUrl: "/api/media/21/stream" })).toBe(intro);
    // Another location of the same media item still plays the downloaded copy.
    expect(offlineAudioURL({ locationId: 99, mediaItemId: 11, streamUrl: "/api/media/99/stream" })).toBe(intro);
    // An unfinished file streams from the server.
    expect(offlineAudioURL({ locationId: 22, mediaItemId: 12, streamUrl: "/api/media/22/stream" })).toBeNull();
    expect(offlineLyricsURLFor({ locationId: 23 })).toBe(
      `${ORIGIN}/_kikoto_offline/RJ00000000/lyrics/Disc%201/01%20%23intro.vtt`,
    );

    // Identities from one server address mean nothing on another.
    getStoredServerURL.mockReturnValue(SERVER_B);
    expect(offlineAudioURL({ locationId: 21, mediaItemId: 11, streamUrl: "/api/media/21/stream" })).toBeNull();
  });

  it("streams from the server while a download's location cannot be read", async () => {
    storeWorks([{ ...downloadedWork(), state: "location-unavailable", hasCover: true }]);
    await refreshOfflineDownloads();

    expect(offlineAudioURL({ locationId: 21, mediaItemId: 11, streamUrl: "/api/media/21/stream" })).toBeNull();
    expect(offlineLyricsURLFor({ locationId: 23 })).toBeNull();
    expect(offlineTrackCoverURL({ workCode: "RJ00000000" })).toBeNull();

    storeWorks([{ ...downloadedWork(), state: "complete", hasCover: true }]);
    await refreshOfflineDownloads();
    expect(offlineAudioURL({ locationId: 21, mediaItemId: 11, streamUrl: "/api/media/21/stream" })).toContain(
      "RJ00000000",
    );
    expect(offlineTrackCoverURL({ workCode: "RJ00000000" })).toContain("RJ00000000");
  });

  it("leaves builds without the native plugin on the server", async () => {
    pluginAvailable.mockReturnValue(false);
    storeWorks([downloadedWork()]);

    await refreshOfflineDownloads();
    expect(plugin.list).not.toHaveBeenCalled();
    expect(offlineAudioURL({ locationId: 21, mediaItemId: 11, streamUrl: "/api/media/21/stream" })).toBeNull();
    await confirmOfflineAccount(SERVER_A, user());
    expect(plugin.setOwner).not.toHaveBeenCalled();
    expect(await offlineEntry()).toBeNull();
  });

  it("opens offline only for a confirmed account on a device with downloads", async () => {
    storeWorks([]);
    await confirmOfflineAccount(SERVER_A, user());

    expect(JSON.parse(preferences.get(offlineUserKey(SERVER_A)) ?? "null")).toMatchObject({
      id: 7,
      username: "synthetic-user",
      displayName: "Example Listener",
      permissions: ["library:read", "playback:use"],
    });
    expect(offlineUserKey(SERVER_A)).toBe(`kikoto:offline-user:${encodeURIComponent(SERVER_A)}`);
    expect(plugin.setOwner).toHaveBeenCalledTimes(1);
    expect(plugin.setOwner.mock.calls[0][0]).toMatchObject({ owner: { serverUrl: SERVER_A, userId: 7 } });

    expect(await offlineEntry()).toBeNull();
    storeWorks([downloadedWork()]);
    expect(await offlineEntry()).toMatchObject({ id: 7, username: "synthetic-user" });

    // Another server address has no snapshot.
    getStoredServerURL.mockReturnValue(SERVER_B);
    expect(await offlineEntry()).toBeNull();
    getStoredServerURL.mockReturnValue(SERVER_A);

    await forgetOfflineAccount(SERVER_A);
    expect(preferences.has(offlineUserKey(SERVER_A))).toBe(false);
    expect(plugin.setOwner).toHaveBeenLastCalledWith({ owner: null });
    expect(await offlineEntry()).toBeNull();
  });

  it("never lets the demo identity own downloads", async () => {
    await confirmOfflineAccount(SERVER_A, user({ demoMode: true }));
    expect(plugin.setOwner).not.toHaveBeenCalled();
    expect(preferences.size).toBe(0);
  });

  it("streams online while reading downloads is off, and plays downloads again offline", async () => {
    storeOptions({ readLocal: false });
    storeWorks([downloadedWork()]);
    await refreshOfflineDownloads();

    const track = { locationId: 21, mediaItemId: 11, streamUrl: "/api/media/21/stream" };
    expect(offlineAudioURL(track)).toBeNull();
    expect(offlineLyricsURLFor({ locationId: 23 })).toBeNull();
    // A track built from a download has nothing on the server to stream.
    const downloadOnly = `${ORIGIN}/_kikoto_offline/RJ00000000/file/Disc%201/01%20%23intro.mp3`;
    expect(offlineAudioURL({ locationId: 0, mediaItemId: 0, streamUrl: downloadOnly })).toBe(downloadOnly);

    setOfflineModeActive(true);
    expect(offlineAudioURL(track)).toBe(downloadOnly);
    expect(offlineLyricsURLFor({ locationId: 23 })).toBe(
      `${ORIGIN}/_kikoto_offline/RJ00000000/lyrics/Disc%201/01%20%23intro.vtt`,
    );
  });

  it("stops playing a track built from a download once its file is gone", async () => {
    storeWorks([downloadedWork()]);
    await refreshOfflineDownloads();
    const intro = offlineFileURL("RJ00000000", "Disc 1/01 #intro.mp3");
    const unfinished = offlineFileURL("RJ00000000", "Disc 1/02.mp3");
    const lyrics = offlineLyricsURL("RJ00000000", "Disc 1/01 #intro.vtt");
    expect(offlineAudioURL({ locationId: 0, mediaItemId: 0, streamUrl: intro })).toBe(intro);
    expect(offlineAudioURL({ locationId: 0, mediaItemId: 0, streamUrl: unfinished })).toBeNull();
    expect(offlineAudioURL({ locationId: 0, mediaItemId: 0, streamUrl: offlineUnavailableURL() })).toBeNull();
    expect(offlineLyricsURLFor({ locationId: null, url: lyrics })).toBe(lyrics);

    storeWorks([{ ...downloadedWork(), state: "location-unavailable" }]);
    await refreshOfflineDownloads();
    expect(offlineAudioURL({ locationId: 0, mediaItemId: 0, streamUrl: intro })).toBeNull();

    storeWorks([]);
    await refreshOfflineDownloads();
    expect(offlineAudioURL({ locationId: 21, mediaItemId: 11, streamUrl: intro })).toBeNull();
    expect(offlineLyricsURLFor({ locationId: null, url: lyrics })).toBeNull();
  });

  it("turns offline mode on by hand only where offline mode could open on its own", async () => {
    storeOptions({});
    storeWorks([downloadedWork()]);
    // No account snapshot for this server yet.
    expect(await setManualOffline(true)).toBe(false);
    expect(plugin.setOptions).not.toHaveBeenCalled();
    expect(manualOfflineOn()).toBe(false);

    await confirmOfflineAccount(SERVER_A, user());
    storeWorks([]);
    expect(await setManualOffline(true)).toBe(false);

    storeWorks([downloadedWork()]);
    expect(await setManualOffline(true)).toBe(true);
    expect(plugin.setOptions.mock.calls[0][0]).toMatchObject({ options: { manualOffline: true } });
    expect(manualOfflineOn()).toBe(true);
    expect(() => assertServerRequestsAllowed()).toThrow(TypeError);

    expect(await setManualOffline(false)).toBe(true);
    expect(manualOfflineOn()).toBe(false);
    expect(() => assertServerRequestsAllowed()).not.toThrow();
  });

  it("opens straight into offline mode turned on by hand, and turns it off where it can no longer open", async () => {
    storeOptions({ manualOffline: true });
    storeWorks([downloadedWork()]);
    await confirmOfflineAccount(SERVER_A, user());

    expect(await startInManualOffline()).toBe(true);
    expect(consumeOfflineStart()).toBe(true);
    expect(manualOfflineOn()).toBe(true);

    // The account snapshot is gone, so offline mode cannot open: the switch turns off and the app starts as usual.
    resetOfflineSwitchForTests();
    await forgetOfflineAccount(SERVER_A);
    expect(await startInManualOffline()).toBe(false);
    expect(consumeOfflineStart()).toBe(false);
    expect(plugin.setOptions).toHaveBeenLastCalledWith(expect.objectContaining({ manualOffline: false }));
    expect(manualOfflineOn()).toBe(false);
  });

  it("keeps offline mode turned on by hand when the downloads could not be read at startup", async () => {
    storeOptions({ manualOffline: true });
    storeWorks([downloadedWork()]);
    await confirmOfflineAccount(SERVER_A, user());
    plugin.list.mockRejectedValueOnce(new Error("storage not ready"));

    expect(await startInManualOffline()).toBe(true);
    expect(consumeOfflineStart()).toBe(true);
    expect(plugin.setOptions).not.toHaveBeenCalledWith(expect.objectContaining({ manualOffline: false }));
    expect(manualOfflineOn()).toBe(true);
    expect(() => assertServerRequestsAllowed()).toThrow(TypeError);

    // Once the downloads read again, offline mode opens as usual.
    expect(await offlineEntry()).toMatchObject({ id: 7 });
  });

  it("recognizes the refusals that ask for a location, a finished transfer, or a free target", () => {
    expect(offlineErrorCode({ code: "location-required" })).toBe("location-required");
    expect(offlineErrorCode({ code: "busy" })).toBe("busy");
    expect(offlineErrorCode({ code: "target-exists" })).toBe("target-exists");
    expect(offlineErrorCode({ code: "something-else" })).toBeNull();
  });

  it("lists the works a newly chosen location already holds", async () => {
    storeWorks([downloadedWork()]);

    await setOfflineLocation({ kind: "tree", uri: "content://example.invalid/tree/1", label: "Example" });

    expect(offlineDownloadsSnapshot().works.map((work) => work.primaryCode)).toEqual(["RJ00000000"]);
  });

  it("sends an object parameter under its contract name", async () => {
    await setOfflineLocation({ kind: "tree", uri: "content://example.invalid/tree/1", label: "Example" });
    expect(plugin.setLocation.mock.calls[0][0]).toMatchObject({
      location: { kind: "tree", uri: "content://example.invalid/tree/1", label: "Example" },
    });
  });
});
