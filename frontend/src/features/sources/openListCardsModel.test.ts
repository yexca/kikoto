import { describe, expect, it } from "vitest";

import type { OpenListCards } from "@/lib/api";

import { openListCardFillEstimate, openListCardsAction, openListCardsPercent } from "./openListCardsModel";

function cards(overrides: Partial<OpenListCards> = {}): OpenListCards {
  return {
    codes: 100,
    described: 20,
    found: 50,
    notFound: 5,
    remaining: 25,
    running: false,
    waiting: false,
    path: "",
    retry: false,
    cacheCovers: false,
    current: "",
    failed: 0,
    etaSeconds: null,
    secondsPerRequest: 1.5,
    ...overrides,
  };
}

describe("openListCardsModel", () => {
  it("offers Stop while a fill runs, Fill while other codes are left, and Retry when only failed ones are", () => {
    expect(openListCardsAction(cards({ running: true }))).toBe("stop");
    expect(openListCardsAction(cards({ failed: 3 }))).toBe("fill");
    expect(openListCardsAction(cards({ remaining: 3, failed: 3 }))).toBe("retry");
    expect(openListCardsAction(cards({ remaining: 0 }))).toBeNull();
  });

  it("reaches 100 percent only when every code is covered", () => {
    expect(openListCardsPercent(cards({ codes: 1000, described: 0, found: 999 }))).toBe(99);
    expect(openListCardsPercent(cards({ codes: 0, described: 0, found: 0 }))).toBe(0);
  });

  it("counts a cover request per work only when covers are cached", () => {
    expect(openListCardFillEstimate(40, 1.5, false)).toEqual({ requests: 40, seconds: 60 });
    expect(openListCardFillEstimate(40, 1.5, true)).toEqual({ requests: 80, seconds: 120 });
  });
});
