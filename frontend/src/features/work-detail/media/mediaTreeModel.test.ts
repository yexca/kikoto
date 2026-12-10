import { describe, expect, it } from "vitest";

import type { MediaItem, MediaLyricsChoice, RemoteTrack } from "@/lib/api";
import {
  buildRemoteTree,
  buildTree,
  directoryLyricsAttachments,
  flattenTracks,
  flattenTreeFiles,
  folderPlaybackTracks,
  formatDuration,
  formatTrackDuration,
  remoteSelectablePaths,
  toPlayerTrack,
  toRemotePreviewPlayerTrack,
  treePathForTrack,
  treeStats,
} from "./mediaTreeModel";

/** An item whose local location carries the lyrics choices the server ranks for it. */
function withLyricsChoices(item: MediaItem, lyricsChoices: MediaLyricsChoice[]): MediaItem {
  return { ...item, locations: item.locations.map((location) => ({ ...location, lyricsChoices })) };
}

/** The work folder the fixtures' files lie in, as the server names it on their locations. */
const exampleFolder = { id: 1, root: "library/RJ00000000" };

function localMediaItem(
  id: number,
  kind: "audio" | "text" | "image",
  path: string,
  folder: { id: number; root: string } = exampleFolder,
): MediaItem {
  const pathParts = path.split("/");
  const inFolder = path.startsWith(`${folder.root}/`);
  return {
    id,
    parentId: null,
    kind,
    title: pathParts[pathParts.length - 1] ?? path,
    discNo: null,
    trackNo: kind === "audio" ? id : null,
    durationSeconds: kind === "audio" ? 60 : null,
    sizeBytes: 1024,
    fingerprint: `fixture-${id}`,
    progress: null,
    preferredLyricsMediaItemId: null,
    locations: [
      {
        id: id + 100,
        fileSourceId: 1,
        fileSourceCode: "local",
        fileSourceName: "Local",
        locationType: "local",
        path,
        ...(inFolder ? { folderId: folder.id, relativePath: path.slice(folder.root.length + 1) } : {}),
        streamUrl: kind === "audio" ? `/api/media/${id + 100}/stream` : "",
        downloadUrl: "",
        remoteHash: "",
        sizeBytes: 1024,
        durationSeconds: kind === "audio" ? 60 : null,
        availability: "available",
        lastCheckedAt: null,
      },
    ],
  };
}

describe("mediaTreeModel", () => {
  it("formats aggregate durations without showing zero minutes", () => {
    expect(formatDuration(10)).toBe("<1m");
    expect(formatDuration(3720)).toBe("1h 02m");
  });

  it("formats per-track durations with second precision", () => {
    expect(formatTrackDuration(10)).toBe("0:10");
    expect(formatTrackDuration(754)).toBe("12:34");
    expect(formatTrackDuration(3754)).toBe("1:02:34");
    expect(formatTrackDuration(null)).toBe("");
  });

  it("builds a local tree for one selected source and keeps the server's playback locations", () => {
    const item = {
      id: 11,
      title: "01.mp3",
      kind: "audio",
      fingerprint: "fingerprint",
      durationSeconds: 90,
      progress: null,
      locations: [
        {
          id: 21,
          fileSourceId: 1,
          fileSourceName: "Local",
          locationType: "local",
          path: "library/RJ00000001/audio/01.mp3",
          folderId: 1,
          relativePath: "audio/01.mp3",
          streamUrl: "/api/media/21/stream",
          downloadUrl: "",
          availability: "available",
          sizeBytes: 1024,
          durationSeconds: 90,
        },
        {
          id: 22,
          fileSourceId: 1,
          fileSourceName: "Cache",
          locationType: "cache",
          path: "media/01.mp3",
          streamUrl: "/api/media/22/stream",
          downloadUrl: "",
          availability: "available",
          sizeBytes: 1024,
          durationSeconds: 90,
        },
      ],
      playbackLocations: [
        {
          locationId: 21,
          locationType: "local",
          streamUrl: "/api/media/21/stream",
          sourceId: 1,
          sourceName: "Local",
          availability: "available",
        },
        {
          locationId: 22,
          locationType: "cache",
          streamUrl: "/api/media/22/stream",
          sourceId: 1,
          sourceName: "Cache",
          availability: "available",
        },
      ],
    } as MediaItem;

    const tree = buildTree([item], 1);
    const tracks = flattenTracks(tree);

    expect(tracks).toHaveLength(1);
    expect(tracks[0].sourcePath).toBe("audio/01.mp3");
    expect(tracks[0].locations.map((location) => location.locationId)).toEqual([21, 22]);
    expect(treeStats(tree)).toMatchObject({ files: 1, audio: 1, sizeBytes: 1024, durationSeconds: 90 });
  });

  it("finds a playing file's displayed directory path", () => {
    const tree = buildTree(
      [
        localMediaItem(1, "audio", "library/RJ00000000/Main/01.mp3"),
        localMediaItem(2, "audio", "library/RJ00000000/Bonus/02.mp3"),
      ],
      1,
    );
    const track = flattenTracks(tree).find((candidate) => candidate.locationId === 101);

    expect(track).toBeDefined();
    expect(treePathForTrack(tree, { playbackKey: track?.playbackKey })).toEqual(["Main"]);
  });

  it("keeps a collapsed single-child directory in the displayed path", () => {
    const tree = buildTree(
      [
        localMediaItem(1, "audio", "library/RJ00000000/root.mp3"),
        localMediaItem(2, "audio", "library/RJ00000000/Folder/Inner/Sub/02.mp3"),
      ],
      1,
    );
    const track = flattenTracks(tree).find((candidate) => candidate.locationId === 102);

    expect(track).toBeDefined();
    expect(treePathForTrack(tree, { playbackKey: track?.playbackKey })).toEqual(["Folder", "Inner/Sub"]);
  });

  it("shows display names beside real names without changing paths or playback order", () => {
    const withDisplayPath = (item: MediaItem, displayPath: string): MediaItem => ({
      ...item,
      locations: item.locations.map((location) => ({ ...location, displayPath })),
    });
    const tree = buildTree(
      [
        withDisplayPath(
          localMediaItem(1, "audio", "library/RJ00000000/Main/01 b.mp3"),
          "library/RJ00000000/本篇/甲.mp3",
        ),
        withDisplayPath(
          localMediaItem(2, "audio", "library/RJ00000000/Main/02 a.mp3"),
          "library/RJ00000000/本篇/02 a.mp3",
        ),
        // A file without names may come first; its folder still takes the name a later file carries.
        localMediaItem(4, "audio", "library/RJ00000000/Bonus/Inner/Deep/04.mp3"),
        withDisplayPath(
          localMediaItem(3, "audio", "library/RJ00000000/Bonus/Inner/Deep/03.mp3"),
          "library/RJ00000000/特典/内层/Deep/03.mp3",
        ),
      ],
      1,
    );
    const main = tree.children.get("Main");
    expect(main?.displayName).toBe("本篇");
    expect(main?.files.map((file) => [file.title, file.displayTitle])).toEqual([
      ["01 b.mp3", "甲.mp3"],
      ["02 a.mp3", undefined],
    ]);
    const bonus = tree.children.get("Bonus");
    expect(bonus?.displayName).toBe("特典");
    // A collapsed chain keeps each folder's own name.
    expect(bonus?.children.get("Inner/Deep")?.displayName).toBe("内层/Deep");
    expect(flattenTracks(tree).map((track) => track.sourcePath)).toEqual([
      "Bonus/Inner/Deep/03.mp3",
      "Bonus/Inner/Deep/04.mp3",
      "Main/01 b.mp3",
      "Main/02 a.mp3",
    ]);
  });

  it("returns the root path for a root file and falls back to its location id", () => {
    const tree = buildTree([localMediaItem(1, "audio", "library/RJ00000000/root.mp3")], 1);

    expect(treePathForTrack(tree, { playbackKey: "location:missing", locationId: 101 })).toEqual([]);
    expect(treePathForTrack(tree, { playbackKey: "location:missing", locationId: 999 })).toBeNull();
  });

  it("hides items whose selected source only has missing locations", () => {
    const item = {
      id: 11,
      title: "01.mp3",
      kind: "audio",
      fingerprint: "fingerprint",
      durationSeconds: 90,
      progress: null,
      locations: [
        {
          id: 21,
          fileSourceId: 1,
          fileSourceName: "Missing local",
          locationType: "local",
          path: "library/RJ00000001/audio/01.mp3",
          streamUrl: "",
          downloadUrl: "",
          availability: "missing",
          sizeBytes: 1024,
          durationSeconds: 90,
        },
        {
          id: 31,
          fileSourceId: 2,
          fileSourceName: "Available local",
          locationType: "local",
          path: "backup/RJ00000001/audio/01.mp3",
          streamUrl: "/api/media/31/stream",
          downloadUrl: "",
          availability: "available",
          sizeBytes: 1024,
          durationSeconds: 90,
        },
      ],
    } as MediaItem;

    expect(treeStats(buildTree([item], 1)).files).toBe(0);
    expect(flattenTracks(buildTree([item], null))[0]).toMatchObject({ locationId: 31 });
  });

  it("keeps available non-playable files in the directory tree", () => {
    const item = {
      id: 12,
      title: "cover.jpg",
      kind: "image",
      fingerprint: "cover-fingerprint",
      durationSeconds: null,
      progress: null,
      locations: [
        {
          id: 24,
          fileSourceId: 1,
          fileSourceName: "Local",
          locationType: "local",
          path: "library/RJ00000001/cover.jpg",
          folderId: 1,
          relativePath: "cover.jpg",
          streamUrl: "",
          downloadUrl: "/api/media/24/download",
          availability: "available",
          sizeBytes: 2048,
          durationSeconds: null,
        },
      ],
    } as MediaItem;

    const tree = buildTree([item], 1);

    expect(treeStats(tree)).toMatchObject({ files: 1, playable: 0, sizeBytes: 2048 });
    expect(tree.files[0]).toMatchObject({ kind: "image", locationId: 24, title: "cover.jpg" });
    expect(flattenTracks(tree)).toHaveLength(0);
  });

  it("marks only same-folder matched lyrics as collapsible directory attachments", () => {
    const audio = withLyricsChoices(localMediaItem(1, "audio", "library/RJ00000000/Main/01.mp3"), [
      { lyricsMediaItemId: 2, locationId: 102, reason: "same_stem" },
      { lyricsMediaItemId: 4, locationId: 104, reason: "same_stem" },
    ]);
    const sidecar = localMediaItem(2, "text", "library/RJ00000000/Main/01.lrc");
    const notes = localMediaItem(3, "text", "library/RJ00000000/Main/notes.txt");
    const otherFolder = localMediaItem(4, "text", "library/RJ00000000/Bonus/01.vtt");
    const tree = buildTree([audio, sidecar, notes, otherFolder], 1);
    const track = flattenTracks(tree)[0];
    const attachments = directoryLyricsAttachments(tree);

    expect(track).not.toHaveProperty("lyricsMatchPath");
    expect(track.lyricsChoices).toMatchObject([
      { locationId: 102, reason: "same_stem", displayPath: "Main/01.lrc" },
      { locationId: 104, reason: "same_stem", displayPath: "Bonus/01.vtt" },
    ]);
    expect(attachments.hiddenLocationIds).toEqual(new Set([102]));
    expect(attachments.sharedLocationIds.size).toBe(0);
  });

  it("uses a library lyrics assignment as the automatic choice for directory rows and playback", () => {
    const audio = withLyricsChoices(
      { ...localMediaItem(1, "audio", "library/RJ00000000/Main/01.mp3"), assignedLyricsMediaItemId: 4 },
      [
        { lyricsMediaItemId: 4, locationId: 104, reason: "assigned" },
        { lyricsMediaItemId: 2, locationId: 102, reason: "same_stem" },
      ],
    );
    const sidecar = localMediaItem(2, "text", "library/RJ00000000/Main/01.lrc");
    const translated = localMediaItem(4, "text", "library/RJ00000000/Translated/Track1.vtt");
    const tree = buildTree([audio, sidecar, translated], 1);
    const track = flattenTracks(tree)[0];

    expect(track.lyricsChoices).toMatchObject([
      { locationId: 104, reason: "assigned", displayPath: "Translated/Track1.vtt" },
      { locationId: 102, reason: "same_stem" },
    ]);
    expect(track.autoLyricsLocationId).toBe(104);
    const work = {
      id: 1,
      primaryCode: "RJ00000000",
      mediaItems: [audio, sidecar, translated],
    } as Parameters<typeof toPlayerTrack>[1];
    expect(toPlayerTrack({ ...track, lyricsChoices: undefined }, work).lyricsLocationId).toBe(104);
  });

  it("collapses one generic folder lyric without duplicating its attachment row per audio", () => {
    const sharedChoice: MediaLyricsChoice = { lyricsMediaItemId: 3, locationId: 103, reason: "shared_folder" };
    const first = withLyricsChoices(localMediaItem(1, "audio", "library/RJ00000000/Main/01.mp3"), [sharedChoice]);
    const second = withLyricsChoices(localMediaItem(2, "audio", "library/RJ00000000/Main/02.mp3"), [sharedChoice]);
    const shared = localMediaItem(3, "text", "library/RJ00000000/Main/lyrics.lrc");
    const tree = buildTree([first, second, shared], 1);
    const attachments = directoryLyricsAttachments(tree);

    expect(flattenTracks(tree).every((track) => track.lyricsChoices?.[0]?.locationId === 103)).toBe(true);
    expect(attachments.hiddenLocationIds).toEqual(new Set([103]));
    expect(attachments.sharedLocationIds).toEqual(new Set([103]));
  });

  it("builds remote preview paths without turning folders into playable tracks", () => {
    const remoteTracks = [
      {
        type: "folder",
        title: "Disc 1",
        children: [
          {
            type: "audio",
            title: "01.mp3",
            streamUrl: "/remote/01",
            downloadUrl: "/remote/01/download",
            sizeBytes: 2048,
            durationSeconds: 120,
            cacheAvailable: false,
            cacheLocationId: null,
            cachePath: "",
            localAvailable: false,
            localLocationId: null,
            localPath: "",
          },
        ],
      },
    ] as RemoteTrack[];

    const tree = buildRemoteTree(remoteTracks);

    expect(flattenTracks(tree)).toHaveLength(1);
    expect(remoteSelectablePaths(tree)).toEqual(["Disc 1/01.mp3"]);
  });

  it("plays folders before same-level files and uses natural numeric order for both", () => {
    const audio = (title: string): RemoteTrack => ({
      type: "audio",
      title,
      hash: "",
      streamUrl: `/remote/${title}`,
      downloadUrl: "",
      durationSeconds: null,
      sizeBytes: null,
      cacheAvailable: false,
      cacheLocationId: null,
      cachePath: "",
      localAvailable: false,
      localLocationId: null,
      localPath: "",
      children: [],
    });
    const folder = (title: string): RemoteTrack => ({
      type: "folder",
      title,
      hash: "",
      streamUrl: "",
      downloadUrl: "",
      durationSeconds: null,
      sizeBytes: null,
      cacheAvailable: false,
      cacheLocationId: null,
      cachePath: "",
      localAvailable: false,
      localLocationId: null,
      localPath: "",
      children: [audio(`folder-${title}.mp3`)],
    });
    const tree = buildRemoteTree([
      audio("10.mp3"),
      folder("10"),
      audio("2.mp3"),
      folder("2"),
      audio("1.mp3"),
      folder("1"),
    ]);

    expect(flattenTracks(tree).map((track) => track.title)).toEqual([
      "folder-1.mp3",
      "folder-2.mp3",
      "folder-10.mp3",
      "1.mp3",
      "2.mp3",
      "10.mp3",
    ]);
    expect(folderPlaybackTracks(tree).map((track) => track.title)).toEqual(["1.mp3", "2.mp3", "10.mp3"]);
  });

  it("uses source, work, and path for remote playback identity", () => {
    const remoteTracks = [
      {
        type: "audio",
        title: "01.mp3",
        streamUrl: "/remote/01",
        downloadUrl: "/remote/01/download",
        cacheAvailable: false,
        cacheLocationId: null,
        cachePath: "",
        localAvailable: false,
        localLocationId: null,
        localPath: "",
      },
    ] as RemoteTrack[];

    const first = flattenTracks(buildRemoteTree(remoteTracks, { sourceId: 7, workCode: "TEST-WORK-001" }))[0];
    const second = flattenTracks(buildRemoteTree(remoteTracks, { sourceId: 8, workCode: "TEST-WORK-002" }))[0];

    expect(first.playbackKey).toBeTruthy();
    expect(second.playbackKey).toBeTruthy();
    expect(first.playbackKey).not.toBe(second.playbackKey);
    expect(
      toRemotePreviewPlayerTrack(first, {
        sourceId: 7,
        sourceCode: "remote_a",
        sourceName: "Remote A",
        remoteId: "remote-1",
        primaryCode: "TEST-WORK-001",
        remoteCode: "TEST-WORK-001",
        title: "Work",
        coverUrl: "",
        sourceUrl: "",
        publicWorkUrl: "",
        circle: "",
        rating: null,
        sales: null,
        price: null,
        ageRating: "",
        releaseDate: "",
        durationSeconds: null,
        tags: [],
        voiceActors: [],
        importStatus: "remote_only",
        workId: null,
        metadataPresentation: { defaultVariantKey: "", variants: [] },
        tracks: remoteTracks,
        languageEditions: [],
      }).playbackKey,
    ).toBe(first.playbackKey);
  });

  it("reads the remote lyrics the server ranks and keeps the remote URL on the player track", () => {
    const remoteTracks = [
      {
        type: "audio",
        title: "01.wma",
        lyricsChoices: [{ path: "01.lrc", reason: "same_stem" }],
        streamUrl: "https://media.invalid/01.wma",
        downloadUrl: "",
        cacheAvailable: false,
        cacheLocationId: null,
        cachePath: "",
        localAvailable: false,
        localLocationId: null,
        localPath: "",
      },
      {
        type: "text",
        title: "01.lrc",
        streamUrl: "https://media.invalid/01.lrc",
        downloadUrl: "",
        cacheAvailable: false,
        cacheLocationId: null,
        cachePath: "",
        localAvailable: false,
        localLocationId: null,
        localPath: "",
      },
    ] as RemoteTrack[];
    const tree = buildRemoteTree(remoteTracks, { sourceId: 7, workCode: "RJ00000000" });
    const audio = flattenTracks(tree)[0];
    const playerTrack = toRemotePreviewPlayerTrack(audio, {
      sourceId: 7,
      sourceCode: "remote_a",
      sourceName: "Remote A",
      remoteId: "remote-1",
      primaryCode: "RJ00000000",
      remoteCode: "RJ00000000",
      title: "Work",
      coverUrl: "",
      sourceUrl: "",
      publicWorkUrl: "",
      circle: "",
      rating: null,
      sales: null,
      price: null,
      ageRating: "",
      releaseDate: "",
      durationSeconds: null,
      tags: [],
      voiceActors: [],
      importStatus: "remote_only",
      workId: null,
      metadataPresentation: { defaultVariantKey: "", variants: [] },
      tracks: remoteTracks,
      languageEditions: [],
    });
    expect(playerTrack.lyricsChoices?.[0]).toMatchObject({
      title: "01.lrc",
      url: "/api/remote-sources/7/works/RJ00000000/text?path=01.lrc",
    });
    expect(playerTrack.lyricsLocationId).toBeLessThan(0);
  });

  it("includes video with audio in playback and excludes known silent video", () => {
    const videoItem = (id: number, hasAudio: boolean) =>
      ({
        id,
        title: `${id}.mp4`,
        kind: "video",
        hasAudio,
        fingerprint: `video-${id}`,
        durationSeconds: 45,
        progress: null,
        locations: [
          {
            id: id + 100,
            fileSourceId: 1,
            fileSourceName: "Local",
            locationType: "local",
            path: `library/RJ00000001/${id}.mp4`,
            streamUrl: `/api/media/${id + 100}/stream`,
            downloadUrl: "",
            availability: "available",
            sizeBytes: 4096,
            durationSeconds: 45,
          },
        ],
      }) as MediaItem;
    const tree = buildTree([videoItem(1, true), videoItem(2, false)], 1);

    expect(flattenTracks(tree).map((track) => track.mediaItemId)).toEqual([1]);
    expect(treeStats(tree)).toMatchObject({ files: 2, video: 2, playable: 1, durationSeconds: 45 });
  });

  it("keeps remote video as video in the player queue", () => {
    const tree = buildRemoteTree([
      {
        type: "video",
        title: "bonus.mp4",
        hash: "video-hash",
        streamUrl: "/remote/bonus",
        downloadUrl: "",
        sizeBytes: 2048,
        durationSeconds: 30,
        cacheAvailable: false,
        cacheLocationId: null,
        cachePath: "",
        localAvailable: false,
        localLocationId: null,
        localPath: "",
        children: [],
      },
    ] as RemoteTrack[]);

    expect(flattenTracks(tree)).toMatchObject([{ kind: "video", hasAudio: null }]);
  });

  it("routes remote video previews through the same-origin media proxy", () => {
    const tree = buildRemoteTree(
      [
        {
          type: "file",
          title: "bonus.avi",
          hash: "video-hash",
          streamUrl: "https://media.invalid/bonus.avi",
          downloadUrl: "",
          sizeBytes: 2048,
          durationSeconds: 30,
          cacheAvailable: false,
          cacheLocationId: null,
          cachePath: "",
          localAvailable: false,
          localLocationId: null,
          localPath: "",
          children: [],
        },
      ] as RemoteTrack[],
      { sourceId: 7, workCode: "RJ00000001" },
    );
    const file = flattenTracks(tree)[0];
    expect(file.kind).toBe("video");
    expect(file.streamUrl).toBe("/api/remote-sources/7/works/RJ00000001/media?path=bonus.avi");
  });

  it("keeps an explicit remote text type despite a video-like extension", () => {
    const tree = buildRemoteTree(
      [
        {
          type: "text",
          title: "captions.ts",
          hash: "text-hash",
          streamUrl: "https://media.invalid/captions.ts",
          downloadUrl: "",
          sizeBytes: 128,
          durationSeconds: null,
          cacheAvailable: false,
          cacheLocationId: null,
          cachePath: "",
          localAvailable: false,
          localLocationId: null,
          localPath: "",
          children: [],
        },
      ] as RemoteTrack[],
      { sourceId: 7, workCode: "RJ00000001" },
    );
    expect(flattenTreeFiles(tree)).toMatchObject([{ kind: "text", streamUrl: "https://media.invalid/captions.ts" }]);
  });

  it("offers a remote text preview for exactly the files the server reads as text", () => {
    const remoteFile = (type: string, title: string) =>
      ({
        type,
        title,
        hash: `${title}-hash`,
        streamUrl: `https://media.invalid/${title}`,
        downloadUrl: "",
        sizeBytes: 128,
        durationSeconds: null,
        cacheAvailable: false,
        cacheLocationId: null,
        cachePath: "",
        localAvailable: false,
        localLocationId: null,
        localPath: "",
        children: [],
      }) as RemoteTrack;
    const textExtensions = [
      ".txt",
      ".md",
      ".json",
      ".lrc",
      ".cue",
      ".srt",
      ".vtt",
      ".ass",
      ".ssa",
      ".csv",
      ".log",
      ".ini",
      ".yaml",
      ".yml",
    ];
    const tree = buildRemoteTree(
      [
        ...textExtensions.map((extension) => remoteFile("file", `file${extension}`)),
        remoteFile("text", "listed-as-text.nfo"),
        remoteFile("file", "archive.zip"),
        remoteFile("audio", "track.mp3"),
      ],
      { sourceId: 7, workCode: "RJ00000001" },
    );
    const previewable = flattenTreeFiles(tree)
      .filter((file) => file.textPreviewUrl !== "")
      .map((file) => file.title)
      .sort();

    expect(previewable).toEqual(
      [...textExtensions.map((extension) => `file${extension}`), "listed-as-text.nfo"].sort(),
    );
    expect(flattenTreeFiles(tree).find((file) => file.title === "file.cue")?.textPreviewUrl).toBe(
      "/api/remote-sources/7/works/RJ00000001/text?path=file.cue",
    );
  });

  it("reads cached files through the media asset route, like local ones", () => {
    const item = localMediaItem(5, "text", "media/example_remote_a/RJ00000000/cover.png");
    item.locations[0] = { ...item.locations[0], locationType: "cache", fileSourceId: 7 };
    const [file] = flattenTreeFiles(buildTree([item], 7));

    expect(file.assetUrl).toBe(`/api/media/105/asset?v=${encodeURIComponent("fixture-5:1024")}`);
    expect(file.textPreviewUrl).toBe("");
  });

  it("offers stored images as server-made tiles and previews, and plays an animated GIF whole", () => {
    const files = flattenTreeFiles(
      buildTree(
        [
          localMediaItem(5, "image", "library/RJ00000000/art/page.png"),
          localMediaItem(6, "image", "library/RJ00000000/art/loop.GIF"),
        ],
        null,
      ),
    );
    const revision = encodeURIComponent("fixture-5:1024");

    expect(files.find((file) => file.title === "page.png")).toMatchObject({
      assetUrl: `/api/media/105/asset?v=${revision}`,
      imageTileUrl: `/api/media/105/thumbnail?size=tile&v=${revision}`,
      imagePreviewUrl: `/api/media/105/thumbnail?size=screen&v=${revision}`,
    });
    const gif = files.find((file) => file.title === "loop.GIF");
    expect(gif?.imageTileUrl).toContain("size=tile");
    expect(gif?.imagePreviewUrl).toBeUndefined();
  });

  it("shows one folder per copy when a work's local files lie in several folders", () => {
    // Folder names need not carry the work code, and names that differ only in case are different folders.
    const main = { id: 1, root: "library/Example Folder" };
    const lower = { id: 2, root: "library/example folder" };
    const archive = { id: 3, root: "archive/Example Folder" };
    const single = buildTree([localMediaItem(1, "audio", "library/Example Folder/mp3/01.mp3", main)], null);
    // A work in one folder shows that folder's contents, without naming the folder.
    expect(flattenTreeFiles(single).map((file) => file.sourcePath)).toEqual(["mp3/01.mp3"]);

    const tree = buildTree(
      [
        localMediaItem(1, "audio", "library/Example Folder/mp3/01.mp3", main),
        localMediaItem(2, "audio", "library/example folder/01.mp3", lower),
        localMediaItem(3, "audio", "archive/Example Folder/mp3/01.mp3", archive),
      ],
      null,
    );
    // Folders that share a name are told apart by their parent folder.
    expect(
      flattenTreeFiles(tree)
        .map((file) => file.sourcePath)
        .sort(),
    ).toEqual(["archive / Example Folder/mp3/01.mp3", "example folder/01.mp3", "library / Example Folder/mp3/01.mp3"]);
  });
});

describe("remote audio formats", () => {
  it("treats untyped AIFF and Matroska audio tracks as audio", () => {
    const remoteTrack = (title: string) =>
      ({
        type: "",
        title,
        streamUrl: `https://media.invalid/${title}`,
        downloadUrl: "",
        cacheAvailable: false,
        cacheLocationId: null,
        cachePath: "",
        localAvailable: false,
        localLocationId: null,
        localPath: "",
      }) as RemoteTrack;
    const tree = buildRemoteTree([remoteTrack("01.aiff"), remoteTrack("02.aif"), remoteTrack("03.mka")], {
      sourceId: 7,
      workCode: "RJ00000045",
    });
    expect(flattenTracks(tree).map((track) => [track.title, track.kind])).toEqual([
      ["01.aiff", "audio"],
      ["02.aif", "audio"],
      ["03.mka", "audio"],
    ]);
  });
});
