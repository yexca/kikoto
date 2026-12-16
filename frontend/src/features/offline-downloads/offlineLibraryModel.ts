import { naturalNameCompare } from "@/lib/naturalNameOrder";
import type { OfflineLocation, OfflineWorkSummary } from "@/lib/offlineStore";

export type OfflineLibrarySort = "downloaded" | "title" | "size";

export const OFFLINE_LIBRARY_SORTS: readonly OfflineLibrarySort[] = ["downloaded", "title", "size"];

function normalized(value: string) {
  return value.normalize("NFKC").toLowerCase();
}

/**
 * The downloaded works a local search shows, in the chosen order. Every
 * whitespace-separated term must appear in the code, title, or circle.
 */
export function offlineLibraryWorks(
  works: readonly OfflineWorkSummary[],
  query: string,
  sort: OfflineLibrarySort,
): OfflineWorkSummary[] {
  const terms = normalized(query).split(/\s+/u).filter(Boolean);
  const matched = works.filter((work) => {
    const haystack = normalized(`${work.primaryCode} ${work.title} ${work.circle}`);
    return terms.every((term) => haystack.includes(term));
  });
  const byTitle = (left: OfflineWorkSummary, right: OfflineWorkSummary) =>
    naturalNameCompare(left.title || left.primaryCode, right.title || right.primaryCode);
  return matched.sort((left, right) => {
    if (sort === "title") return byTitle(left, right);
    if (sort === "size") return right.downloadedBytes - left.downloadedBytes || byTitle(left, right);
    return (Date.parse(right.downloadedAt) || 0) - (Date.parse(left.downloadedAt) || 0) || byTitle(left, right);
  });
}

/** How far a work's download has come, as a whole percentage, when its size is known. */
export function offlineProgressPercent(work: Pick<OfflineWorkSummary, "downloadedBytes" | "totalBytes">) {
  if (!work.totalBytes || work.totalBytes <= 0) return null;
  return Math.max(0, Math.min(100, Math.floor((work.downloadedBytes / work.totalBytes) * 100)));
}

export function formatOfflineBytes(value: number | null) {
  if (value === null) return "—";
  if (value >= 1024 ** 3) return `${(value / 1024 ** 3).toFixed(1)} GB`;
  if (value >= 1024 ** 2) return `${(value / 1024 ** 2).toFixed(1)} MB`;
  if (value >= 1024) return `${(value / 1024).toFixed(1)} KB`;
  return `${value} B`;
}

export function sameOfflineLocation(left: OfflineLocation, right: OfflineLocation) {
  if (left.kind !== right.kind) return false;
  return left.kind !== "tree" || (right.kind === "tree" && left.uri === right.uri);
}

/** Why a downloaded work cannot be moved now, or null when it can. */
export type OfflineMoveBlock = "moving" | "downloading" | "unavailable";

export function offlineMoveBlock(work: Pick<OfflineWorkSummary, "state" | "move">): OfflineMoveBlock | null {
  if (work.move && work.move.state !== "failed") return "moving";
  // A running download finishes or pauses first; the native side refuses it as busy.
  if (work.state === "queued" || work.state === "downloading" || work.state === "waiting-network") return "downloading";
  if (work.state === "location-unavailable") return "unavailable";
  return null;
}

/**
 * After the download location changed: the works kept elsewhere, split into
 * those a move can take now and those it cannot yet.
 */
export function offlineWorksElsewhere(works: readonly OfflineWorkSummary[], target: OfflineLocation) {
  const elsewhere = works.filter(
    (work) => !sameOfflineLocation(work.location, target) && !(work.move && work.move.state !== "failed"),
  );
  return {
    movable: elsewhere.filter((work) => offlineMoveBlock(work) === null),
    blocked: elsewhere.filter((work) => offlineMoveBlock(work) !== null),
  };
}
