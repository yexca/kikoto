import { describe, expect, it } from "vitest";

import type { OfflineWorkSummary } from "@/lib/offlineStore";

import { offlineLibraryWorks, offlineProgressPercent, offlineWorksElsewhere } from "./offlineLibraryModel";

function summary(
  primaryCode: string,
  title: string,
  downloadedAt: string,
  downloadedBytes: number,
): OfflineWorkSummary {
  return {
    primaryCode,
    title,
    circle: "Example Circle",
    location: { kind: "private" },
    state: "complete",
    error: null,
    downloadedBytes,
    totalBytes: downloadedBytes,
    fileCount: 1,
    completeFileCount: 1,
    hasCover: false,
    downloadedAt,
    serverUnavailable: null,
  };
}

const works = [
  summary("RJ00000001", "Example Work 10", "2026-01-01T00:00:00Z", 300),
  summary("RJ00000002", "Example Work 2", "2026-01-03T00:00:00Z", 100),
  summary("RJ00000003", "Ｅｘａｍｐｌｅ Night", "2026-01-02T00:00:00Z", 200),
];

describe("offline library", () => {
  it("searches the code, title, and circle on the device", () => {
    expect(offlineLibraryWorks(works, "rj00000002", "title").map((work) => work.primaryCode)).toEqual(["RJ00000002"]);
    expect(offlineLibraryWorks(works, "example night", "title").map((work) => work.primaryCode)).toEqual([
      "RJ00000003",
    ]);
    expect(offlineLibraryWorks(works, "circle work", "title").map((work) => work.primaryCode)).toEqual([
      "RJ00000002",
      "RJ00000001",
    ]);
  });

  it("orders by download time, title, or size", () => {
    const codes = (sort: "downloaded" | "title" | "size") =>
      offlineLibraryWorks(works, "", sort).map((work) => work.primaryCode);
    expect(codes("downloaded")).toEqual(["RJ00000002", "RJ00000003", "RJ00000001"]);
    expect(codes("title")).toEqual(["RJ00000003", "RJ00000002", "RJ00000001"]);
    expect(codes("size")).toEqual(["RJ00000001", "RJ00000003", "RJ00000002"]);
  });

  it("shows progress only when the size is known", () => {
    expect(offlineProgressPercent({ downloadedBytes: 50, totalBytes: 200 })).toBe(25);
    expect(offlineProgressPercent({ downloadedBytes: 50, totalBytes: null })).toBeNull();
  });
});

describe("moving downloads after the location changed", () => {
  it("offers the works kept elsewhere and counts those that cannot move yet", () => {
    const folder = { kind: "tree", uri: "content://example.invalid/tree/1", label: "Example" } as const;
    const kept = [
      summary("RJ00000001", "In app storage", "2026-01-01T00:00:00Z", 100),
      { ...summary("RJ00000002", "Already there", "2026-01-01T00:00:00Z", 100), location: folder },
      { ...summary("RJ00000003", "Still downloading", "2026-01-01T00:00:00Z", 100), state: "downloading" as const },
      {
        ...summary("RJ00000004", "On a missing card", "2026-01-01T00:00:00Z", 100),
        state: "location-unavailable" as const,
      },
      {
        ...summary("RJ00000005", "Moving already", "2026-01-01T00:00:00Z", 100),
        move: { location: folder, state: "moving" as const, copiedBytes: 10, totalBytes: 100, error: null },
      },
      {
        ...summary("RJ00000006", "Failed move", "2026-01-01T00:00:00Z", 100),
        move: { location: folder, state: "failed" as const, copiedBytes: 0, totalBytes: 100, error: "io" as const },
      },
    ];

    const { movable, blocked } = offlineWorksElsewhere(kept, folder);
    expect(movable.map((work) => work.primaryCode)).toEqual(["RJ00000001", "RJ00000006"]);
    expect(blocked.map((work) => work.primaryCode)).toEqual(["RJ00000003", "RJ00000004"]);
  });
});
