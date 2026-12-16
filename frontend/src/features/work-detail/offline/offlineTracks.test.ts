import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { WorkDetail } from "@/lib/api";
import type { OfflineWork } from "@/lib/offlineStore";

vi.mock("@capacitor/core", () => ({
  Capacitor: { getPlatform: () => "android", isPluginAvailable: () => true },
  registerPlugin: () => ({}),
}));
vi.mock("@capacitor/preferences", () => ({ Preferences: {} }));

import { offlineResumePoint, offlineWorkTracks } from "./offlineTracks";

const SERVER = "https://server-a.example.invalid";
const ORIGIN = "http://localhost";

function snapshot(): WorkDetail {
  return {
    id: 5,
    primaryCode: "RJ00000000",
    title: "Example Work",
    mediaItems: [
      {
        id: 11,
        durationSeconds: 60,
        progress: { positionSeconds: 12, completed: false, lastPlayedAt: "2026-01-01T00:00:00Z" },
      },
      {
        id: 12,
        durationSeconds: 90,
        progress: { positionSeconds: 30, completed: false, lastPlayedAt: "2026-01-02T00:00:00Z" },
      },
    ],
  } as unknown as WorkDetail;
}

function download(servers: OfflineWork["servers"]): OfflineWork {
  return {
    primaryCode: "RJ00000000",
    title: "Example Work",
    circle: "Example Circle",
    location: { kind: "private" },
    state: "complete",
    error: null,
    downloadedBytes: 300,
    totalBytes: 300,
    fileCount: 4,
    completeFileCount: 3,
    hasCover: true,
    downloadedAt: "2026-01-01T00:00:00Z",
    serverUnavailable: null,
    work: {
      title: "Example Work",
      circle: "Example Circle",
      voiceActors: ["Example Voice"],
      tags: [],
      releaseDate: null,
      ageRating: "all",
      durationSeconds: null,
      description: "",
    },
    files: [
      { treePath: "02.mp3", kind: "audio", size: 100, state: "complete", hasParsedLyrics: false },
      {
        treePath: "01.mp3",
        kind: "audio",
        size: 100,
        state: "complete",
        lyrics: ["01.vtt"],
        hasParsedLyrics: false,
      },
      { treePath: "03.mp3", kind: "audio", size: 100, state: "pending", hasParsedLyrics: false },
      { treePath: "01.vtt", kind: "text", size: 10, state: "complete", hasParsedLyrics: true },
    ],
    detail: snapshot(),
    servers,
  };
}

const mapped: OfflineWork["servers"] = {
  [SERVER]: {
    serverUrl: SERVER,
    workId: 5,
    mediaWorkId: 5,
    checkedAt: "2026-01-01T00:00:00Z",
    files: {
      "01.mp3": { mediaItemId: 11, locationId: 21 },
      "01.vtt": { mediaItemId: 13, locationId: 23 },
    },
  },
};

describe("offline tracks", () => {
  beforeEach(() => vi.stubGlobal("location", { origin: ORIGIN }));
  afterEach(() => vi.unstubAllGlobals());

  it("plays finished files locally and records progress only for files the server maps", () => {
    const [first, second, ...rest] = offlineWorkTracks(download(mapped), SERVER);

    expect(rest).toEqual([]);
    expect(first).toMatchObject({
      mediaItemId: 11,
      locationId: 21,
      workId: 5,
      progressRecordable: true,
      streamUrl: `${ORIGIN}/_kikoto_offline/RJ00000000/file/01.mp3`,
      coverUrl: `${ORIGIN}/_kikoto_offline/RJ00000000/cover`,
      durationSeconds: 60,
      lyricsLocationId: 23,
    });
    expect(first.lyricsChoices?.[0]?.url).toBe(`${ORIGIN}/_kikoto_offline/RJ00000000/lyrics/01.vtt`);
    expect(second).toMatchObject({ title: "02.mp3", workId: 0, progressRecordable: false });
    expect(second.mediaItemId).toBeLessThan(0);
    expect(second.locationId).toBeLessThan(0);
  });

  it("records nothing on a server address the download was never opened on", () => {
    const tracks = offlineWorkTracks(download(mapped), "https://server-b.example.invalid");
    expect(tracks.map((track) => track.progressRecordable)).toEqual([false, false]);
    expect(tracks.every((track) => track.mediaItemId < 0 && track.workId === 0)).toBe(true);
  });

  it("resumes from the newest unsent cursor, otherwise from the saved detail", () => {
    const work = download({
      [SERVER]: {
        ...mapped[SERVER],
        files: { ...mapped[SERVER].files, "02.mp3": { mediaItemId: 12, locationId: 22 } },
      },
    });
    const tracks = offlineWorkTracks(work, SERVER);

    expect(
      offlineResumePoint(
        tracks,
        { mediaItemId: 11, locationId: 21, positionSeconds: 40, completed: false },
        snapshot(),
      ),
    ).toMatchObject({ track: { mediaItemId: 11 }, positionSeconds: 40 });
    // A finished track starts from its beginning, as a restored queue starts it.
    expect(
      offlineResumePoint(tracks, { mediaItemId: 11, locationId: 21, positionSeconds: 60, completed: true }, snapshot()),
    ).toMatchObject({ track: { mediaItemId: 11 }, positionSeconds: 0 });
    expect(offlineResumePoint(tracks, null, snapshot())).toMatchObject({
      track: { mediaItemId: 12 },
      positionSeconds: 30,
    });
    expect(offlineResumePoint(tracks, null, null)).toBeNull();
  });
});
