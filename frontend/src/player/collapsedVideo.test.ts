import { describe, expect, it } from "vitest";

import { isOnlyFromVideo, nextCollapsedVideo } from "./collapsedVideo";
import type { PlayerTrack, QueueSnapshot } from "./playerTypes";

const track = (overrides: Partial<PlayerTrack>) => ({ kind: "video", workCode: "", ...overrides }) as PlayerTrack;
const snapshot = (positionSeconds: number): QueueSnapshot => ({
  queue: [track({ workCode: "RJ00000001" })],
  currentIndex: 0,
  positionSeconds,
  collapsedVideo: null,
});

describe("collapsed video", () => {
  it("keeps the queue from before the first of several videos that shrink in turn", () => {
    const first = nextCollapsedVideo(null, snapshot(10));
    expect(nextCollapsedVideo(first, snapshot(99)).before?.positionSeconds).toBe(10);
  });

  it("takes a queue for a video's own only while nothing from elsewhere joined it", () => {
    const work = [track({ workCode: "RJ00000001" }), track({ workCode: "RJ00000001", kind: "audio" })];
    expect(isOnlyFromVideo(work)).toBe(true);
    expect(isOnlyFromVideo([...work, track({ workCode: "RJ00000002" })])).toBe(false);

    const folder = [track({ record: { assetId: 1, folderId: 4 } }), track({ record: { assetId: 2, folderId: 4 } })];
    expect(isOnlyFromVideo(folder)).toBe(true);
    expect(isOnlyFromVideo([...folder, track({ record: { assetId: 3, folderId: 5 } })])).toBe(false);
    expect(isOnlyFromVideo([...folder, track({})])).toBe(false);
  });
});
