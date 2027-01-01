/**
 * The Record page location. The URL names the open folder and an open video or
 * photo overlay; the history entry carries the breadcrumb trail that led to
 * the folder so Back and reload restore it without another lookup.
 */

export const RECORDS_PATH = "/records";

export type RecordOverlay = { kind: "video" | "photo"; assetId: number };

export type RecordsLocation = {
  /** The open folder; 0 is the record root. */
  folderId: number;
  overlay: RecordOverlay | null;
};

/** One breadcrumb step below the root, with the artwork its parent listing reported. */
export type RecordCrumb = {
  id: number;
  name: string;
  posterUrl?: string;
  backdropUrl?: string;
};

export type RecordsNavigation =
  | { mode: "push" | "replace"; href: string; state: Record<string, unknown> }
  /** Return to the entry below, which shows the same folder without the overlay. */
  | { mode: "back"; fallback: { href: string; state: Record<string, unknown> } };

const trailStateKey = "recordTrail";
const overlayStateKey = "recordOverlay";
const maxTrailLength = 64;

function positiveId(value: string | null) {
  if (!value || !/^\d+$/.test(value)) return null;
  const parsed = Number(value);
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : null;
}

export function readRecordsLocation(search: string): RecordsLocation {
  const params = new URLSearchParams(search);
  const play = positiveId(params.get("play"));
  const photo = positiveId(params.get("photo"));
  return {
    folderId: positiveId(params.get("folder")) ?? 0,
    overlay: play ? { kind: "video", assetId: play } : photo ? { kind: "photo", assetId: photo } : null,
  };
}

/** The canonical href; default values stay out of the URL. */
export function recordsHref(location: RecordsLocation) {
  const params = new URLSearchParams();
  if (location.folderId > 0) params.set("folder", String(location.folderId));
  if (location.overlay)
    params.set(location.overlay.kind === "video" ? "play" : "photo", String(location.overlay.assetId));
  const query = params.toString();
  return query ? `${RECORDS_PATH}?${query}` : RECORDS_PATH;
}

function stateRecord(state: unknown): Record<string, unknown> {
  return state && typeof state === "object" && !Array.isArray(state) ? { ...(state as Record<string, unknown>) } : {};
}

function crumbFromValue(value: unknown): RecordCrumb | null {
  if (!value || typeof value !== "object") return null;
  const record = value as Record<string, unknown>;
  if (typeof record.id !== "number" || !Number.isSafeInteger(record.id) || record.id <= 0) return null;
  if (typeof record.name !== "string") return null;
  const crumb: RecordCrumb = { id: record.id, name: record.name };
  if (typeof record.posterUrl === "string") crumb.posterUrl = record.posterUrl;
  if (typeof record.backdropUrl === "string") crumb.backdropUrl = record.backdropUrl;
  return crumb;
}

/**
 * The trail a history entry carries for this folder, or null when the entry
 * has none or it names another folder, as after a pasted link.
 */
export function recordTrailFromState(state: unknown, folderId: number): RecordCrumb[] | null {
  const value = stateRecord(state)[trailStateKey];
  if (!Array.isArray(value)) return folderId === 0 ? [] : null;
  const trail = value.map(crumbFromValue);
  if (trail.some((crumb) => crumb === null)) return null;
  const crumbs = trail as RecordCrumb[];
  if (folderId === 0) return crumbs.length === 0 ? [] : null;
  return crumbs.length > 0 && crumbs[crumbs.length - 1].id === folderId ? crumbs : null;
}

export function historyStateWithRecordTrail(state: unknown, trail: readonly RecordCrumb[]) {
  return { ...stateRecord(state), [trailStateKey]: trail.slice(-maxTrailLength) };
}

/** Whether this entry was pushed to open an overlay over its folder; a video that shrank has left it since. */
export function isRecordOverlayEntry(state: unknown) {
  return stateRecord(state)[overlayStateKey] === true;
}

function withoutOverlayMarker(state: unknown) {
  const next = stateRecord(state);
  delete next[overlayStateKey];
  return next;
}

/** Opens a child folder as a new history entry. */
export function openFolderNavigation(
  current: RecordsLocation,
  trail: readonly RecordCrumb[],
  folder: RecordCrumb,
): RecordsNavigation {
  return {
    mode: "push",
    href: recordsHref({ ...current, folderId: folder.id, overlay: null }),
    state: historyStateWithRecordTrail({}, [...trail, folder]),
  };
}

/** Opens a breadcrumb ancestor (an index into the trail, -1 for the root) as a new entry. */
export function openCrumbNavigation(
  current: RecordsLocation,
  trail: readonly RecordCrumb[],
  index: number,
): RecordsNavigation {
  const nextTrail = index < 0 ? [] : trail.slice(0, index + 1);
  const folderId = nextTrail.length > 0 ? nextTrail[nextTrail.length - 1].id : 0;
  return {
    mode: "push",
    href: recordsHref({ ...current, folderId, overlay: null }),
    state: historyStateWithRecordTrail({}, nextTrail),
  };
}

/** Opens a video or photo over the folder as its own entry, so Back closes it. */
export function openOverlayNavigation(
  current: RecordsLocation,
  state: unknown,
  overlay: RecordOverlay,
): RecordsNavigation {
  if (current.overlay) return stepOverlayNavigation(current, state, overlay.assetId);
  return {
    mode: "push",
    href: recordsHref({ ...current, overlay }),
    state: { ...withoutOverlayMarker(state), [overlayStateKey]: true },
  };
}

/**
 * Opens a video in its own folder, as Continue watching does.
 * The player sits over that folder in a new entry, so closing it goes back to
 * the folder where it was opened; the player's folder trail is recovered from
 * its listing.
 */
export function openFolderVideoNavigation(
  current: RecordsLocation,
  folderId: number,
  assetId: number,
): RecordsNavigation {
  return {
    mode: "push",
    href: recordsHref({ ...current, folderId, overlay: { kind: "video", assetId } }),
    state: { [overlayStateKey]: true },
  };
}

/**
 * Opens the folder of an audio file the Continue list plays, as a new entry;
 * the folder trail is recovered from its listing.
 */
export function openContinueFolderNavigation(current: RecordsLocation, folderId: number): RecordsNavigation {
  return { mode: "push", href: recordsHref({ ...current, folderId, overlay: null }), state: {} };
}

/** Moves the open overlay to a sibling without adding a Back step. */
export function stepOverlayNavigation(current: RecordsLocation, state: unknown, assetId: number): RecordsNavigation {
  if (!current.overlay) return { mode: "replace", href: recordsHref(current), state: stateRecord(state) };
  return {
    mode: "replace",
    href: recordsHref({ ...current, overlay: { ...current.overlay, assetId } }),
    state: stateRecord(state),
  };
}

/**
 * Takes a video that shrinks out of the address, while its player finishes
 * off the screen. The entry stays, showing the folder alone, until the player
 * closes or something else opens.
 */
export function shrinkOverlayNavigation(current: RecordsLocation, state: unknown): RecordsNavigation {
  return { mode: "replace", href: recordsHref({ ...current, overlay: null }), state: stateRecord(state) };
}

/** What opens from the entry of a shrunk video takes that entry's place, so Back does not pass it. */
export function overShrunkOverlay(
  navigation: RecordsNavigation,
  current: RecordsLocation,
  state: unknown,
): RecordsNavigation {
  if (navigation.mode !== "push" || current.overlay || !isRecordOverlayEntry(state)) return navigation;
  return { ...navigation, mode: "replace" };
}

/**
 * Closes the overlay. An overlay this page opened returns through history, so
 * the folder entry below it is reused; one opened from a pasted or reloaded
 * link has no such entry and is replaced by its folder instead.
 */
export function closeOverlayNavigation(current: RecordsLocation, state: unknown): RecordsNavigation {
  const fallback = { href: recordsHref({ ...current, overlay: null }), state: withoutOverlayMarker(state) };
  if (isRecordOverlayEntry(state)) return { mode: "back", fallback };
  return { mode: "replace", ...fallback };
}
