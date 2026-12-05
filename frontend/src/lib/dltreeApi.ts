import { getJSON, postJSON } from "@/lib/apiTransport";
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

export const dltreeApi = {
  syncDLTreeSource: (id: number) => postJSON<DLTreeSyncResult>(`/api/file-sources/${id}/dltree-sync`),
  getDLTreeListings: (codes: string[], signal?: AbortSignal) =>
    getJSON<DLTreeListingsResponse>(`/api/dltree-listings?codes=${encodeURIComponent(codes.join(","))}`, signal),
  getWorkDLTreeListings: (code: string, signal?: AbortSignal) =>
    getJSON<DLTreeWorkListings>(`/api/works/${encodeURIComponent(code)}/dltree-listings`, signal),
  checkWorkDLTreeListings: (code: string) =>
    postJSON<DLTreeWorkListings>(`/api/works/${encodeURIComponent(code)}/dltree-listings`),
};
