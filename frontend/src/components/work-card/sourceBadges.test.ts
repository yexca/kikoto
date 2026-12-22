import { describe, expect, it } from "vitest";

import {
  availabilityDotClassName,
  circleSourceBadges,
  remoteSourceConclusionBadge,
  sourcePresenceBadges,
  workHasLibraryFiles,
} from "./sourceBadges";

describe("source presence badges", () => {
  it("orders local, tracked, and remote presence and distinguishes unforked tracking", () => {
    const badges = sourcePresenceBadges([
      { type: "source", availability: "available", fileSourceId: 4, fileSourceName: "Example Remote" },
      { type: "tracked", availability: "available", fileSourceId: 5, fileSourceName: "Example Tracked" },
      { type: "local", availability: "available" },
    ]);

    expect(badges.map((badge) => badge.key)).toEqual(["source:local", "source:tracked:5", "source:4"]);
    expect(badges[1]).toMatchObject({ label: "Unforked", variant: "warning" });
  });

  it("labels a local presence on an offline storage pool as offline", () => {
    const [badge] = sourcePresenceBadges([{ type: "local", availability: "offline" }], ["local"]);
    expect(badge).toMatchObject({ key: "source:local", label: "Local · Offline", variant: "warning" });
  });

  it("uses playable availability to label tracked sources and falls back to availability badges", () => {
    const tracked = sourcePresenceBadges(
      [{ type: "tracked", availability: "available", fileSourceId: 5, fileSourceName: "Example Tracked" }],
      ["remote"],
    );
    expect(tracked[0]).toMatchObject({ key: "source:tracked:5", label: "Tracked", variant: "outline" });

    const fallback = sourcePresenceBadges([], ["missing", "cache", "remote"]);
    expect(fallback.map((badge) => badge.key)).toEqual(["source:cache", "source:missing"]);

    const noSource = sourcePresenceBadges([], []);
    expect(noSource).toMatchObject([{ key: "source:no-source", variant: "warning" }]);
  });
});

describe("circle source badges", () => {
  it("filters non-playable source summaries, deduplicates keys, and keeps local/cache first", () => {
    const badges = circleSourceBadges({
      local: true,
      cache: true,
      sourceTags: [
        { key: "remote", sourceId: 1, displayName: "Ignored Remote", status: "available", count: 4 },
        { key: "example_remote", sourceId: 7, displayName: "Example Remote", status: "available", count: 1 },
        { key: "example_remote_duplicate", sourceId: 7, displayName: "Duplicate", status: "available", count: 2 },
        { key: "empty", sourceId: 8, displayName: "Empty", status: "unknown", count: 0 },
        { key: "degraded", sourceId: 9, displayName: "Degraded", status: "error", count: 2 },
      ],
    });

    expect(badges.map((badge) => badge.key)).toEqual([
      "source:local",
      "source:remote:9",
      "source:remote:7",
      "source:cache",
    ]);
    expect(badges[2].label).toBe("Example Remote");
  });

  it("treats a null source summary from an older API as empty", () => {
    expect(
      circleSourceBadges({
        sourceTags: null,
      }),
    ).toEqual([]);
  });
});

describe("remote source conclusion badge", () => {
  const source = (sourceId: number, displayName: string, status: string) => ({
    key: `source:${sourceId}`,
    sourceId,
    displayName,
    status,
    count: 0,
  });

  it("reads no available source only when every enabled source answered it lacks the work", () => {
    const badge = remoteSourceConclusionBadge([
      source(1, "Example Remote", "not_found"),
      source(2, "Example Second", "missing"),
      source(3, "Example Disabled", "disabled"),
    ]);
    expect(badge).toMatchObject({ key: "source:no-source", label: "No available source", variant: "secondary" });
    expect(badge?.title).toBe("Example Remote: Not found\nExample Second: Not found");
    expect(availabilityDotClassName(badge!)).toBe("bg-muted-foreground");
  });

  it("reports a failed check instead of a missing work", () => {
    const badge = remoteSourceConclusionBadge([
      source(1, "Example Remote", "not_found"),
      source(2, "Example Second", "error"),
    ]);
    expect(badge).toMatchObject({ key: "source:check-failed", label: "Check failed", variant: "warning" });
    expect(badge?.title).toBe("Example Remote: Not found\nExample Second: Check failed");
  });

  it("keeps a work some source has not answered for as not checked", () => {
    expect(
      remoteSourceConclusionBadge([source(1, "Example Remote", "not_found"), source(2, "Example Second", "unknown")]),
    ).toMatchObject({ key: "source:unchecked", label: "Not checked" });
    expect(remoteSourceConclusionBadge([])).toBeNull();
    expect(remoteSourceConclusionBadge([], { showUnchecked: true })).toMatchObject({ key: "source:unchecked" });
  });
});

describe("work in the library", () => {
  it("counts local, cached, and tracked files, and not metadata or a missing folder", () => {
    expect(workHasLibraryFiles(["local"])).toBe(true);
    expect(workHasLibraryFiles(["cache"])).toBe(true);
    expect(workHasLibraryFiles(["remote"])).toBe(true);
    expect(workHasLibraryFiles(["missing"])).toBe(false);
    expect(workHasLibraryFiles([])).toBe(false);
    expect(workHasLibraryFiles()).toBe(false);
  });
});
