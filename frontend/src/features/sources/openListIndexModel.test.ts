import { describe, expect, it } from "vitest";

import type { OpenListIndexDir, OpenListIndexSummary } from "@/lib/api";

import {
  mergeOpenListIndexListing,
  openListIndexActive,
  openListIndexContinueLabel,
  openListIndexErrorKey,
  openListIndexStopReason,
  visibleOpenListIndexDirs,
} from "./openListIndexModel";

function summary(overrides: Partial<OpenListIndexSummary> = {}): OpenListIndexSummary {
  return {
    status: "partial",
    running: false,
    followUp: false,
    works: 0,
    dirs: { listed: 1, pending: 2, failed: 0 },
    lastCompleteAt: null,
    lastAttemptAt: null,
    stopReason: null,
    cards: null,
    ...overrides,
  };
}

function dir(path: string, overrides: Partial<OpenListIndexDir> = {}): OpenListIndexDir {
  return {
    path,
    name: path.split("/").pop() ?? path,
    depth: 1,
    status: "listed",
    running: false,
    errorKind: null,
    listedAt: null,
    attemptedAt: null,
    dirCount: 0,
    workCount: 0,
    subtree: { works: 0, pending: 0, failed: 0 },
    expandable: false,
    ...overrides,
  };
}

describe("OpenList index model", () => {
  it("offers Index all until a run got past the root, then Continue", () => {
    expect(openListIndexContinueLabel(summary())).toBe("indexAll");
    expect(openListIndexContinueLabel(summary({ dirs: { listed: 2, pending: 1, failed: 0 } }))).toBe("continue");
    expect(openListIndexContinueLabel(summary({ dirs: { listed: 1, pending: 0, failed: 1 } }))).toBe("continue");
  });

  it("shows why the last run stopped only while the index is incomplete and idle", () => {
    expect(openListIndexStopReason(summary({ stopReason: "rate_limited" }))).toBe("rate_limited");
    expect(openListIndexStopReason(summary({ stopReason: "canceled" }))).toBe("canceled");
    expect(openListIndexStopReason(summary({ stopReason: "rate_limited", running: true }))).toBeNull();
    expect(openListIndexStopReason(summary({ stopReason: "rate_limited", status: "complete" }))).toBeNull();
  });

  it("keeps reading the index between a run and the card fill that follows it", () => {
    expect(openListIndexActive(summary())).toBe(false);
    expect(openListIndexActive(summary({ running: true }))).toBe(true);
    // A run ended and its automatic card fill has not started yet.
    expect(openListIndexActive(summary({ followUp: true }))).toBe(true);
  });

  it("reads a failure category it does not know as unavailable", () => {
    expect(openListIndexErrorKey("timeout")).toBe("timeout");
    expect(openListIndexErrorKey("something_new")).toBe("unavailable");
    expect(openListIndexErrorKey(null)).toBe("unavailable");
  });

  it("keeps the subfolders already read for a folder when its parent is read again", () => {
    const root = dir("/works", { depth: 0 });
    const circle = dir("/works/Circle A", { expandable: true });
    const series = dir("/works/Circle A/Series", { depth: 2 });
    let nodes = mergeOpenListIndexListing({}, { dir: root, children: [circle] });
    nodes = mergeOpenListIndexListing(nodes, { dir: circle, children: [series] });
    nodes = mergeOpenListIndexListing(nodes, {
      dir: root,
      children: [{ ...circle, status: "failed", errorKind: "timeout" }],
    });

    expect(nodes["/works/Circle A"].dir.status).toBe("failed");
    expect(nodes["/works/Circle A"].children).toEqual(["/works/Circle A/Series"]);
    expect(nodes["/works"].children).toEqual(["/works/Circle A"]);
  });

  it("shows only branches with a folder left to list or fix under Problems only", () => {
    const dirs = [
      dir("/a"),
      dir("/b", { subtree: { works: 0, pending: 1, failed: 0 } }),
      dir("/c", { subtree: { works: 0, pending: 0, failed: 2 } }),
    ];
    expect(visibleOpenListIndexDirs(dirs, true).map((item) => item.path)).toEqual(["/b", "/c"]);
    expect(visibleOpenListIndexDirs(dirs, false)).toHaveLength(3);
  });
});
