import type {
  DLTreeBatch,
  DLTreeCirclesOrder,
  DLTreeOwnership,
  DLTreeWorkItem,
  DLTreeWorksOrder,
  DLTreeWorksQuery,
  OpenListCardCoverage,
} from "@/lib/api";

/** The view's three sections, in their order on the page. */
export const LISTED_SECTIONS = ["new", "picks", "all"] as const;
export type ListedSection = (typeof LISTED_SECTIONS)[number];

/** All browses works, or the circles that group them. */
export type ListedBrowse = "works" | "circles";

export const LISTED_OWNERSHIPS = ["unowned", "remote", "all"] as const satisfies readonly DLTreeOwnership[];
export const LISTED_WORKS_ORDERS = [
  "code",
  "added",
  "release",
  "rating",
  "sales",
] as const satisfies readonly DLTreeWorksOrder[];
export const LISTED_CIRCLES_ORDERS = [
  "unowned",
  "total",
  "name",
  "latest",
] as const satisfies readonly DLTreeCirclesOrder[];

/** Page sizes the server accepts. */
export const LISTED_PAGE_SIZES = [24, 48, 96] as const;
export type ListedPageSize = (typeof LISTED_PAGE_SIZES)[number];

/** Works a pick draw asks for, the server's default. */
export const LISTED_PICK_COUNT = 6;

/**
 * Everything the Listed view keeps in the address. `newOwned` widens New
 * listings to owned works; the other filters belong to All.
 */
export type ListedState = {
  section: ListedSection | null;
  source: number | null;
  batch: string | null;
  newOwned: boolean;
  newPage: number;
  browse: ListedBrowse;
  q: string;
  ownership: DLTreeOwnership;
  types: string[];
  tags: string[];
  circles: string[];
  voices: string[];
  worksOrder: DLTreeWorksOrder;
  circlesOrder: DLTreeCirclesOrder;
  desc: boolean;
  page: number;
};

/** Every query key the view writes; leaving the view removes them. */
export const LISTED_SEARCH_KEYS = [
  "section",
  "source",
  "batch",
  "newOwned",
  "newPage",
  "browse",
  "q",
  "ownership",
  "type",
  "tag",
  "circle",
  "voice",
  "order",
  "desc",
  "page",
] as const;

function positive(value: string | null) {
  const number = Number(value);
  return Number.isInteger(number) && number > 0 ? number : null;
}

function oneOf<T extends string>(options: readonly T[], value: string | null): T | null {
  return options.find((option) => option === value) ?? null;
}

function terms(params: URLSearchParams, key: string) {
  return [...new Set(params.getAll(key).map((value) => value.trim()))].filter((value) => value && value !== "-");
}

export function listedStateFromSearch(search: string): ListedState {
  const params = new URLSearchParams(search);
  const browse: ListedBrowse = params.get("browse") === "circles" ? "circles" : "works";
  const order = params.get("order");
  return {
    section: oneOf(LISTED_SECTIONS, params.get("section")),
    source: positive(params.get("source")),
    batch: params.get("batch") || null,
    newOwned: params.get("newOwned") === "1",
    newPage: positive(params.get("newPage")) ?? 1,
    browse,
    q: params.get("q") ?? "",
    ownership: oneOf(LISTED_OWNERSHIPS, params.get("ownership")) ?? "unowned",
    types: terms(params, "type"),
    tags: terms(params, "tag"),
    circles: terms(params, "circle"),
    voices: terms(params, "voice"),
    worksOrder: (browse === "works" && oneOf(LISTED_WORKS_ORDERS, order)) || "code",
    circlesOrder: (browse === "circles" && oneOf(LISTED_CIRCLES_ORDERS, order)) || "unowned",
    desc: params.get("desc") !== "false",
    page: positive(params.get("page")) ?? 1,
  };
}

/**
 * The query with the view's state written over `search`, keeping keys the
 * view does not own and leaving out every default, so the plain view reads
 * `?view=listed`.
 */
export function listedSearch(search: string, state: ListedState): string {
  const params = new URLSearchParams(search);
  for (const key of LISTED_SEARCH_KEYS) params.delete(key);
  params.set("view", "listed");
  const set = (key: string, value: string | null | false) => {
    if (value) params.set(key, value);
  };
  set("section", state.section);
  set("source", state.source ? String(state.source) : null);
  set("batch", state.batch);
  set("newOwned", state.newOwned && "1");
  set("newPage", state.newPage > 1 && String(state.newPage));
  set("browse", state.browse === "circles" && "circles");
  set("q", state.q.trim() || null);
  set("ownership", state.ownership !== "unowned" && state.ownership);
  for (const value of state.types) params.append("type", value);
  for (const value of state.tags) params.append("tag", value);
  for (const value of state.circles) params.append("circle", value);
  for (const value of state.voices) params.append("voice", value);
  if (state.browse === "circles") set("order", state.circlesOrder !== "unowned" && state.circlesOrder);
  else {
    set("order", state.worksOrder !== "code" && state.worksOrder);
    set("desc", !state.desc && "false");
  }
  set("page", state.page > 1 && String(state.page));
  return `?${params}`;
}

/**
 * A change to All's filters starts from its first page; the section and the
 * New listings' state stay.
 */
export function withAllFilters(state: ListedState, patch: Partial<ListedState>): ListedState {
  return { ...state, ...patch, page: 1, section: "all" };
}

/** The browse of every work that the All section's state asks for. */
export function listedWorksQuery(state: ListedState, pageSize: number): DLTreeWorksQuery {
  return {
    source: state.source,
    q: state.q,
    tag: state.tags,
    circle: state.circles,
    voice: state.voices,
    type: state.types,
    ownership: state.ownership,
    order: state.worksOrder,
    desc: state.desc,
    page: state.page,
    pageSize,
  };
}

/** A term that excludes, written with a leading `-`, and the name it names. */
export function listedTerm(value: string): { name: string; exclude: boolean } {
  return value.startsWith("-") ? { name: value.slice(1), exclude: true } : { name: value, exclude: false };
}

export function listedPageSize(value: unknown): ListedPageSize {
  return LISTED_PAGE_SIZES.find((size) => size === Number(value)) ?? 24;
}

/**
 * The shares of listed codes a card describes: through a library work, a
 * DLsite card, or DLsite listing no such product; the rest have no card yet.
 * Each is a fraction from 0 to 1, and `covered` is the first two together.
 */
export function listedCoverageShares(coverage: OpenListCardCoverage) {
  const total = Math.max(coverage.codes, 0);
  const share = (count: number) => (total > 0 ? Math.max(0, count) / total : 0);
  return {
    library: share(coverage.described),
    card: share(coverage.found),
    notFound: share(coverage.notFound),
    covered: share(coverage.described + coverage.found),
  };
}

/** When Kikoto first saw a batch; null for one the list held before the source first synced. */
export function listedBatchDate(batch: DLTreeBatch): Date | null {
  if (!batch.listedAt) return null;
  const date = new Date(batch.listedAt);
  return Number.isNaN(date.getTime()) ? null : date;
}

/** The codes among `items` that show the mirror alone while the server fills their cards. */
export function listingOnlyCodes(items: readonly DLTreeWorkItem[]): string[] {
  return items.filter((item) => !item.work && item.fallback.described === "listing").map((item) => item.code);
}
