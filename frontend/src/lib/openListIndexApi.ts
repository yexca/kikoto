import { deleteJSON, getJSON, postJSONBody } from "@/lib/apiTransport";

/**
 * An OpenList source's directory index: a tree of the folders below its root,
 * each listed, waiting, or failed on its own. Nothing in these answers names
 * an upstream error message; failures carry only a category.
 */

/** Why a folder listing or an index run failed. */
export type OpenListIndexErrorKind =
  "unauthorized" | "forbidden" | "not_found" | "timeout" | "rate_limited" | "too_large" | "unavailable";

/**
 * `none`: the root has never been listed; `partial`: some folder is still
 * waiting or failed; `complete`: every folder in range is listed.
 */
export type OpenListIndexStatus = "none" | "partial" | "complete";

export type OpenListIndexRunKind = "root" | "continue" | "refresh" | "rebuild";

/** The run in progress; its counts cover only this run. */
export type OpenListIndexRun = {
  kind: OpenListIndexRunKind;
  /** The folder the run covers. */
  path: string;
  recursive: boolean;
  startedAt: string;
  dirsListed: number;
  /** Folders in the run's range still to list. */
  dirsPending: number;
  /** Folders this run failed to list. */
  dirsFailed: number;
  /** Works this run found that the index did not hold. */
  worksFound: number;
};

/** What a source card and a source tab show of an index; it names no path. */
export type OpenListIndexSummary = {
  status: OpenListIndexStatus;
  running: boolean;
  /** Distinct work codes in the index. */
  works: number;
  dirs: { listed: number; pending: number; failed: number };
  lastCompleteAt: string | null;
  lastAttemptAt: string | null;
  /** Why the last run ended early: a failure category, or the user's Stop. */
  stopReason: OpenListIndexErrorKind | "canceled" | null;
};

export type OpenListIndexState = OpenListIndexSummary & {
  sourceId: number;
  rootPath: string;
  scanDepth: number;
  run: OpenListIndexRun | null;
  /** Whether OpenList accepted a refresh that reads past its own cache; null until known. */
  refreshBypassesServerCache: boolean | null;
};

export type OpenListIndexDirStatus = "pending" | "listed" | "failed";

/** One folder of the index tree. */
export type OpenListIndexDir = {
  /** The listing path, the folder's identity in every request. */
  path: string;
  name: string;
  depth: number;
  status: OpenListIndexDirStatus;
  /** The current run is listing this folder. */
  running: boolean;
  errorKind: OpenListIndexErrorKind | null;
  listedAt: string | null;
  attemptedAt: string | null;
  /** Known direct subfolders. */
  dirCount: number;
  /** Direct work folders. */
  workCount: number;
  /** Counts for the folder and every level below it. */
  subtree: { works: number; pending: number; failed: number };
  /** It has subfolders within the scan depth. */
  expandable: boolean;
};

export type OpenListIndexDirListing = { dir: OpenListIndexDir; children: OpenListIndexDir[] };

export type OpenListIndexWork = { code: string; name: string; path: string; modifiedAt: string | null };

export type OpenListIndexWorksPage = {
  works: OpenListIndexWork[];
  total: number;
  page: number;
  pageSize: number;
};

/**
 * A run to start: `continue` lists every waiting or failed folder of the
 * source, or of `path`'s subtree; `refresh` lists `path` again, and its
 * subtree when `recursive`; `rebuild` refreshes the whole tree.
 */
export type OpenListIndexRunRequest =
  | { action: "continue"; path?: string }
  | { action: "refresh"; path: string; recursive?: boolean }
  | { action: "rebuild" };

const indexPath = (sourceId: number) => `/api/file-sources/${sourceId}/openlist-index`;
const pathQuery = (path?: string) => (path === undefined ? "" : `path=${encodeURIComponent(path)}`);

export const openListIndexApi = {
  getOpenListIndex: (sourceId: number, signal?: AbortSignal) =>
    getJSON<OpenListIndexState>(indexPath(sourceId), signal),
  /** A folder and its direct subfolders; the root when `path` is omitted. */
  getOpenListIndexDir: (sourceId: number, path?: string, signal?: AbortSignal) => {
    const query = pathQuery(path);
    return getJSON<OpenListIndexDirListing>(`${indexPath(sourceId)}/dirs${query ? `?${query}` : ""}`, signal);
  },
  getOpenListIndexWorks: (sourceId: number, path: string, page: number, pageSize: number, signal?: AbortSignal) =>
    getJSON<OpenListIndexWorksPage>(
      `${indexPath(sourceId)}/works?${pathQuery(path)}&page=${page}&pageSize=${pageSize}`,
      signal,
    ),
  startOpenListIndexRun: (sourceId: number, request: OpenListIndexRunRequest) =>
    postJSONBody<OpenListIndexState>(`${indexPath(sourceId)}/runs`, request),
  stopOpenListIndexRun: (sourceId: number) => deleteJSON<OpenListIndexState>(`${indexPath(sourceId)}/runs/current`),
};
