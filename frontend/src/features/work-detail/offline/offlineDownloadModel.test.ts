import { describe, expect, it } from "vitest";

import type { MediaFileLocation, MediaItem, MediaLyricsChoice, WorkDetail } from "@/lib/api";

import { defaultDirectoryRoutingRules } from "../directory/directoryModel";
import {
  audioPlayabilityByName,
  defaultDownloadSelection,
  downloadCandidates,
  downloadRequest,
  preferredDownloadFolder,
  remapDownloadedFiles,
} from "./offlineDownloadModel";

const exampleFolder = { id: 1, root: "library/RJ00000000" };

function location(id: number, path: string, overrides: Partial<MediaFileLocation> = {}): MediaFileLocation {
  const inFolder = path.startsWith(`${exampleFolder.root}/`);
  return {
    id,
    fileSourceId: 1,
    fileSourceCode: "local",
    fileSourceName: "Local",
    locationType: "local",
    path,
    ...(inFolder ? { folderId: exampleFolder.id, relativePath: path.slice(exampleFolder.root.length + 1) } : {}),
    streamUrl: `/api/media/${id}/stream`,
    downloadUrl: "",
    remoteHash: "",
    sizeBytes: 1024,
    durationSeconds: 60,
    availability: "available",
    lastCheckedAt: null,
    ...overrides,
  } as MediaFileLocation;
}

function item(
  id: number,
  kind: "audio" | "text",
  locations: MediaFileLocation[],
  lyricsChoices: MediaLyricsChoice[] = [],
): MediaItem {
  const path = locations[0]?.path ?? "";
  return {
    id,
    parentId: null,
    kind,
    title: path.split("/").pop() ?? path,
    discNo: null,
    trackNo: kind === "audio" ? id : null,
    durationSeconds: kind === "audio" ? 60 : null,
    sizeBytes: 1024,
    fingerprint: `fixture-${id}`,
    progress: null,
    preferredLyricsMediaItemId: null,
    locations: locations.map((entry) => (kind === "audio" ? { ...entry, lyricsChoices } : entry)),
  } as MediaItem;
}

function work(mediaItems: MediaItem[], overrides: Partial<WorkDetail> = {}): WorkDetail {
  return {
    id: 5,
    primaryCode: "RJ00000000",
    title: "Example Work",
    circle: "Example Circle",
    voiceActors: ["Example Voice"],
    tags: [],
    releaseDate: null,
    ageRating: "all",
    durationSeconds: 120,
    description: "",
    coverUrl: "/api/assets/covers/RJ00000000.jpg",
    mediaItems,
    ...overrides,
  } as unknown as WorkDetail;
}

const capabilities = ["audio-mp3", "audio-flac"];

describe("offline download model", () => {
  it("offers each audio file under the media tree's path with the lyrics it plays with", () => {
    const audio = item(
      1,
      "audio",
      [location(101, "library/RJ00000000/Main/01.mp3")],
      [{ lyricsMediaItemId: 2, locationId: 102, reason: "same_stem" }],
    );
    const lyrics = item(2, "text", [location(102, "library/RJ00000000/Main/01.lrc", { streamUrl: "" })]);
    const { audio: offered, text } = downloadCandidates(work([audio, lyrics]), capabilities);

    expect(offered).toMatchObject([
      { treePath: "Main/01.mp3", folderPath: "Main", locationId: 101, lyrics: ["Main/01.lrc"], playability: "direct" },
    ]);
    expect([...text.values()]).toMatchObject([{ treePath: "Main/01.lrc", kind: "text", locationId: 102 }]);
  });

  it("takes the bytes from an available local or cache copy and never from a remote stream", () => {
    const cached = item(1, "audio", [
      location(101, "library/RJ00000000/01.mp3", { availability: "missing" }),
      location(102, "media/RJ00000000/01.mp3", { locationType: "cache", fileSourceName: "Cache" }),
    ]);
    const streamOnly = item(2, "audio", [
      location(201, "RJ00000000/02.mp3", {
        locationType: "remote_stream",
        fileSourceId: 2,
        fileSourceCode: "example_remote_a",
        fileSourceName: "Example Remote A",
      }),
    ]);
    const { audio } = downloadCandidates(work([cached, streamOnly]), capabilities);
    const byItem = new Map(audio.map((file) => [file.mediaItemId, file]));

    // A file the local copy lost is offered from the cache, under the cache path the media tree shows.
    expect(byItem.get(1)).toMatchObject({ treePath: "media/RJ00000000/01.mp3", locationId: 102 });
    // A file only a remote source streams is listed but cannot be downloaded.
    expect(byItem.get(2)).toMatchObject({ treePath: "RJ00000000/02.mp3", locationId: null });
  });

  it("decides offline playability from the extension where the element's capabilities settle it", () => {
    expect(audioPlayabilityByName("01.FLAC", capabilities)).toBe("direct");
    expect(audioPlayabilityByName("01.flac", ["audio-mp3"])).toBe("transcode");
    expect(audioPlayabilityByName("01.wma", capabilities)).toBe("transcode");
    expect(audioPlayabilityByName("01.m4a", capabilities)).toBe("unknown");
  });

  it("starts with what plays offline in the folder playing now", () => {
    const files = downloadCandidates(
      work([
        item(1, "audio", [location(101, "library/RJ00000000/Main/01.mp3")]),
        item(2, "audio", [location(102, "library/RJ00000000/Main/02.wma")]),
        item(3, "audio", [location(103, "library/RJ00000000/Bonus/01.mp3")]),
      ]),
      capabilities,
    ).audio;

    expect(defaultDownloadSelection(files, "Main")).toEqual(new Set(["Main/01.mp3"]));
    expect(defaultDownloadSelection(files, null)).toEqual(new Set(["Main/01.mp3", "Bonus/01.mp3"]));
  });

  it("starts with the folder the folder rules prefer when nothing of the work is playing", () => {
    const detail = work([
      item(1, "audio", [location(101, "library/RJ00000000/Bonus/01.mp3")]),
      item(2, "audio", [location(102, "library/RJ00000000/Main/wav/01.wav")]),
      item(3, "audio", [location(103, "library/RJ00000000/Main/mp3/01.mp3")]),
    ]);
    const files = downloadCandidates(detail, capabilities).audio;
    const preferred = preferredDownloadFolder(detail, defaultDirectoryRoutingRules);

    expect(preferred).toBe("Main/mp3");
    expect(defaultDownloadSelection(files, null, preferred)).toEqual(new Set(["Main/mp3/01.mp3"]));
    expect(defaultDownloadSelection(files, "Bonus", preferred)).toEqual(new Set(["Bonus/01.mp3"]));
  });

  it("requests the selected files, their parsed lyrics, the server cover, and the mapping", () => {
    const audio = item(
      1,
      "audio",
      [location(101, "library/RJ00000000/01.mp3")],
      [{ lyricsMediaItemId: 2, locationId: 102, reason: "same_stem" }],
    );
    const lyrics = item(2, "text", [location(102, "library/RJ00000000/01.vtt", { streamUrl: "", sizeBytes: 10 })]);
    const other = item(3, "audio", [location(103, "library/RJ00000000/02.mp3")]);
    const detail = work([audio, lyrics, other]);
    const candidates = downloadCandidates(detail, capabilities);
    const request = downloadRequest({
      work: detail,
      mediaWorkId: 9,
      serverUrl: "https://server-a.example.invalid",
      audio: candidates.audio,
      text: candidates.text,
      selected: new Set(["01.mp3"]),
    });

    expect(request.files).toEqual([
      { treePath: "01.mp3", kind: "audio", size: 1024, source: "/api/media/101/download", lyrics: ["01.vtt"] },
      {
        treePath: "01.vtt",
        kind: "text",
        size: 10,
        source: "/api/media/102/download",
        parsedLyrics: "/api/media/102/text?format=lyrics",
      },
    ]);
    expect(request.mapping).toEqual({
      serverUrl: "https://server-a.example.invalid",
      workId: 5,
      mediaWorkId: 9,
      files: { "01.mp3": { mediaItemId: 1, locationId: 101 }, "01.vtt": { mediaItemId: 2, locationId: 102 } },
    });
    expect(request.cover).toBe("/api/assets/covers/RJ00000000.jpg");
    expect(request.detail).toBe(detail);

    const external = downloadRequest({
      work: work([audio], { coverUrl: "https://source.example.invalid/cover.jpg" }),
      mediaWorkId: 9,
      serverUrl: "https://server-a.example.invalid",
      audio: candidates.audio,
      text: candidates.text,
      selected: new Set(["01.mp3"]),
    });
    expect(external).not.toHaveProperty("cover");
  });

  it("leaves out a finished file whose size the server's file of the same path no longer has", () => {
    const changed = item(1, "audio", [location(101, "library/RJ00000000/01.mp3", { sizeBytes: 2048 })]);
    const kept = item(2, "audio", [location(102, "library/RJ00000000/02.mp3")]);
    const added = item(3, "audio", [location(103, "library/RJ00000000/03.mp3")]);
    const detail = work([changed, kept, added]);
    const candidates = downloadCandidates(detail, capabilities);

    const request = downloadRequest({
      work: detail,
      mediaWorkId: 9,
      serverUrl: "https://server-b.example.invalid",
      audio: candidates.audio,
      text: candidates.text,
      selected: new Set(["01.mp3", "02.mp3", "03.mp3"]),
      downloaded: [
        { treePath: "01.mp3", kind: "audio", size: 1024, state: "complete", hasParsedLyrics: false },
        { treePath: "02.mp3", kind: "audio", size: 1024, state: "complete", hasParsedLyrics: false },
      ],
    });

    expect(Object.keys(request.mapping.files)).toEqual(["02.mp3", "03.mp3"]);
    expect(request.files.map((file) => file.treePath)).toEqual(["02.mp3", "03.mp3"]);
  });

  it("maps downloaded files to a server's current numbers by tree path and size", () => {
    const current = work([
      item(10, "audio", [location(110, "library/RJ00000000/01.mp3")]),
      item(11, "audio", [location(111, "library/RJ00000000/02.mp3", { sizeBytes: 2048 })]),
      item(12, "audio", [location(112, "library/RJ00000000/03.mp3")]),
    ]);
    const mapping = remapDownloadedFiles({
      work: current,
      mediaWorkId: 9,
      serverUrl: "https://server-b.example.invalid",
      downloaded: [
        { treePath: "01.mp3", kind: "audio", size: 1024, state: "complete", hasParsedLyrics: false },
        { treePath: "02.mp3", kind: "audio", size: 1024, state: "complete", hasParsedLyrics: false },
        { treePath: "03.mp3", kind: "audio", size: null, state: "complete", hasParsedLyrics: false },
        { treePath: "gone.mp3", kind: "audio", size: 1024, state: "complete", hasParsedLyrics: false },
      ],
    });

    expect(mapping.files).toEqual({
      "01.mp3": { mediaItemId: 10, locationId: 110 },
      "03.mp3": { mediaItemId: 12, locationId: 112 },
    });
  });
});
