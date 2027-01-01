import { describe, expect, it } from "vitest";

import type { PlayerTrack } from "@/player/playerTypes";

import { queuedFolderVideos } from "./workVideos";

const track = (locationId: number, overrides: Partial<PlayerTrack> = {}) =>
  ({
    locationId,
    title: `Part ${locationId}.mp4`,
    kind: "video",
    folderPath: "Main",
    locationType: "local",
    streamUrl: `/api/media/${locationId}/stream`,
    sizeBytes: null,
    workCode: "RJ00000001",
    ...overrides,
  }) as PlayerTrack;

describe("queuedFolderVideos", () => {
  it("lists each queued video of the same work folder once, in queue order", () => {
    const current = track(2);
    const videos = queuedFolderVideos(
      [
        track(3),
        track(4, { kind: "audio" }),
        current,
        track(5, { folderPath: "Extra" }),
        track(6, { workCode: "RJ00000002" }),
        track(3),
      ],
      current,
    );
    expect(videos.map((video) => video.name)).toEqual(["Part 3", "Part 2"]);
  });

  it("plays a video from a remote source as the file it is", () => {
    const remote = track(1, { locationType: "remote" });
    expect(queuedFolderVideos([remote], remote)[0]).toMatchObject({ canTranscode: false, url: remote.streamUrl });
  });
});
