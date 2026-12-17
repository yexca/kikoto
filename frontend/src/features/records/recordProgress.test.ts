import { describe, expect, it } from "vitest";

import type { RecordProgress } from "@/lib/api";

import {
  RECORD_PROGRESS_SAVE_INTERVAL_MS,
  RecordProgressTracker,
  folderProgressCounts,
  resumePosition,
  watchedFraction,
} from "./recordProgress";

describe("folderProgressCounts", () => {
  it("splits a folder's files into played, in progress, and not played", () => {
    expect(folderProgressCounts({ media: 10, finished: 2, started: 5 })).toEqual({
      finished: 2,
      started: 5,
      unplayed: 3,
      total: 10,
    });
  });

  it("shows nothing for a folder without media or one the viewer has not started", () => {
    expect(folderProgressCounts(undefined)).toBeNull();
    expect(folderProgressCounts({ media: 0, finished: 0, started: 0 })).toBeNull();
    expect(folderProgressCounts({ media: 4, finished: 0, started: 0 })).toBeNull();
  });

  it("never counts more files than the folder holds", () => {
    expect(folderProgressCounts({ media: 3, finished: 2, started: 4 })).toEqual({
      finished: 2,
      started: 1,
      unplayed: 0,
      total: 3,
    });
  });
});

function trackerAt(initialPosition = 0) {
  let now = 1_000;
  const saved: RecordProgress[] = [];
  const tracker = new RecordProgressTracker(
    (progress) => saved.push(progress),
    initialPosition,
    () => now,
  );
  return {
    tracker,
    saved,
    advance: (ms: number) => {
      now += ms;
    },
  };
}

describe("RecordProgressTracker", () => {
  it("saves about every ten seconds while playing", () => {
    const { tracker, saved, advance } = trackerAt();
    advance(4_000);
    tracker.timeUpdate(4, 120);
    expect(saved).toEqual([]);
    advance(RECORD_PROGRESS_SAVE_INTERVAL_MS - 4_000);
    tracker.timeUpdate(10, 120);
    expect(saved).toEqual([{ positionSeconds: 10, durationSeconds: 120, completed: false, order: 11_000 }]);
    advance(5_000);
    tracker.timeUpdate(15, 120);
    expect(saved).toHaveLength(1);
    advance(5_000);
    tracker.timeUpdate(20, 120);
    expect(saved[saved.length - 1]).toEqual({
      positionSeconds: 20,
      durationSeconds: 120,
      completed: false,
      order: 21_000,
    });
  });

  it("saves on pause and when the player closes", () => {
    const { tracker, saved } = trackerAt();
    tracker.pause(33.5, 120);
    tracker.close(48, 120);
    // Saves in the same millisecond still order one after the other.
    expect(saved).toEqual([
      { positionSeconds: 33.5, durationSeconds: 120, completed: false, order: 1_000 },
      { positionSeconds: 48, durationSeconds: 120, completed: false, order: 1_001 },
    ]);
  });

  it("marks an ended video completed and does not overwrite it on close", () => {
    const { tracker, saved } = trackerAt(90);
    tracker.ended(120);
    tracker.close(120, 120);
    expect(saved).toEqual([{ positionSeconds: 120, durationSeconds: 120, completed: true, order: 1_000 }]);
  });

  it("does not write a video closed where it started", () => {
    const { tracker, saved } = trackerAt(42);
    tracker.pause(42.2, Number.NaN);
    tracker.close(42.4, Number.NaN);
    expect(saved).toEqual([]);
  });
});

describe("saved progress", () => {
  it("offers to continue only from the middle of an unfinished video", () => {
    expect(resumePosition(undefined)).toBeNull();
    expect(resumePosition({ positionSeconds: 3, completed: false })).toBeNull();
    expect(resumePosition({ positionSeconds: 83, durationSeconds: 300, completed: false })).toBe(83);
    expect(resumePosition({ positionSeconds: 298, durationSeconds: 300, completed: false })).toBeNull();
    expect(resumePosition({ positionSeconds: 150, durationSeconds: 300, completed: true })).toBeNull();
  });

  it("draws a tile bar only when the share is known", () => {
    expect(watchedFraction({ positionSeconds: 30, completed: false })).toBeNull();
    expect(watchedFraction({ positionSeconds: 30, durationSeconds: 120, completed: false })).toBe(0.25);
    expect(watchedFraction({ positionSeconds: 0, completed: true })).toBe(1);
  });
});
