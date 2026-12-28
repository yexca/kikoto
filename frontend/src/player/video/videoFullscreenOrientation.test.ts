import { describe, expect, it } from "vitest";

import { type LandscapeLock, watchVideoFullscreenOrientation } from "@/player/video/videoFullscreenOrientation";

function fixture(size: { width: number; height: number }, lockResult: "resolve" | "reject" = "resolve") {
  const video = { videoWidth: size.width, videoHeight: size.height };
  const player: EventTarget & { contains: (node: unknown) => boolean } = Object.assign(new EventTarget(), {
    contains: (node: unknown) => node === player,
  });
  const doc = Object.assign(new EventTarget(), { fullscreenElement: null as unknown });
  const calls: string[] = [];
  const landscape: LandscapeLock = {
    lock: () => {
      calls.push("lock");
      return lockResult === "resolve" ? Promise.resolve() : Promise.reject(new Error("NotSupportedError"));
    },
    unlock: () => calls.push("unlock"),
  };
  const stop = watchVideoFullscreenOrientation(
    player as unknown as HTMLElement,
    () => video,
    doc as unknown as Parameters<typeof watchVideoFullscreenOrientation>[2],
    landscape,
  );
  const enter = (element: unknown = player) => {
    doc.fullscreenElement = element;
    doc.dispatchEvent(new Event("fullscreenchange"));
  };
  const exit = () => {
    doc.fullscreenElement = null;
    doc.dispatchEvent(new Event("fullscreenchange"));
  };
  const show = (width: number, height: number) => {
    Object.assign(video, { videoWidth: width, videoHeight: height });
    player.dispatchEvent(new Event("resize"));
  };
  return { calls, enter, exit, show, stop };
}

describe("video fullscreen orientation", () => {
  it("turns a landscape video to landscape while it is fullscreen", () => {
    const { calls, enter, exit } = fixture({ width: 1920, height: 1080 });
    enter();
    expect(calls).toEqual(["lock"]);
    exit();
    expect(calls).toEqual(["lock", "unlock"]);
  });

  it("leaves the screen alone for a portrait video or another fullscreen element", () => {
    const portrait = fixture({ width: 1080, height: 1920 });
    portrait.enter();
    portrait.exit();
    expect(portrait.calls).toEqual([]);

    const other = fixture({ width: 1920, height: 1080 });
    other.enter({ contains: () => false });
    expect(other.calls).toEqual([]);
  });

  it("locks once the size of a video that entered fullscreen before its metadata is known", () => {
    const { calls, enter, show } = fixture({ width: 0, height: 0 });
    enter();
    expect(calls).toEqual([]);
    show(1280, 720);
    expect(calls).toEqual(["lock"]);
  });

  it("keeps the lock while the next video of the same fullscreen session loads, until its size says otherwise", () => {
    const { calls, enter, show } = fixture({ width: 1920, height: 1080 });
    enter();
    show(0, 0);
    show(1280, 720);
    expect(calls).toEqual(["lock"]);
    show(0, 0);
    show(1080, 1920);
    expect(calls).toEqual(["lock", "unlock"]);
  });

  it("releases a held lock when the viewer closes during fullscreen", () => {
    const { calls, enter, stop } = fixture({ width: 1920, height: 1080 });
    enter();
    stop();
    expect(calls).toEqual(["lock", "unlock"]);
  });

  it("does not release a lock the screen refused", async () => {
    const { calls, enter, exit } = fixture({ width: 1920, height: 1080 }, "reject");
    enter();
    await Promise.resolve();
    exit();
    expect(calls).toEqual(["lock"]);
  });
});
