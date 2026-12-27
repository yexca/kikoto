import { accountScopeKey, sessionStore, type ClientStore } from "@/lib/clientStorage";
import type { ForYouColumn } from "@/lib/forYouApi";

const storageName = "kikoto:for-you-shown:v1";
// Far more draws than separate the kept draw from the newest one.
const rememberedShowings = 60;
const memoryShowings = new Map<string, string[]>();

/**
 * Claims the report that a column of draw `drawId` was shown: true for the
 * first call, false for every later one in this browser tab. The claim is kept
 * where the draw is kept, so a restored draw is not reported again, and it is
 * taken before the report is sent: a report that fails is not repeated, since
 * the server may have recorded it.
 */
export function claimForYouShowing(
  storageScope: string,
  drawId: string,
  column: ForYouColumn,
  store: ClientStore = sessionStore,
): boolean {
  const key = accountScopeKey(storageName, storageScope);
  const stored = store.readJSON(key);
  const claimed = memoryShowings.get(key) ?? (Array.isArray(stored) ? (stored as unknown[]).map(String) : []);
  const showing = `${drawId}:${column}`;
  if (claimed.includes(showing)) return false;
  const next = [...claimed, showing].slice(-rememberedShowings);
  memoryShowings.set(key, next);
  store.writeJSON(key, next);
  return true;
}
