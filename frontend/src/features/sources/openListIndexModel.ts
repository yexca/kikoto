import type { TFunction } from "i18next";

import type {
  OpenListIndexDir,
  OpenListIndexDirListing,
  OpenListIndexErrorKind,
  OpenListIndexRun,
  OpenListIndexState,
  OpenListIndexSummary,
} from "@/lib/api";

/** How often an open card, panel, or tab reads an index while a run or card fill is active. */
export const OPENLIST_INDEX_POLL_MS = 2000;

/** The API error code of a run request while another run is active. */
export const OPENLIST_INDEX_RUN_ACTIVE = "index_run_active";

/** Works per page in the panel's works list. */
export const OPENLIST_INDEX_WORKS_PAGE_SIZE = 50;

const ERROR_KINDS: readonly OpenListIndexErrorKind[] = [
  "unauthorized",
  "forbidden",
  "not_found",
  "timeout",
  "rate_limited",
  "too_large",
  "unavailable",
];

/**
 * The failure category a translation key names. A category this client does
 * not know yet reads as the generic one rather than as a raw value.
 */
export function openListIndexErrorKey(kind: string | null | undefined): OpenListIndexErrorKind | "canceled" {
  if (kind === "canceled") return "canceled";
  return ERROR_KINDS.includes(kind as OpenListIndexErrorKind) ? (kind as OpenListIndexErrorKind) : "unavailable";
}

/** The source-level part of a full index state, as cards and source tabs carry it. */
export function openListIndexSummaryOf(state: OpenListIndexState): OpenListIndexSummary {
  const { status, running, followUp, works, dirs, lastCompleteAt, lastAttemptAt, stopReason, cards } = state;
  return { status, running, followUp, works, dirs, lastCompleteAt, lastAttemptAt, stopReason, cards };
}

/**
 * Whether a viewer of an index reads it again: while a run or card fill is
 * active, and while what follows a run that just ended is starting, so an
 * automatic card fill after a run shows without a reload.
 */
export function openListIndexActive(summary: Pick<OpenListIndexSummary, "running" | "followUp" | "cards">): boolean {
  return summary.running || summary.followUp || Boolean(summary.cards?.running);
}

/**
 * What one line says about an index: a run in progress first, then whether
 * the root was ever listed, then whether every folder is.
 */
export type OpenListIndexPhase = "running" | "none" | "partial" | "complete";

export function openListIndexPhase(summary: Pick<OpenListIndexSummary, "status" | "running">): OpenListIndexPhase {
  return summary.running ? "running" : summary.status;
}

/** Whether a Continue or Index all run has anything left to list. */
export function openListIndexCanContinue(summary: Pick<OpenListIndexSummary, "status" | "running">) {
  return !summary.running && summary.status !== "complete";
}

/**
 * Index all until a run got further than the root, Continue after that: once
 * a folder below the root is listed or one failed, the next run picks up
 * where the index stands.
 */
export function openListIndexContinueLabel(summary: Pick<OpenListIndexSummary, "dirs">): "indexAll" | "continue" {
  return summary.dirs.listed > 1 || summary.dirs.failed > 0 ? "continue" : "indexAll";
}

/**
 * The reason the last run ended early, worth showing only while the index is
 * still incomplete and nothing is running.
 */
export function openListIndexStopReason(summary: OpenListIndexSummary) {
  if (summary.running || summary.status === "complete" || !summary.stopReason) return null;
  return openListIndexErrorKey(summary.stopReason);
}

/** A run's share of its range listed so far, from 0 to 1; null while its size is unknown. */
export function openListIndexRunProgress(run: Pick<OpenListIndexRun, "dirsListed" | "dirsPending" | "dirsFailed">) {
  const done = run.dirsListed + run.dirsFailed;
  const total = done + run.dirsPending;
  return total > 0 ? done / total : null;
}

/**
 * A folder or one below it still waits to be listed or failed: the branch
 * shows under Problems only, and Index this subtree has work to do there.
 */
export function openListIndexDirHasProblems(dir: Pick<OpenListIndexDir, "subtree">) {
  return dir.subtree.pending > 0 || dir.subtree.failed > 0;
}

/** The folders a tree level shows: all of them, or only the branches with something to fix. */
export function visibleOpenListIndexDirs<T extends Pick<OpenListIndexDir, "subtree">>(
  dirs: readonly T[],
  problemsOnly: boolean,
): T[] {
  return problemsOnly ? dirs.filter(openListIndexDirHasProblems) : [...dirs];
}

/** The status a tree row shows: a folder being listed reads as such whatever it was before. */
export function openListIndexDirState(dir: Pick<OpenListIndexDir, "status" | "running">) {
  return dir.running ? "running" : dir.status;
}

/**
 * The panel's known folders after reading one folder's listing: the folder
 * takes its new state and subfolder list, a subfolder already known keeps its
 * own subfolders, and nothing else changes.
 */
export function mergeOpenListIndexListing(
  nodes: Readonly<Record<string, OpenListIndexTreeNode>>,
  listing: Pick<OpenListIndexDirListing, "dir" | "children">,
): Record<string, OpenListIndexTreeNode> {
  const next = { ...nodes };
  next[listing.dir.path] = {
    dir: listing.dir,
    children: listing.children.map((child) => child.path),
    loading: false,
    failed: false,
  };
  for (const child of listing.children) {
    const known = next[child.path];
    next[child.path] = known ? { ...known, dir: child } : { dir: child, children: null, loading: false, failed: false };
  }
  return next;
}

/** A folder the panel knows, with its subfolders once they were read. */
export type OpenListIndexTreeNode = {
  dir: OpenListIndexDir;
  /** Paths of the subfolders, in the order the server returned them; null until read. */
  children: string[] | null;
  loading: boolean;
  /** The last read of its subfolders failed; what was shown stays. */
  failed: boolean;
  /** Why it failed. */
  error?: unknown;
};

/** "N folders not listed, M failed", leaving out a count of zero. */
export function openListIndexLeft(summary: Pick<OpenListIndexSummary, "dirs">, t: TFunction) {
  const parts: string[] = [];
  if (summary.dirs.pending > 0) parts.push(t("openListIndex.dirsPending", { count: summary.dirs.pending }));
  if (summary.dirs.failed > 0) parts.push(t("openListIndex.dirsFailed", { count: summary.dirs.failed }));
  return parts.join(t("openListIndex.listSeparator"));
}
