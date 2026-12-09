import { describe, expect, it } from "vitest";

import { videoCompatibilityOptions } from "@/player/video/videoCompatibility";

const automatic = { forced: false, afterFailure: false };

describe("videoCompatibilityOptions", () => {
  it("shows how the automatic choice delivers the video", () => {
    expect(videoCompatibilityOptions(automatic, { delivery: "direct", conversion: "none" })[0]).toMatchObject({
      checked: true,
      hint: "direct",
    });
    expect(videoCompatibilityOptions(automatic, { delivery: "hls", conversion: "remux" })).toMatchObject([
      { key: "auto", hint: "remux" },
      { key: "compatible", checked: false, disabled: false },
    ]);
  });

  it("does not offer compatibility playback while the automatic choice already converts", () => {
    expect(videoCompatibilityOptions(automatic, { delivery: "hls", conversion: "transcode" })[1]).toMatchObject({
      key: "compatible",
      disabled: true,
    });
  });

  it("marks compatibility playback a failure turned on, which the viewer can turn off", () => {
    expect(
      videoCompatibilityOptions({ forced: true, afterFailure: true }, { delivery: "hls", conversion: "transcode" }),
    ).toMatchObject([
      { key: "auto", checked: false, disabled: false, hint: null },
      { key: "compatible", checked: true, disabled: false, hint: "afterFailure" },
    ]);
  });
});
