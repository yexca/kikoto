import { describe, expect, it, vi } from "vitest";

import {
  nextVideoPlaybackRate,
  runVideoShortcut,
  VIDEO_SHORTCUT_GUIDE,
  videoShortcut,
  videoShortcutKeyLabel,
} from "@/player/video/videoShortcuts";

function key(value: string, options: { code?: string; shiftKey?: boolean; ctrlKey?: boolean } = {}) {
  return {
    key: value,
    code: options.code ?? "",
    shiftKey: options.shiftKey ?? false,
    altKey: false,
    ctrlKey: options.ctrlKey ?? false,
    metaKey: false,
  };
}

describe("video stage shortcuts", () => {
  it("maps the playback keys", () => {
    expect(videoShortcut(key(" "))).toEqual({ action: "togglePlay" });
    expect(videoShortcut(key("k"))).toEqual({ action: "togglePlay" });
    expect(videoShortcut(key("j"))).toEqual({ action: "seek", seconds: -10 });
    expect(videoShortcut(key("l"))).toEqual({ action: "seek", seconds: 10 });
    expect(videoShortcut(key("ArrowLeft"))).toEqual({ action: "seek", seconds: -5 });
    expect(videoShortcut(key("ArrowRight"))).toEqual({ action: "seek", seconds: 5 });
    expect(videoShortcut(key("f"))).toEqual({ action: "fullscreen" });
    expect(videoShortcut(key("m"))).toEqual({ action: "mute" });
    expect(videoShortcut(key("<", { code: "Comma", shiftKey: true }))).toEqual({ action: "rate", step: -1 });
    expect(videoShortcut(key(">", { code: "Period", shiftKey: true }))).toEqual({ action: "rate", step: 1 });
  });

  it("leaves other keys and modified keys to the dialog and the browser", () => {
    expect(videoShortcut(key("Escape"))).toBeNull();
    expect(videoShortcut(key("ArrowUp"))).toBeNull();
    expect(videoShortcut(key(",", { code: "Comma" }))).toBeNull();
    expect(videoShortcut(key("F", { shiftKey: true }))).toBeNull();
    expect(videoShortcut(key("f", { ctrlKey: true }))).toBeNull();
  });

  it("steps the speed through the listed rates and stops at either end", () => {
    expect(nextVideoPlaybackRate(1, 1)).toBe(1.25);
    expect(nextVideoPlaybackRate(1, -1)).toBe(0.75);
    expect(nextVideoPlaybackRate(1.1, 1)).toBe(1.25);
    expect(nextVideoPlaybackRate(1.1, -1)).toBe(1);
    expect(nextVideoPlaybackRate(2, 1)).toBe(2);
    expect(nextVideoPlaybackRate(0.5, -1)).toBe(0.5);
  });
});

describe("runVideoShortcut", () => {
  it("plays, goes fullscreen, and steps the speed, and a held key does not repeat play and pause", () => {
    const video = {
      paused: true,
      ended: false,
      play: vi.fn(async () => undefined),
      pause: vi.fn(),
      muted: false,
      playbackRate: 1,
    } as unknown as HTMLVideoElement;
    const actions = { duration: 60, toggleFullscreen: vi.fn(), changeRate: vi.fn() };
    runVideoShortcut({ action: "togglePlay" }, false, video, actions);
    expect(video.play).toHaveBeenCalledTimes(1);
    runVideoShortcut({ action: "togglePlay" }, true, video, actions);
    expect(video.play).toHaveBeenCalledTimes(1);
    runVideoShortcut({ action: "fullscreen" }, false, video, actions);
    expect(actions.toggleFullscreen).toHaveBeenCalledTimes(1);
    runVideoShortcut({ action: "rate", step: 1 }, false, video, actions);
    expect(actions.changeRate).toHaveBeenCalledWith(1.25);
  });
});

describe("VIDEO_SHORTCUT_GUIDE", () => {
  it("lists every key with the shortcut the stage maps it to", () => {
    for (const entry of VIDEO_SHORTCUT_GUIDE) {
      for (const pressed of entry.keys) {
        expect(videoShortcut(key(pressed.key, { shiftKey: pressed.shiftKey }))).toEqual(entry.shortcut);
      }
    }
    expect(VIDEO_SHORTCUT_GUIDE.flatMap((entry) => entry.keys.map(videoShortcutKeyLabel))).toEqual([
      "Space",
      "K",
      "J",
      "L",
      "←",
      "→",
      "F",
      "M",
      "Shift + <",
      "Shift + >",
    ]);
  });
});
