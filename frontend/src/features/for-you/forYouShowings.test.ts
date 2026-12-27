import { afterEach, describe, expect, it, vi } from "vitest";

import { clientStore, type StorageArea } from "@/lib/clientStorage";

function memoryStorage(overrides: StorageArea = {}) {
  const values = new Map<string, string>();
  const area: StorageArea = {
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => void values.set(key, value),
    removeItem: (key) => void values.delete(key),
    ...overrides,
  };
  return clientStore(() => area);
}

/** The module as a new page load sees it: only what storage holds is left. */
async function loadPage() {
  vi.resetModules();
  return (await import("./forYouShowings")).claimForYouShowing;
}

describe("For you showings", () => {
  afterEach(() => vi.resetModules());

  it("reports each column of a draw once, also after a reload", async () => {
    const storage = memoryStorage();
    let claim = await loadPage();
    expect(claim("server:user-1", "draw-1", "maybe_like", storage)).toBe(true);
    expect(claim("server:user-1", "draw-1", "maybe_like", storage)).toBe(false);

    claim = await loadPage();
    expect(claim("server:user-1", "draw-1", "maybe_like", storage)).toBe(false);
    // The column shown first after the reload is still to be reported.
    expect(claim("server:user-1", "draw-1", "try_new", storage)).toBe(true);
    expect(claim("server:user-1", "draw-2", "maybe_like", storage)).toBe(true);
    // A newer draw does not reopen the one a reload may restore.
    expect(claim("server:user-1", "draw-1", "maybe_like", storage)).toBe(false);
  });

  it("keeps each account's showings apart", async () => {
    const storage = memoryStorage();
    const claim = await loadPage();
    expect(claim("server:user-1", "draw-1", "maybe_like", storage)).toBe(true);
    expect(claim("server:user-2", "draw-1", "maybe_like", storage)).toBe(true);
  });

  it("still reports once while session storage is unusable", async () => {
    const claim = await loadPage();
    const storage = memoryStorage({
      getItem: () => "{not json",
      setItem: () => {
        throw new Error("quota exceeded");
      },
    });
    expect(claim("server:user-1", "draw-1", "maybe_like", storage)).toBe(true);
    expect(claim("server:user-1", "draw-1", "maybe_like", storage)).toBe(false);
  });
});
