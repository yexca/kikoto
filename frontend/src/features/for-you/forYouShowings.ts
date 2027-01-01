import { accountScopeKey, sessionStore, type ClientStore } from "@/lib/clientStorage";
import type { ForYouColumn } from "@/lib/forYouApi";

const storageName = "kikoto:for-you-shown:v1";
// Works of far more draws than separate the kept draw from the newest one.
const rememberedShowings = 360;
const memoryShowings = new Map<string, string[]>();

/**
 * Claims the report that these works of a column of draw `drawId` were shown,
 * and answers the ones no earlier call in this browser tab claimed. The claim is
 * kept where the draw is kept, so a restored draw is not reported again, and it
 * is taken before the report is sent: a report that fails is not repeated, since
 * the server may have recorded it.
 */
export function claimForYouShowings(
  storageScope: string,
  drawId: string,
  column: ForYouColumn,
  workIds: readonly number[],
  store: ClientStore = sessionStore,
): number[] {
  const key = accountScopeKey(storageName, storageScope);
  const stored = store.readJSON(key);
  const claimed = memoryShowings.get(key) ?? (Array.isArray(stored) ? (stored as unknown[]).map(String) : []);
  const showing = (workId: number) => `${drawId}:${column}:${workId}`;
  const shown = workIds.filter((workId) => !claimed.includes(showing(workId)));
  if (shown.length === 0) return shown;
  const next = [...claimed, ...shown.map(showing)].slice(-rememberedShowings);
  memoryShowings.set(key, next);
  store.writeJSON(key, next);
  return shown;
}
