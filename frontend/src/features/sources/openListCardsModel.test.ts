import { describe, expect, it } from "vitest";

import type { OpenListCards } from "@/lib/api";

import {
  openListCardFillEstimate,
  openListCardsActions,
  openListCardsDefaultRefreshAge,
  openListCardsPercent,
  openListCardsProgress,
} from "./openListCardsModel";

function cards(overrides: Partial<OpenListCards> = {}): OpenListCards {
  return {
    codes: 100,
    described: 20,
    found: 50,
    notFound: 5,
    remaining: 25,
    foundOlderThan: {},
    running: false,
    waiting: false,
    path: "",
    retry: false,
    auto: false,
    cacheCovers: false,
    current: "",
    failed: 0,
    etaSeconds: null,
    secondsPerRequest: 1.5,
    kind: "",
    done: 0,
    left: null,
    stopReason: null,
    ...overrides,
  };
}

describe("openListCardsModel", () => {
  it("offers Stop alone while a fill runs, Fill while codes without a card are left, and Retry while any failed", () => {
    expect(openListCardsActions(cards({ running: true, failed: 3 }))).toEqual(["stop"]);
    expect(openListCardsActions(cards({ remaining: 25 }))).toEqual(["fill"]);
    expect(openListCardsActions(cards({ remaining: 0, failed: 3 }))).toEqual(["retry"]);
    expect(openListCardsActions(cards({ remaining: 0 }))).toEqual([]);
  });

  it("offers Fill and Retry together when failed refreshes outnumber, or are outnumbered by, the codes left", () => {
    // Failed refreshes still hold their cards, so they are not among the codes left.
    expect(openListCardsActions(cards({ remaining: 10, failed: 50 }))).toEqual(["fill", "retry"]);
    expect(openListCardsActions(cards({ remaining: 50, failed: 10 }))).toEqual(["fill", "retry"]);
  });

  it("reaches 100 percent only when every code is covered", () => {
    expect(openListCardsPercent(cards({ codes: 1000, described: 0, found: 999 }))).toBe(99);
    expect(openListCardsPercent(cards({ codes: 0, described: 0, found: 0 }))).toBe(0);
  });

  it("measures a fill by the codes it settled, and a refresh or an automatic fill by the codes it asked about", () => {
    expect(openListCardsProgress(cards({ running: true, kind: "fill", done: 10, left: 15 }))).toBe(0.75);
    expect(openListCardsProgress(cards({ running: true, kind: "fill", auto: true, done: 3, left: 1 }))).toBe(0.75);
    expect(openListCardsProgress(cards({ running: true, kind: "refresh", done: 10, left: 30 }))).toBe(0.25);
    expect(openListCardsProgress(cards({ running: true, kind: "recheck", done: 0, left: 0 }))).toBe(1);
  });

  it("starts a refresh at 90 days, or at 30 when no card is that old", () => {
    expect(openListCardsDefaultRefreshAge(cards({ foundOlderThan: { "30": 8, "90": 3 } }))).toBe(90);
    expect(openListCardsDefaultRefreshAge(cards({ foundOlderThan: { "30": 8, "90": 0 } }))).toBe(30);
  });

  it("counts a cover request per work only when covers are cached", () => {
    expect(openListCardFillEstimate(40, 1.5, false)).toEqual({ requests: 40, seconds: 60 });
    expect(openListCardFillEstimate(40, 1.5, true)).toEqual({ requests: 80, seconds: 120 });
  });
});
