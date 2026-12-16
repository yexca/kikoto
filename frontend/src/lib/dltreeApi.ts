import { deleteJSON, getJSON, postJSON, postJSONBody } from "@/lib/apiTransport";
import type { ForYouReason } from "@/lib/forYouApi";
import type { Work } from "@/lib/libraryApi";
import type { OpenListCardCoverage, OpenListCards } from "@/lib/openListIndexApi";
import type { FileSource } from "@/lib/settingsApi";

/** A DLTree source's last mirror sync. `revision` stays null until a sync completes. */
export type DLTreeSyncState = {
  revision: number | null;
  lastSuccessAt: string | null;
  lastAttemptAt: string | null;
  lastStatus: "never" | "ok" | "unauthorized" | "unsupported" | "unavailable" | string;
  entryCount: number;
  skippedCount: number;
  /** A sync of the source is started or running, such as the one a save starts. */
  syncing?: boolean;
  /** The optional fields the server declared at the last successful sync, such as `workType`. */
  fields?: string[];
  /**
   * The cards of the codes the mirror lists, shaped like an OpenList index's
   * cards; null while the mirror holds nothing.
   */
  cards?: OpenListCards | null;
};

/** A code an enabled DLTree source's mirror lists. */
export type DLTreeListing = {
  sourceId: number;
  displayName: string;
  code: string;
  title: string | null;
  circle: string | null;
  sizeBytes: number | null;
  syncedAt: string;
};

export type DLTreeListingsResponse = {
  /** False when no DLTree source is enabled, so a client can stop asking. */
  enabled: boolean;
  listings: DLTreeListing[];
};

/** One enabled DLTree source on a work's detail page. */
export type DLTreeWorkSource = {
  sourceId: number;
  displayName: string;
  listed: boolean;
  listing: DLTreeListing | null;
  lastSuccessAt: string | null;
  lastStatus: string;
  checkError?: string;
};

export type DLTreeWorkListings = { workCode: string; sources: DLTreeWorkSource[] };

/** A Sync now answer: the source as the sync left it, its health and `sync` included. */
export type DLTreeSyncResult = { synced: boolean; unchanged: boolean; source: FileSource };

/**
 * Which listed works a view keeps: `unowned`, those without a local or cached
 * copy; `remote`, those plus works only a remote source holds; `all`, every one.
 */
export type DLTreeOwnership = "unowned" | "remote" | "all";

/**
 * How a listed code's work is held: `local` with a local or cached copy,
 * `remote` only from a remote source, `none` not at all.
 */
export type DLTreeWorkOwnership = "local" | "remote" | "none";

/**
 * What a card shows of a listed code that has no work: from its DLsite card
 * when there is one, otherwise from the mirror. `described` says which:
 * `card` a DLsite card, `not_found` a code DLsite does not list, `listing` the
 * mirror alone, while the server fills its card.
 */
export type DLTreeFallback = {
  code: string;
  title: string;
  circle: string;
  voiceActors: string[];
  tags: string[];
  /** YYYY-MM-DD, or empty. */
  saleDate: string;
  workType: string;
  rating: number | null;
  ratingCount: number | null;
  sales: number | null;
  sizeBytes: number | null;
  coverUrl: string;
  dlsiteUrl: string;
  described: "card" | "not_found" | "listing";
};

/** A listed code as a card: its work when there is one, its fallback otherwise. */
export type DLTreeWorkItem = {
  code: string;
  work: Work | null;
  /** The work has files: local, cached, or tracked from a remote source. */
  inLibrary: boolean;
  ownership: DLTreeWorkOwnership;
  /** Availability Watch watches the code; false for accounts that cannot see the pool. */
  watched: boolean;
  /** When a sync first listed the code; null for a code a source's first snapshot held. */
  addedAt: string | null;
  /** The enabled DLTree sources that list it. */
  sources: { sourceId: number; displayName: string }[];
  fallback: DLTreeFallback;
};

/** Whether the Listed view shows and what it offers. */
export type DLTreeSummary = {
  /** False while no DLTree source is enabled; the view is hidden then. */
  enabled: boolean;
  sources: {
    sourceId: number;
    displayName: string;
    fields: string[];
    /** The cards of the unowned codes this source lists; null while unknown. */
    coverage?: OpenListCardCoverage | null;
  }[];
  /** Every source's declared optional fields together. */
  fields: string[];
  /** The cards of the unowned codes any enabled source lists, each code once; null while unknown. */
  coverage?: OpenListCardCoverage | null;
  /** When this account last looked at newly listed works; null before the first time. */
  newSeenAt: string | null;
  /** Unowned works listed since `newSeenAt`. */
  newUnseen: number;
};

export type DLTreeBatch = {
  /** Passed back unchanged as `batch`. */
  key: string;
  /**
   * When Kikoto first saw the batch; null for a revision the list already held
   * when the source first synced, which sorts last.
   */
  listedAt: string | null;
  /** The batch's works the ownership keeps. */
  total: number;
};

export type DLTreePage<T> = { items: T[]; total: number; page: number; pageSize: number };

export type DLTreeNewPage = DLTreePage<DLTreeWorkItem> & {
  /** The latest batches, newest first. */
  batches: DLTreeBatch[];
  /** The batch shown; null when there is none. */
  batch: string | null;
};

export type DLTreeWorksOrder = "code" | "added" | "release" | "rating" | "sales";
export type DLTreeCirclesOrder = "unowned" | "total" | "name" | "latest";

/** A browse of every listed work. `tag`, `circle`, and `voice` terms with a leading `-` exclude. */
export type DLTreeWorksQuery = {
  source?: number | null;
  q?: string;
  tag?: string[];
  circle?: string[];
  voice?: string[];
  type?: string[];
  ratingMin?: number | null;
  salesMin?: number | null;
  ownership?: DLTreeOwnership;
  order?: DLTreeWorksOrder;
  desc?: boolean;
  page?: number;
  pageSize?: number;
};

export type DLTreeCirclesQuery = {
  source?: number | null;
  q?: string;
  ownership?: DLTreeOwnership;
  order?: DLTreeCirclesOrder;
  page?: number;
  pageSize?: number;
};

/** The listed works of one circle name, with how many of them the library holds. */
export type DLTreeCircle = {
  name: string;
  /** The circle page's id when the name matches a known circle; otherwise null. */
  circleId: string | null;
  total: number;
  local: number;
  remote: number;
  /** Listed works the library does not hold. */
  unowned: number;
  coverCode: string;
  coverUrl: string;
  followed: boolean;
  /** Positive when the account's taste profile likes the circle; 0 otherwise. */
  affinity: number;
};

export type DLTreePick = DLTreeWorkItem & { reason: ForYouReason };

/** The card fill a pick draw offers for the circles and voices the account likes. */
export type DLTreeDirectedFill = {
  entities: number;
  codes: number;
  requests: number;
  seconds: number;
  /** A directed fill runs; its progress is `getDLTreePicksFill`. Sent also when nothing is left to estimate. */
  running?: boolean;
};

export type DLTreePicks = {
  items: DLTreePick[];
  /** Drawn by DLsite rating and sales, without a taste profile to go by. */
  coldStart: boolean;
  /** Null for an account that cannot manage sources, or when nothing is left to fill and no fill runs. */
  directedFill: DLTreeDirectedFill | null;
};

/** A card fill of a DLTree source's codes. A full fill of every code is deliberately not offered. */
export type DLTreeCardFillRequest = {
  mode?: "refresh" | "recheck";
  olderThanDays?: number;
  retryFailed?: boolean;
  cacheCovers: boolean;
};

function appendAll(params: URLSearchParams, key: string, values: readonly string[] | undefined) {
  for (const value of values ?? []) if (value) params.append(key, value);
}

function sourceParams(source: number | null | undefined) {
  const params = new URLSearchParams();
  if (source) params.set("source", String(source));
  return params;
}

function query(params: URLSearchParams) {
  return params.size ? `?${params}` : "";
}

/** The query string of a browse of every listed work, leaving out the server's defaults. */
export function dltreeWorksSearch(request: DLTreeWorksQuery) {
  const params = sourceParams(request.source);
  if (request.q?.trim()) params.set("q", request.q.trim());
  appendAll(params, "tag", request.tag);
  appendAll(params, "circle", request.circle);
  appendAll(params, "voice", request.voice);
  appendAll(params, "type", request.type);
  if (request.ratingMin) params.set("ratingMin", String(request.ratingMin));
  if (request.salesMin) params.set("salesMin", String(request.salesMin));
  if (request.ownership && request.ownership !== "unowned") params.set("ownership", request.ownership);
  if (request.order && request.order !== "code") params.set("order", request.order);
  if (request.desc === false) params.set("desc", "false");
  if (request.page && request.page > 1) params.set("page", String(request.page));
  if (request.pageSize) params.set("pageSize", String(request.pageSize));
  return query(params);
}

export const dltreeApi = {
  syncDLTreeSource: (id: number) => postJSON<DLTreeSyncResult>(`/api/file-sources/${id}/dltree-sync`),
  getDLTreeListings: (codes: string[], signal?: AbortSignal) =>
    getJSON<DLTreeListingsResponse>(`/api/dltree-listings?codes=${encodeURIComponent(codes.join(","))}`, signal),
  getWorkDLTreeListings: (code: string, signal?: AbortSignal) =>
    getJSON<DLTreeWorkListings>(`/api/works/${encodeURIComponent(code)}/dltree-listings`, signal),
  checkWorkDLTreeListings: (code: string) =>
    postJSON<DLTreeWorkListings>(`/api/works/${encodeURIComponent(code)}/dltree-listings`),

  getDLTreeSummary: (signal?: AbortSignal) => getJSON<DLTreeSummary>("/api/dltree/summary", signal),
  markDLTreeNewSeen: () => postJSON<DLTreeSummary>("/api/dltree/new/seen"),
  getDLTreeNew: (
    request: {
      source?: number | null;
      batch?: string | null;
      ownership?: DLTreeOwnership;
      page?: number;
      pageSize?: number;
    },
    signal?: AbortSignal,
  ) => {
    const params = sourceParams(request.source);
    if (request.batch) params.set("batch", request.batch);
    if (request.ownership && request.ownership !== "unowned") params.set("ownership", request.ownership);
    if (request.page && request.page > 1) params.set("page", String(request.page));
    if (request.pageSize) params.set("pageSize", String(request.pageSize));
    return getJSON<DLTreeNewPage>(`/api/dltree/new${query(params)}`, signal);
  },
  getDLTreeWorks: (request: DLTreeWorksQuery, signal?: AbortSignal) =>
    getJSON<DLTreePage<DLTreeWorkItem>>(`/api/dltree/works${dltreeWorksSearch(request)}`, signal),
  getDLTreeTypes: (request: { source?: number | null; ownership?: DLTreeOwnership }, signal?: AbortSignal) => {
    const params = sourceParams(request.source);
    if (request.ownership && request.ownership !== "unowned") params.set("ownership", request.ownership);
    return getJSON<{ items: { value: string; count: number }[] }>(`/api/dltree/types${query(params)}`, signal);
  },
  getDLTreeCircles: (request: DLTreeCirclesQuery, signal?: AbortSignal) => {
    const params = sourceParams(request.source);
    if (request.q?.trim()) params.set("q", request.q.trim());
    if (request.ownership && request.ownership !== "unowned") params.set("ownership", request.ownership);
    if (request.order && request.order !== "unowned") params.set("order", request.order);
    if (request.page && request.page > 1) params.set("page", String(request.page));
    if (request.pageSize) params.set("pageSize", String(request.pageSize));
    return getJSON<DLTreePage<DLTreeCircle>>(`/api/dltree/circles${query(params)}`, signal);
  },
  getDLTreePicks: (request: { source?: number | null; count?: number; exclude?: string[] }, signal?: AbortSignal) => {
    const params = sourceParams(request.source);
    if (request.count) params.set("count", String(request.count));
    appendAll(params, "exclude", request.exclude);
    return getJSON<DLTreePicks>(`/api/dltree/picks${query(params)}`, signal);
  },
  startDLTreePicksFill: (cacheCovers: boolean) =>
    postJSONBody<OpenListCards>("/api/dltree/picks/fill", { cacheCovers }),
  /** The directed fill's progress; null when none ran since the server started. */
  getDLTreePicksFill: (signal?: AbortSignal) => getJSON<OpenListCards | null>("/api/dltree/picks/fill", signal),
  stopDLTreePicksFill: () => deleteJSON<unknown>("/api/dltree/picks/fill"),
  startDLTreeCardFill: (sourceId: number, request: DLTreeCardFillRequest) =>
    postJSONBody<FileSource>(`/api/file-sources/${sourceId}/dltree-cards/fills`, request),
  stopDLTreeCardFill: (sourceId: number) =>
    deleteJSON<FileSource>(`/api/file-sources/${sourceId}/dltree-cards/fills/current`),
};
