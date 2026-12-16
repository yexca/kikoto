import { afterEach, describe, expect, it, vi } from "vitest";

import type { PlaybackQueueResolution, PlaybackQueueResolveItem, PlaybackQueueTrack } from "@/lib/api";
import type { PlayerTrack } from "./playerTypes";
import { emptyOutbox } from "./playbackReportOutbox";
import {
  keepPlayingTrackLocation,
  OFFLINE_UNAVAILABLE,
  resolveQueueTracks,
  restoredQueueStart,
  restoreQueueFromDownloads,
  revalidatePersistedQueue,
  type ResolvePlaybackQueue,
} from "./playerQueueRestore";

const readWork = vi.hoisted(() => vi.fn());
vi.mock("@/lib/offlineStore", () => ({ readOfflineWork: readWork }));
vi.mock("@/lib/serverConfig", () => ({ getStoredServerURL: () => "https://server.example.invalid" }));

const persistedTrack = {
  queueItemId: "queue-1",
  mediaItemId: 10,
  locationId: 200,
  title: "Track",
  kind: "audio",
  folderPath: "",
  locationType: "cache",
  streamUrl: "/api/media/200/stream",
  sizeBytes: null,
  availability: "available",
  workId: 1,
  workCode: "RJ00000000",
  workTitle: "Saved title",
  coverUrl: "",
  circle: "",
  progress: null,
  progressRecordable: true,
  lyricsLocationId: null,
  lyricsTitle: "",
} satisfies PlayerTrack;

const location = (locationId: number, locationType: string) => ({
  locationId,
  locationType,
  streamUrl: `/api/media/${locationId}/stream`,
  sourceId: locationId,
  sourceName: locationType,
  availability: locationType === "remote_stream" ? "remote" : "available",
});

function serverTrack(overrides: Partial<PlaybackQueueTrack> = {}): PlaybackQueueTrack {
  return {
    mediaItemId: 10,
    workId: 1,
    locationId: 100,
    title: "Track",
    kind: "audio",
    folderPath: "",
    locationType: "local",
    streamUrl: "/api/media/100/stream",
    availability: "available",
    sizeBytes: 1000,
    durationSeconds: 60,
    progress: { positionSeconds: 20, durationSeconds: 60, completed: false, lastPlayedAt: "2026-01-01 00:00:00" },
    locations: [location(100, "local"), location(200, "cache"), location(300, "remote_stream")],
    lyricsChoices: [
      { mediaItemId: 11, locationId: 110, title: "Track.lrc", path: "RJ00000000/Track.lrc", reason: "same_stem" },
    ],
    preferredLyricsMediaItemId: null,
    lyricsOffsetMs: 250,
    lyricsPreferencePersistable: true,
    ...overrides,
  };
}

function resolver(answer: (items: PlaybackQueueResolveItem[]) => PlaybackQueueResolution) {
  return vi.fn<ResolvePlaybackQueue>(async (items) => answer(items));
}

const exampleWork = {
  id: 1,
  primaryCode: "RJ00000000",
  title: "Example Work",
  coverUrl: "/api/assets/covers/example.jpg",
  circle: "Example Circle",
  voiceActors: ["Example Voice"],
};

describe("resolveQueueTracks", () => {
  it("names at most 100 works in one request, so a long queue of many works resolves in parts", async () => {
    const tracks = Array.from({ length: 150 }, (_, index) => ({
      ...persistedTrack,
      queueItemId: `queue-${index}`,
      mediaItemId: 1000 + index,
      workId: 1 + index,
    }));
    const resolve = resolver((items) => ({
      items: items.map((item) => ({ mediaItemId: item.mediaItemId, workId: item.workId, status: "missing" as const })),
      works: [],
    }));
    const { resolved } = await resolveQueueTracks(tracks, resolve);
    expect(resolve.mock.calls.map(([items]) => new Set(items.map((item) => item.workId)).size)).toEqual([100, 50]);
    expect(resolved.size).toBe(150);
  });
});

describe("revalidatePersistedQueue", () => {
  it("resolves the whole queue in one request and plays each item where the server chooses", async () => {
    const resolve = resolver((items) => ({
      items: items.map((item) => ({ ...item, status: "playable", track: serverTrack() })),
      works: [exampleWork],
    }));
    const queue = Array.from({ length: 40 }, (_, index) => ({ ...persistedTrack, queueItemId: `queue-${index}` }));

    const restored = await revalidatePersistedQueue(queue, resolve);

    expect(resolve).toHaveBeenCalledTimes(1);
    expect(resolve.mock.calls[0][0][0]).toEqual({ mediaItemId: 10, workId: 1, locationId: 200 });
    expect(restored).toHaveLength(40);
    expect(restored[0]).toMatchObject({
      queueItemId: "queue-0",
      locationId: 100,
      locationType: "local",
      streamUrl: "/api/media/100/stream",
      workTitle: "Example Work",
      circle: "Example Circle",
      voiceActors: ["Example Voice"],
      progress: { positionSeconds: 20 },
      lyricsLocationId: 110,
      lyricsTitle: "Track.lrc",
      lyricsOffsetMs: 250,
    });
    expect(restored[0].locations?.map((candidate) => candidate.locationId)).toEqual([100, 200, 300]);
  });

  it("keeps a location the listener picked and tells the server so", async () => {
    const resolve = resolver((items) => ({
      items: items.map((item) => ({
        ...item,
        status: "playable",
        track: serverTrack({ locationId: 200, locationType: "cache", streamUrl: "/api/media/200/stream" }),
      })),
      works: [],
    }));

    const [chosen] = await revalidatePersistedQueue([{ ...persistedTrack, locationChosen: true }], resolve);

    expect(resolve.mock.calls[0][0][0]).toMatchObject({ locationChosen: true });
    expect(chosen).toMatchObject({ locationId: 200, locationChosen: true, workTitle: "Saved title" });

    // An item already playing from the cache stays there, rather than reload
    // from the local copy and start again from 0:00.
    const [automatic] = await revalidatePersistedQueue(
      [persistedTrack],
      resolver((items) => ({
        items: items.map((item) => ({ ...item, status: "playable", track: serverTrack() })),
        works: [],
      })),
    );
    const [playing] = keepPlayingTrackLocation([automatic], persistedTrack);
    expect(playing).toMatchObject({ locationId: 200, streamUrl: "/api/media/200/stream" });
    expect(playing.playbackKey).not.toBe(automatic.playbackKey);
    expect(keepPlayingTrackLocation([automatic], { ...persistedTrack, locationId: 999 })).toEqual([automatic]);
  });

  it("removes missing and unavailable items and keeps the queue when the library cannot be reached", async () => {
    const queue = [
      { ...persistedTrack, queueItemId: "missing" },
      { ...persistedTrack, queueItemId: "offline", mediaItemId: 12 },
      { ...persistedTrack, queueItemId: "playable", mediaItemId: 13 },
    ];
    const statuses = ["missing", "unavailable", "playable"] as const;
    const restored = await revalidatePersistedQueue(
      queue,
      resolver((items) => ({
        items: items.map((item, index) => ({
          ...item,
          status: statuses[index],
          ...(statuses[index] === "playable" ? { track: serverTrack({ mediaItemId: 13 }) } : {}),
        })),
        works: [],
      })),
    );
    expect(restored.map((track) => track.queueItemId)).toEqual(["playable"]);

    const unreachable = vi.fn<ResolvePlaybackQueue>(async () => {
      throw new Error("offline");
    });
    await expect(revalidatePersistedQueue(queue, unreachable)).resolves.toBe(queue);
  });
});

describe("offline queue restore", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("binds the unsent position to the first playable item and closes the one-shot read", async () => {
    const skipped = { ...persistedTrack, availability: OFFLINE_UNAVAILABLE };
    const selected = { ...persistedTrack, queueItemId: "queue-2", mediaItemId: 12, locationId: 202, workId: 2 };
    const report = {
      reportId: "progress-1",
      order: 1,
      mediaItemId: 12,
      locationId: 202,
      positionSeconds: 40,
      durationSeconds: 120,
      completed: false,
    };
    const get = vi.fn(() => ({ result: { ...emptyOutbox(), progress: [{ workId: 2, report }] } }));
    const close = vi.fn();
    const transaction = vi.fn(() => {
      const tx = { objectStore: () => ({ get }), oncomplete: () => {} };
      queueMicrotask(() => tx.oncomplete());
      return tx;
    });
    vi.stubGlobal("indexedDB", {
      open() {
        const request = { result: { close, transaction }, onsuccess: () => {} };
        queueMicrotask(() => request.onsuccess());
        return request;
      },
    });

    const start = () => restoredQueueStart([skipped, selected], skipped.queueItemId, "scope");
    await expect(start()).resolves.toEqual({ queueItemId: selected.queueItemId, positionSeconds: 40 });
    expect(transaction).toHaveBeenCalledWith("outbox", "readonly");
    expect(get).toHaveBeenCalledWith("scope");
    expect(close).toHaveBeenCalledTimes(1);
    report.completed = true;
    await expect(start()).resolves.toMatchObject({ positionSeconds: 0 });
    report.completed = false;
    report.mediaItemId = 13;
    await expect(start()).resolves.toMatchObject({ positionSeconds: 0 });
    expect(close).toHaveBeenCalledTimes(3);
  });

  it("uses the downloaded detail for the selected track when there is no outbox", async () => {
    const skipped = { ...persistedTrack, queueItemId: "queue-2", availability: OFFLINE_UNAVAILABLE };
    readWork.mockResolvedValueOnce({
      servers: { "https://server.example.invalid": { workId: 1 } },
      detail: { id: 1, mediaItems: [{ id: persistedTrack.mediaItemId, progress: serverTrack().progress }] },
    });
    await expect(restoredQueueStart([persistedTrack, skipped], skipped.queueItemId, "scope")).resolves.toEqual({
      queueItemId: persistedTrack.queueItemId,
      positionSeconds: 20,
    });
  });

  it("plays downloaded queue items and keeps the rest in place, unavailable, without asking the server", () => {
    const downloaded = { ...persistedTrack, queueItemId: "queue-1" };
    const streamed = { ...persistedTrack, queueItemId: "queue-2", mediaItemId: 11, locationId: 201 };
    const record = { ...persistedTrack, queueItemId: "queue-3", record: { assetId: 1, folderId: 1 } };
    const cover = "http://localhost/_kikoto_offline/RJ00000000/cover";
    const restored = restoreQueueFromDownloads(
      [downloaded, streamed, record],
      (track) => (track.locationId === 200 ? "http://localhost/_kikoto_offline/RJ00000000/file/01.mp3" : null),
      () => cover,
    );

    expect(restored.map((track) => [track.queueItemId, track.availability, track.coverUrl])).toEqual([
      ["queue-1", "available", cover],
      ["queue-2", OFFLINE_UNAVAILABLE, ""],
      ["queue-3", OFFLINE_UNAVAILABLE, ""],
    ]);
  });
});
