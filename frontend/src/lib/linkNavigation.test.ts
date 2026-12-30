import type { MouseEvent } from "react";
import { describe, expect, it, vi } from "vitest";

import { openLinkInPlace } from "./linkNavigation";

function click(change: Partial<MouseEvent<HTMLAnchorElement>> = {}) {
  return {
    button: 0,
    metaKey: false,
    ctrlKey: false,
    shiftKey: false,
    altKey: false,
    defaultPrevented: false,
    preventDefault: vi.fn(),
    ...change,
  } as unknown as MouseEvent<HTMLAnchorElement>;
}

describe("openLinkInPlace", () => {
  it("opens the link in the app on a plain primary click", () => {
    const event = click();
    const open = vi.fn();
    openLinkInPlace(event, open);

    expect(event.preventDefault).toHaveBeenCalledOnce();
    expect(open).toHaveBeenCalledOnce();
  });

  it.each([{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }])(
    "leaves %o to the browser",
    (change) => {
      const event = click(change);
      const open = vi.fn();
      openLinkInPlace(event, open);

      expect(event.preventDefault).not.toHaveBeenCalled();
      expect(open).not.toHaveBeenCalled();
    },
  );
});
