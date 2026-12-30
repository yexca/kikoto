import { describe, expect, it, vi } from "vitest";

import { dismissKeyboardOnEnter, isEnterKey } from "./keyboard";

function keyboardEvent(overrides: Record<string, unknown> = {}) {
  const blur = vi.fn();
  const preventDefault = vi.fn();
  return {
    key: "Enter",
    keyCode: 13,
    nativeEvent: { isComposing: false },
    currentTarget: { blur },
    preventDefault,
    ...overrides,
  } as unknown as React.KeyboardEvent<HTMLInputElement>;
}

describe("isEnterKey", () => {
  it("accepts Enter only outside an input method's candidate list", () => {
    expect(isEnterKey(keyboardEvent())).toBe(true);
    expect(isEnterKey(keyboardEvent({ key: "a" }))).toBe(false);
    expect(isEnterKey(keyboardEvent({ nativeEvent: { isComposing: true } }))).toBe(false);
    // Safari reports the Enter that picks a candidate after the composition ended.
    expect(isEnterKey(keyboardEvent({ keyCode: 229 }))).toBe(false);
  });
});

describe("dismissKeyboardOnEnter", () => {
  it("prevents the default and blurs an ordinary Enter key", () => {
    const event = keyboardEvent();
    dismissKeyboardOnEnter(event);
    expect(event.preventDefault).toHaveBeenCalledOnce();
    expect(event.currentTarget.blur).toHaveBeenCalledOnce();
  });

  it.each([{ key: "Escape" }, { keyCode: 229 }, { nativeEvent: { isComposing: true } }])(
    "leaves composition and non-Enter input alone (%j)",
    (override) => {
      const event = keyboardEvent(override);
      dismissKeyboardOnEnter(event);
      expect(event.preventDefault).not.toHaveBeenCalled();
      expect(event.currentTarget.blur).not.toHaveBeenCalled();
    },
  );
});
