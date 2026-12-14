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

/**
 * How the distinct codes of an index, or of one folder's subtree, are covered
 * on a card: by a library work a provider describes, by a stored card DLsite
 * found or did not find, or not yet. Each code counts once.
 */
export type OpenListCardCoverage = {
  codes: number;
  described: number;
  found: number;
  notFound: number;
  remaining: number;
  /** Found cards fetched more than each refresh age ago, keyed by the age in days. */
  foundOlderThan: Record<string, number>;
};

/** What a card fill asks DLsite for: codes without a card, old found cards, codes not found, or failed codes. */
export type OpenListCardFillKind = "fill" | "refresh" | "recheck" | "retry";

/**
 * Why a card fill stopped early: the administrator's Stop, an index that
 * changed, an index it could not read, or automatic fill turned off.
 */
export type OpenListCardFillStopReason =
  "canceled" | "set_changed" | "read_failed" | "auto_off" | "provider_unavailable";

/**
 * A source's cards with the card fill an administrator started, or the
 * source's automatic fill of the codes an index run found new. The counts
 * come from the database; the fill is kept only in memory, so a restart ends
 * it and the next fill reads what is left.
 */
export type OpenListCards = OpenListCardCoverage & {
  running: boolean;
  /** Another source's card fill holds the one DLsite lane. */
  waiting: boolean;
  /** The folder the running fill covers; empty for the whole index, and in a summary, which names no path. */
  path: string;
  /** What the running fill asks for; empty while none runs. */
  kind: OpenListCardFillKind | "";
  /** The running fill asks again for the codes that failed. */
  retry: boolean;
  /** The running fill is the source's automatic fill of the codes its index runs found new. */
  auto: boolean;
  cacheCovers: boolean;
  /** The code being requested, or empty. */
  current: string;
  /** Codes the running fill asked about so far. */
  done: number;
  /** Codes the running fill still asks about; null while none runs. */
  left: number | null;
  /** Codes whose fill failed and that no later fill filled, since the server started. */
  failed: number;
  /** Why the last fill stopped early; null when it asked about every code. */
  stopReason: OpenListCardFillStopReason | null;
  /** How long DLsite's pause still holds, by the server's clock. */
  resumeInSeconds?: number;
  /** How long the running fill still takes, from recent fills; null while unknown. */
  etaSeconds: number | null;
  /** One DLsite request, estimated from the configured pacing. */
  secondsPerRequest: number;
};

/** What a source card and a source tab show of an index; it names no path. */
export type OpenListIndexSummary = {
  status: OpenListIndexStatus;
  running: boolean;
  /** A run just ended and what follows it, the automatic card fill or a queued root listing, is still starting. */
  followUp: boolean;
  /** Distinct work codes in the index. */
  works: number;
  dirs: { listed: number; pending: number; failed: number };
  lastCompleteAt: string | null;
  lastAttemptAt: string | null;
  /** Why the last run ended early: a failure category, or the user's Stop. */
  stopReason: OpenListIndexErrorKind | "canceled" | null;
  /** The source's cards; null while the index holds nothing. */
  cards: OpenListCards | null;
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

export type OpenListIndexDirListing = {
  dir: OpenListIndexDir;
  children: OpenListIndexDir[];
  /** The cards of the folder's subtree. */
  cards: OpenListCardCoverage;
};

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

/**
 * A card fill to start: every code of the index, or of `path`'s subtree,
 * that nothing describes yet; with `mode` refresh, the found cards older
 * than `olderThanDays`; with recheck, the codes DLsite did not list; or,
 * with `retryFailed`, the codes whose fill failed. `cacheCovers` also saves
 * each cover into the cover cache.
 */
export type OpenListCardFillRequest = {
  path?: string;
  cacheCovers: boolean;
  retryFailed?: boolean;
  mode?: "fill" | "refresh" | "recheck";
  olderThanDays?: number;
};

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
  startOpenListCardFill: (sourceId: number, request: OpenListCardFillRequest) =>
    postJSONBody<OpenListIndexState>(`${indexPath(sourceId)}/card-fills`, request),
  stopOpenListCardFill: (sourceId: number) =>
    deleteJSON<OpenListIndexState>(`${indexPath(sourceId)}/card-fills/current`),
};
