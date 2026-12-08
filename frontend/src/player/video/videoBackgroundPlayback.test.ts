import { describe, expect, it } from "vitest";

import { pausedByHiddenPage } from "@/player/video/videoBackgroundPlayback";

describe("pausedByHiddenPage", () => {
  const playing = { wantedPlayback: true, ended: false, hidden: true, hiddenAt: 1000, now: 1500 };

  it("hands off a pause the system makes as the page hides, before or after its visibility event", () => {
    expect(pausedByHiddenPage(playing)).toBe(true);
    expect(pausedByHiddenPage({ ...playing, hiddenAt: null })).toBe(true);
  });

  it("keeps a pause the viewer or the player made", () => {
    expect(pausedByHiddenPage({ ...playing, hidden: false })).toBe(false);
    expect(pausedByHiddenPage({ ...playing, wantedPlayback: false })).toBe(false);
    expect(pausedByHiddenPage({ ...playing, ended: true })).toBe(false);
    // Lock screen controls pause long after the screen turned off.
    expect(pausedByHiddenPage({ ...playing, now: 60_000 })).toBe(false);
  });
});
