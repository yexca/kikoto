import { describe, expect, it } from "vitest";

import { videoCompatibilityOptions, videoPlaybackForce } from "@/player/video/videoCompatibility";

const automatic = { mode: "auto" as const, afterFailure: false };

describe("videoCompatibilityOptions", () => {
  it("shows how the automatic choice delivers the video", () => {
    expect(videoCompatibilityOptions(automatic, { delivery: "direct", conversion: "none" })[0]).toMatchObject({
      checked: true,
      hint: "direct",
    });
    expect(videoCompatibilityOptions(automatic, { delivery: "hls", conversion: "remux" })).toMatchObject([
      { key: "auto", hint: "remux" },
      { key: "compatible", checked: false, disabled: false },
      { key: "direct", checked: false, disabled: false },
    ]);
  });

  it("does not offer the mode that would repeat what the automatic choice already plays", () => {
    expect(videoCompatibilityOptions(automatic, { delivery: "hls", conversion: "transcode" })[1]).toMatchObject({
      key: "compatible",
      disabled: true,
    });
    expect(videoCompatibilityOptions(automatic, { delivery: "direct", conversion: "none" })[2]).toMatchObject({
      key: "direct",
      disabled: true,
    });
  });

  it("marks compatibility playback a failure turned on, which the viewer can turn off", () => {
    expect(
      videoCompatibilityOptions(
        { mode: "compatible", afterFailure: true },
        { delivery: "hls", conversion: "transcode" },
      ),
    ).toMatchObject([
      { key: "auto", checked: false, disabled: false, hint: null },
      { key: "compatible", checked: true, disabled: false, hint: "afterFailure" },
      { key: "direct", checked: false, disabled: false },
    ]);
  });

  it("asks playback info for a conversion or the file itself", () => {
    expect([videoPlaybackForce("auto"), videoPlaybackForce("compatible"), videoPlaybackForce("direct")]).toEqual([
      null,
      "transcode",
      "direct",
    ]);
  });
});
