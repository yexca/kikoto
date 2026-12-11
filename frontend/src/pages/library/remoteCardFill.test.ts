import { describe, expect, it } from "vitest";

import { cardPauseDelay, cardRefreshDelay, trackCardFill } from "./remoteCardFill";

describe("remote card fill", () => {
  it("keeps reading a large page while cards keep arriving, however long it takes", () => {
    let progress = trackCardFill(null, "1:1:", 96, 0);
    for (let pending = 95, now = 4_000; pending > 0; pending -= 1, now += 4_000) {
      progress = trackCardFill(progress, "1:1:", pending, now);
      expect(cardRefreshDelay(progress, now)).toBe(4_000);
    }
  });

  it("reads less often while nothing arrives and stalls after two minutes", () => {
    const progress = trackCardFill(null, "1:1:", 5, 0);
    // A count that leaves and rejoins the queue is not progress.
    const rejoined = trackCardFill(trackCardFill(progress, "1:1:", 6, 30_000), "1:1:", 5, 60_000);
    expect(rejoined.progressAt).toBe(0);
    expect(cardRefreshDelay(rejoined, 60_000)).toBe(15_000);
    expect(cardRefreshDelay(rejoined, 100_000)).toBe(20_000);
    expect(cardRefreshDelay(rejoined, 120_000)).toBeNull();
    // Another page starts over.
    expect(cardRefreshDelay(trackCardFill(rejoined, "1:2:", 5, 120_000), 120_000)).toBe(4_000);
  });

  it("waits out a provider pause by this device's clock, never in a tight loop", () => {
    expect(cardPauseDelay(300_000, 0)).toBe(301_000);
    expect(cardPauseDelay(1_000, 60_000)).toBe(2_000);
    // A read after the pause that failed is tried again only slowly.
    expect(cardPauseDelay(1_000, 60_000, true)).toBe(20_000);
  });
});
