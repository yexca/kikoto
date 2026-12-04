import { describe, expect, it } from "vitest";

import { claimShortcutKey, shortcutKeyClass, type FocusKind, type ShortcutKeyClass } from "./shortcutClaim";

const take = { intercept: false };
const intercept = { intercept: true };

describe("claimShortcutKey", () => {
  it.each<[string, FocusKind, boolean, ShortcutKeyClass, { intercept: boolean } | null]>([
    ["nothing focused", "none", false, "space", take],
    ["a focused region", "other", true, "arrow", take],
    ["a clicked button and Space", "button", true, "space", intercept],
    ["a clicked button and a letter", "button", true, "other", intercept],
    ["a tabbed-to button and Space", "button", false, "space", null],
    ["a tabbed-to button and an arrow", "button", false, "arrow", take],
    ["a tabbed-to switch and Space", "toggle", false, "space", null],
    ["a tabbed-to switch and an arrow", "toggle", false, "arrow", take],
    ["a dragged slider and an arrow", "widget", true, "arrow", intercept],
    ["a tabbed-to slider and an arrow", "widget", false, "arrow", null],
    ["a tabbed-to select and a letter", "widget", false, "other", null],
    ["a clicked text field and Space", "text", true, "space", null],
    ["a tabbed-to text field and a letter", "text", false, "other", null],
  ])("%s", (_name, focus, pointerFocus, key, claim) => {
    expect(claimShortcutKey(key, { focus, pointerFocus, layer: false })).toEqual(claim);
  });

  it("leaves every key to a layer that owns its keys, however focus arrived", () => {
    expect(claimShortcutKey("space", { focus: "none", pointerFocus: false, layer: true })).toBeNull();
    expect(claimShortcutKey("arrow", { focus: "widget", pointerFocus: true, layer: true })).toBeNull();
  });
});

describe("shortcutKeyClass", () => {
  it.each([
    [" ", "space"],
    ["ArrowLeft", "arrow"],
    ["ArrowDown", "arrow"],
    ["k", "other"],
    ["Enter", "other"],
  ])("classes %j as %s", (key, keyClass) => {
    expect(shortcutKeyClass(key)).toBe(keyClass);
  });
});
