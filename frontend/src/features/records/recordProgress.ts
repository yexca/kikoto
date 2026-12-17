import type { RecordFolderProgress, RecordProgress } from "@/lib/api";

/** How often a playing video saves its position. */
export const RECORD_PROGRESS_SAVE_INTERVAL_MS = 10_000;
/** A saved position closer than this to the start or the end does not offer to continue. */
const resumeMarginSeconds = 5;
/** Saves skip a position that moved less than this since the last save. */
const minimumPositionChangeSeconds = 1;

function finiteDuration(duration: number | undefined) {
  return duration !== undefined && Number.isFinite(duration) && duration > 0 ? duration : undefined;
}

/**
 * Decides when a playing video writes its progress: every ten seconds while it
 * plays, when it pauses, when it ends (as completed), and when the player
 * closes. A position that has not moved since the last save, such as a video
 * closed at its resume point, is not written again.
 */
export class RecordProgressTracker {
  private lastSavedAt: number;
  private lastSavedPosition: number;
  private lastOrder = 0;

  constructor(
    private readonly save: (progress: RecordProgress) => void,
    initialPosition = 0,
    private readonly now: () => number = Date.now,
  ) {
    this.lastSavedAt = now();
    this.lastSavedPosition = initialPosition;
  }

  private write(position: number, duration: number | undefined, completed: boolean) {
    this.lastSavedAt = this.now();
    this.lastSavedPosition = position;
    // The server keeps the save captured last, so one that arrives late
    // never replaces a later position.
    this.lastOrder = Math.max(this.lastOrder + 1, this.lastSavedAt);
    this.save({
      positionSeconds: Math.max(0, position),
      durationSeconds: finiteDuration(duration),
      completed,
      order: this.lastOrder,
    });
  }

  private moved(position: number) {
    return Math.abs(position - this.lastSavedPosition) >= minimumPositionChangeSeconds;
  }

  /** A position seen while playing; saves at most once per interval. */
  timeUpdate(position: number, duration?: number) {
    if (this.now() - this.lastSavedAt < RECORD_PROGRESS_SAVE_INTERVAL_MS) return;
    if (!this.moved(position)) return;
    this.write(position, duration, false);
  }

  pause(position: number, duration?: number) {
    if (this.moved(position)) this.write(position, duration, false);
  }

  ended(duration?: number) {
    const end = finiteDuration(duration) ?? this.lastSavedPosition;
    this.write(end, duration, true);
  }

  /** The player closes or switches to another video. */
  close(position: number, duration?: number) {
    if (this.moved(position)) this.write(position, duration, false);
  }
}

/** The position a "Continue from" prompt offers, or null when the video should start over. */
export function resumePosition(progress: RecordProgress | undefined): number | null {
  if (!progress || progress.completed) return null;
  const position = progress.positionSeconds;
  if (!Number.isFinite(position) || position < resumeMarginSeconds) return null;
  const duration = finiteDuration(progress.durationSeconds);
  if (duration !== undefined && position > duration - resumeMarginSeconds) return null;
  return position;
}

/** A folder's files by how far the viewer got, each counted once. */
export type FolderProgressCounts = { finished: number; started: number; unplayed: number; total: number };

/**
 * The counts for a folder tile's bar, or null when there is nothing to show:
 * a folder without videos or audio files, or one the viewer has not started.
 */
export function folderProgressCounts(progress: RecordFolderProgress | undefined): FolderProgressCounts | null {
  if (!progress || progress.media <= 0) return null;
  const finished = Math.min(Math.max(0, progress.finished), progress.media);
  const started = Math.min(Math.max(0, progress.started), progress.media - finished);
  if (finished + started === 0) return null;
  return { finished, started, unplayed: progress.media - finished - started, total: progress.media };
}

/** The watched share for a tile's progress bar, 0 to 1, or null when there is nothing to show. */
export function watchedFraction(progress: RecordProgress | undefined): number | null {
  if (!progress) return null;
  if (progress.completed) return 1;
  const duration = finiteDuration(progress.durationSeconds);
  if (duration === undefined || progress.positionSeconds <= 0) return null;
  return Math.min(1, Math.max(0, progress.positionSeconds / duration));
}
