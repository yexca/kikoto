import { expect, test, type Page, type Route } from "@playwright/test";

import type { MediaItem, MediaLyricsChoice, VideoPlaybackInfo } from "../../src/lib/api";
import type { ApiErrorBody } from "./fixtures/api";
import { mediaFixture, mockApplication, silentWav, work } from "./fixtures/player-library";

/** A video whose location carries the lyrics choices the server ranks for it. */
function videoFixture(id: number, title: string, lyricsChoices?: MediaLyricsChoice[]): MediaItem {
  const item = mediaFixture(id, title, `${work.primaryCode}/${title}`, "file");
  return {
    ...item,
    kind: "video",
    durationSeconds: 180,
    hasAudio: true,
    locations: item.locations.map((location) => ({
      ...location,
      durationSeconds: 180,
      streamUrl: `/api/media/${id}/stream`,
      lyricsChoices,
    })),
  };
}

async function mockLocalVideo(page: Page, otherItems: MediaItem[] = [], lyricsChoices?: MediaLyricsChoice[]) {
  await mockApplication(page, undefined, false, 1, 0, [videoFixture(1, "example.avi", lyricsChoices), ...otherItems]);
  // Exercise the native-HLS branch through browser capability APIs. A generated
  // WAV supplies real media timing; this tests recovery, not codec decoding.
  await page.addInitScript(() => {
    for (const name of ["MediaSource", "ManagedMediaSource", "WebKitMediaSource"]) {
      Object.defineProperty(window, name, { configurable: true, value: undefined });
    }
    const canPlayType = HTMLMediaElement.prototype.canPlayType;
    HTMLMediaElement.prototype.canPlayType = function (type) {
      return type === "application/vnd.apple.mpegurl" ? "probably" : canPlayType.call(this, type);
    };
  });
  const media = silentWav(180);
  const serveMedia = (route: Route) => {
    const range = /^bytes=(\d+)-(\d*)$/.exec(route.request().headers().range ?? "");
    const start = range ? Number(range[1]) : 0;
    const end = range?.[2] ? Math.min(Number(range[2]), media.length - 1) : media.length - 1;
    return route.fulfill({
      status: range ? 206 : 200,
      contentType: "audio/wav",
      headers: {
        "Accept-Ranges": "bytes",
        ...(range ? { "Content-Range": `bytes ${start}-${end}/${media.length}` } : {}),
      },
      body: media.subarray(start, end + 1),
    });
  };
  await page.route(/\/api\/media\/\d+\/stream/, serveMedia);
  await page.route("**/api/media/1/native-hls.wav", serveMedia);
}

async function mockDirectPlayback(page: Page) {
  await page.route(/\/api\/media\/\d+\/playback/, (route) => {
    const id = /\/api\/media\/(\d+)\//.exec(route.request().url())?.[1];
    return route.fulfill({
      json: {
        delivery: "direct",
        url: `/api/media/${id}/stream`,
        durationSeconds: 180,
        seekable: true,
      } satisfies VideoPlaybackInfo,
    });
  });
}

const currentTime = (element: HTMLVideoElement) => element.currentTime;

async function openVideo(page: Page) {
  await page.goto(`/${work.primaryCode}`);
  await page.getByText("example.avi", { exact: true }).click();
  return page.getByLabel("Video preview, duration 3:00", { exact: true });
}

async function closePlayer(page: Page) {
  await page.getByRole("button", { name: "Close player", exact: true }).click();
}

/** Opens one of the choices in the player's Settings, by the row that names it. */
async function openSetting(page: Page, name: string) {
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("menu", { name: "Settings", exact: true }).getByRole("menuitem", { name }).click();
  return page.getByRole("menu", { name, exact: true });
}

/** Opens the video, which starts playing, and holds it paused at the start so positions are exact. */
async function openPausedVideo(page: Page) {
  const video = await openVideo(page);
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.readyState)).toBeGreaterThan(0);
  await video.evaluate((element: HTMLVideoElement) => {
    element.pause();
    element.currentTime = 0;
  });
  await expect
    .poll(() => video.evaluate((element: HTMLVideoElement) => element.paused && element.currentTime === 0))
    .toBe(true);
  return video;
}

test("a folder that opens on a video offers Play folder, which plays its tracks from the video", async ({ page }) => {
  await mockLocalVideo(page, [mediaFixture(2, "track.mp3", `${work.primaryCode}/track.mp3`, "audio")]);
  await page.goto(`/${work.primaryCode}`);

  // Opening the video itself shows the viewer, so the folder has its own way to play in order.
  await page.getByRole("button", { name: "Play folder", exact: true }).click();
  await expect(page.getByTestId("directory-file-row").filter({ hasText: "example.avi" })).toHaveAttribute(
    "aria-current",
    "true",
  );
  await expect(page.getByLabel("Video preview, duration 3:00", { exact: true })).toHaveCount(0);
});

test("local video fallback and native HLS retry retain position and playback intent", async ({ page }) => {
  await mockLocalVideo(page);
  const requests: boolean[] = [];
  await page.route("**/api/media/1/playback*", (route) => {
    const transcode = new URL(route.request().url()).searchParams.get("forceTranscode") === "1";
    requests.push(transcode);
    return route.fulfill({
      json: {
        delivery: transcode ? "hls" : "direct",
        url: transcode ? "/api/media/1/native-hls.wav" : "/api/media/1/stream",
        durationSeconds: 180,
        seekable: true,
      } satisfies VideoPlaybackInfo,
    });
  });
  const video = await openVideo(page);
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.readyState)).toBeGreaterThan(0);
  await video.evaluate(async (element: HTMLVideoElement) => {
    element.currentTime = 42;
    await element.play();
  });
  await expect
    .poll(() => video.evaluate((element: HTMLVideoElement) => element.currentTime))
    .toBeGreaterThanOrEqual(42);
  await video.evaluate((element: HTMLVideoElement) => element.dispatchEvent(new Event("error")));
  await expect.poll(() => [...new Set(requests)]).toEqual([false, true]);
  await expect
    .poll(() =>
      video.evaluate((element: HTMLVideoElement) => ({
        source: element.currentSrc.split("/").at(-1),
        paused: element.paused,
        positionRestored: element.currentTime >= 42,
        error: element.error?.message ?? null,
      })),
    )
    .toEqual({ source: "native-hls.wav", paused: false, positionRestored: true, error: null });

  await video.evaluate((element: HTMLVideoElement) => element.pause());
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(true);
  await video.evaluate((element: HTMLVideoElement) => {
    element.currentTime = 84;
    element.dispatchEvent(new Event("error"));
  });
  await expect(page.getByRole("alert")).toContainText("This video could not be played.");
  const beforeRetry = requests.length;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect.poll(() => requests.length).toBeGreaterThan(beforeRetry);
  expect(requests.at(-1)).toBe(true);
  await expect
    .poll(() =>
      video.evaluate(
        (element: HTMLVideoElement) => element.readyState > 0 && element.paused && element.currentTime === 84,
      ),
    )
    .toBe(true);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("busy local video preparation stops automatic retries and keeps manual recovery available", async ({ page }) => {
  await mockLocalVideo(page);
  let requests = 0;
  let busy = true;
  await page.route("**/api/media/1/playback*", (route) => {
    requests++;
    return route.fulfill(
      busy
        ? { status: 503, json: { error: "Busy", code: "media_probe_busy", retryable: true } satisfies ApiErrorBody }
        : {
            json: {
              delivery: "direct",
              url: "/api/media/1/stream",
              durationSeconds: 180,
              seekable: true,
            } satisfies VideoPlaybackInfo,
          },
    );
  });
  const video = await openVideo(page);
  await expect(page.getByRole("alert")).toContainText("Video playback is temporarily busy.");
  // Development StrictMode may cancel one additional initial request.
  expect(requests).toBeGreaterThanOrEqual(3);
  expect(requests).toBeLessThanOrEqual(4);
  const beforeRetry = requests;
  busy = false;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.readyState)).toBeGreaterThan(0);
  expect(requests).toBe(beforeRetry + 1);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("a reopened video continues where it stopped, until Start over forgets the position", async ({ page }) => {
  await mockLocalVideo(page);
  await mockDirectPlayback(page);
  const startOver = page.getByRole("button", { name: "Start over", exact: true });

  let video = await openVideo(page);
  await expect(video).toHaveJSProperty("paused", false);
  await expect(startOver).toHaveCount(0);
  await video.evaluate((element: HTMLVideoElement) => {
    element.pause();
    element.currentTime = 42;
  });
  await expect.poll(() => video.evaluate(currentTime)).toBe(42);
  await closePlayer(page);

  video = await openVideo(page);
  await expect(page.getByRole("group", { name: "Continued from 0:42", exact: true })).toBeVisible();
  await expect.poll(() => video.evaluate(currentTime)).toBeGreaterThanOrEqual(42);
  await expect(video).toHaveJSProperty("paused", false);
  await startOver.click();
  await expect(startOver).toHaveCount(0);
  await expect.poll(() => video.evaluate(currentTime)).toBeLessThan(10);
  await closePlayer(page);

  video = await openVideo(page);
  await expect.poll(() => video.evaluate(currentTime)).toBeGreaterThan(0);
  expect(await video.evaluate(currentTime)).toBeLessThan(10);
  await expect(startOver).toHaveCount(0);
});

test("video stage shortcuts control the video, and the controls step through the folder's videos", async ({ page }) => {
  await mockLocalVideo(page, [videoFixture(5, "second.avi")]);
  await mockDirectPlayback(page);
  const video = await openPausedVideo(page);
  await expect(page.getByText("1 of 2", { exact: true })).toBeVisible();
  await page.getByRole("group", { name: "Video player", exact: true }).focus();

  await page.keyboard.press("ArrowRight");
  await expect.poll(() => video.evaluate(currentTime)).toBe(5);
  await page.keyboard.press("l");
  await expect.poll(() => video.evaluate(currentTime)).toBe(15);
  await page.keyboard.press("j");
  await page.keyboard.press("ArrowLeft");
  await expect.poll(() => video.evaluate(currentTime)).toBe(0);
  await expect(page.getByRole("heading", { name: "example", exact: true })).toBeVisible();

  await page.keyboard.press("k");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(false);
  await page.keyboard.press("Space");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(true);
  await page.keyboard.press("m");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.muted)).toBe(true);
  await page.keyboard.press("Shift+Period");
  await page.keyboard.press("Shift+Period");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.playbackRate)).toBe(1.5);
  await expect(page.getByRole("status").filter({ hasText: "Speed 1.5×" })).toBeVisible();
  await page.keyboard.press("Shift+Comma");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.playbackRate)).toBe(1.25);

  // A clicked control gives up Space: the video plays instead of the button pressing again.
  const forward = page.getByRole("button", { name: /^Forward \d+ seconds$/ });
  await forward.click();
  await page.keyboard.press("Space");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(false);
  await expect(forward).not.toBeFocused();
  await page.keyboard.press("k");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(true);

  // The arrow keys seek, so buttons beside Play step through the folder's videos.
  await expect(page.getByRole("button", { name: "Previous video", exact: true })).toBeDisabled();
  await page.getByRole("button", { name: "Next video", exact: true }).click();
  await expect(page.getByRole("heading", { name: "second", exact: true })).toBeVisible();
  await expect(page.getByText("2 of 2", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Next video", exact: true })).toBeDisabled();
});

test("a phone held upright lists the folder's videos under the picture, and turning it keeps the video", async ({
  page,
}) => {
  await mockLocalVideo(page, [videoFixture(5, "second.avi")]);
  await mockDirectPlayback(page);
  const video = await openPausedVideo(page);
  const list = page.getByRole("list", { name: "Videos in this folder", exact: true });
  const picture = await video.boundingBox();
  const title = await page.getByRole("heading", { name: "example", exact: true }).boundingBox();
  const rows = await list.boundingBox();
  if (!picture || !title || !rows) throw new Error("The player has no layout.");
  expect(picture.y + picture.height).toBeLessThanOrEqual(title.y);
  expect(title.y + title.height).toBeLessThanOrEqual(rows.y);

  await list.getByRole("button", { name: "second" }).click();
  await expect(page.getByRole("heading", { name: "second", exact: true })).toBeVisible();
  await expect(list.getByRole("button", { name: "second" })).toHaveAttribute("aria-current", "true");
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.readyState)).toBeGreaterThan(0);
  await video.evaluate((element: HTMLVideoElement) => {
    element.pause();
    element.currentTime = 42;
  });
  await expect.poll(() => video.evaluate(currentTime)).toBe(42);

  // Turned, the picture takes the whole player and the list waits behind a button, with the video where it was.
  await page.setViewportSize({ width: 839, height: 412 });
  await expect(list).toHaveCount(0);
  await expect.poll(() => video.boundingBox().then((box) => box?.y)).toBe(0);
  expect(await video.evaluate(currentTime)).toBe(42);
  await page.getByRole("button", { name: "Videos in this folder", exact: true }).click();
  await list.getByRole("button", { name: "example" }).click();
  await expect(page.getByRole("heading", { name: "example", exact: true })).toBeVisible();
});

test("a work video hands its sound to the global player from the moment it reached", async ({ page }) => {
  await mockLocalVideo(page);
  await mockDirectPlayback(page);
  const video = await openPausedVideo(page);
  await video.evaluate((element: HTMLVideoElement) => {
    element.currentTime = 42;
  });
  await expect.poll(() => video.evaluate(currentTime)).toBe(42);

  await page.getByRole("button", { name: "Play as audio", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Video player: example" })).toHaveCount(0);
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await expect
    .poll(() => page.locator("audio").evaluate((element: HTMLAudioElement) => element.currentTime))
    .toBeGreaterThan(42);
});

test("same-name WebVTT and SRT files load as subtitle tracks", async ({ page }) => {
  // The server converts each sidecar to WebVTT.
  const subtitles: Record<number, string> = {
    2: "WEBVTT\n\n00:00:01.000 --> 00:00:03.500\nSynthetic SRT line\n",
    3: "WEBVTT\n\n00:00:02.000 --> 00:00:04.000\nSynthetic WebVTT line\n",
  };
  await mockLocalVideo(
    page,
    [
      mediaFixture(2, "example.srt", `${work.primaryCode}/example.srt`, "text"),
      mediaFixture(3, "example.avi.vtt", `${work.primaryCode}/example.avi.vtt`, "text"),
      mediaFixture(4, "other.srt", `${work.primaryCode}/other.srt`, "text"),
    ],
    [
      { lyricsMediaItemId: 3, locationId: 3, reason: "exact_sidecar" },
      { lyricsMediaItemId: 2, locationId: 2, reason: "same_stem" },
    ],
  );
  await mockDirectPlayback(page);
  const textRequests: number[] = [];
  await page.route(/\/api\/media\/\d+\/text\?format=webvtt$/, (route) => {
    const id = Number(/\/api\/media\/(\d+)\/text/.exec(route.request().url())?.[1]);
    textRequests.push(id);
    return route.fulfill({ contentType: "text/vtt", body: subtitles[id] ?? "WEBVTT\n" });
  });
  const video = await openVideo(page);
  await expect
    .poll(() =>
      video.evaluate((element: HTMLVideoElement) =>
        Array.from(element.textTracks).map((track) => ({ label: track.label, mode: track.mode })),
      ),
    )
    .toEqual([
      { label: "example.avi.vtt", mode: "showing" },
      { label: "example.srt", mode: "disabled" },
    ]);
  // Development StrictMode may load the files twice; the unrelated other.srt is never read.
  expect([...new Set(textRequests)].sort()).toEqual([2, 3]);

  await video.evaluate((element: HTMLVideoElement) => {
    element.textTracks[1].mode = "hidden";
  });
  await expect
    .poll(() =>
      video.evaluate((element: HTMLVideoElement) => {
        const cue = element.textTracks[1].cues?.[0] as VTTCue | undefined;
        return cue ? { text: cue.text, start: cue.startTime, end: cue.endTime } : null;
      }),
    )
    .toEqual({ text: "Synthetic SRT line", start: 1, end: 3.5 });
});

test("choosing another audio track keeps the position and the paused or playing state", async ({ page }) => {
  await mockLocalVideo(page);
  const requested: (string | null)[] = [];
  await page.route("**/api/media/1/playback*", (route) => {
    const audioStream = new URL(route.request().url()).searchParams.get("audioStream");
    requested.push(audioStream);
    return route.fulfill({
      json: {
        delivery: audioStream === "2" ? "hls" : "direct",
        url: audioStream === "2" ? "/api/media/1/native-hls.wav" : "/api/media/1/stream",
        durationSeconds: 180,
        seekable: true,
        audioTracks: [
          { streamIndex: 1, codec: "aac", channels: 2, language: "jpn", default: true },
          { streamIndex: 2, codec: "ac3", channels: 6, title: "Commentary", default: false },
        ],
        audioStream: audioStream === "2" ? 2 : 1,
      } satisfies VideoPlaybackInfo,
    });
  });
  const video = await openPausedVideo(page);
  const settings = page.getByRole("button", { name: "Settings", exact: true });
  const expectTrack = async (name: string) => {
    await settings.click();
    await expect(page.getByRole("menuitem", { name: `Audio track ${name}`, exact: true })).toBeVisible();
    await page.keyboard.press("Escape");
  };
  const chooseTrack = async (name: string) => {
    const menu = await openSetting(page, "Audio track");
    await expect(menu.getByRole("menuitemradio")).toHaveText([
      "Track 1 · Japanese · Stereo",
      "Track 2 · Commentary · 5.1",
    ]);
    await menu.getByRole("menuitemradio", { name, exact: true }).click();
  };
  await expectTrack("Track 1 · Japanese · Stereo");
  await video.evaluate((element: HTMLVideoElement) => {
    element.currentTime = 42;
  });
  await expect.poll(() => video.evaluate(currentTime)).toBe(42);

  await chooseTrack("Track 2 · Commentary · 5.1");
  await expect.poll(() => requested.at(-1)).toBe("2");
  await expect
    .poll(() =>
      video.evaluate((element: HTMLVideoElement) => ({
        source: element.currentSrc.split("/").at(-1),
        paused: element.paused,
        position: element.currentTime,
      })),
    )
    .toEqual({ source: "native-hls.wav", paused: true, position: 42 });
  await expectTrack("Track 2 · Commentary · 5.1");

  await video.evaluate(async (element: HTMLVideoElement) => {
    element.currentTime = 84;
    await element.play();
  });
  await chooseTrack("Track 1 · Japanese · Stereo");
  await expect.poll(() => requested.at(-1)).toBe("1");
  await expect
    .poll(() =>
      video.evaluate((element: HTMLVideoElement) => ({
        source: element.currentSrc.split("/").at(-1),
        paused: element.paused,
        positionRestored: element.currentTime >= 84,
      })),
    )
    .toEqual({ source: "stream", paused: false, positionRestored: true });

  // The choice lasts while the page does: reopening the video asks for the same track.
  await closePlayer(page);
  const before = requested.length;
  await page.getByText("example.avi", { exact: true }).click();
  await expect.poll(() => requested.length).toBeGreaterThan(before);
  expect(new Set(requested.slice(before))).toEqual(new Set(["1"]));
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expectTrack("Track 1 · Japanese · Stereo");
});

test("ASS files and embedded subtitle streams load as subtitle tracks", async ({ page }) => {
  // The server keeps the timing and text of ASS dialogue as WebVTT.
  const ass = "WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nSynthetic\nASS line\n";
  await mockLocalVideo(
    page,
    [mediaFixture(2, "example.ass", `${work.primaryCode}/example.ass`, "text")],
    [{ lyricsMediaItemId: 2, locationId: 2, reason: "same_stem" }],
  );
  await page.route(/\/api\/media\/\d+\/text\?format=webvtt$/, (route) =>
    route.fulfill({ contentType: "text/vtt", body: ass }),
  );
  await page.route("**/api/media/1/playback*", (route) =>
    route.fulfill({
      json: {
        delivery: "direct",
        url: "/api/media/1/stream",
        durationSeconds: 180,
        seekable: true,
        subtitles: [
          {
            stream: 2,
            codec: "ass",
            language: "jpn",
            title: "Dialogue",
            default: true,
            forced: false,
            url: "/api/media/1/subtitles/2.vtt?v=synthetic",
          },
          {
            stream: 3,
            codec: "subrip",
            language: "eng",
            default: false,
            forced: false,
            url: "/api/media/1/subtitles/3.vtt?v=synthetic",
          },
        ],
      } satisfies VideoPlaybackInfo,
    }),
  );
  const streamRequests: number[] = [];
  await page.route(/\/api\/media\/1\/subtitles\/\d+\.vtt/, (route) => {
    const stream = Number(/subtitles\/(\d+)\.vtt/.exec(route.request().url())?.[1]);
    streamRequests.push(stream);
    return route.fulfill({
      contentType: "text/vtt",
      body: `WEBVTT\n\n00:00:0${stream}.000 --> 00:00:05.000\nSynthetic stream ${stream}\n`,
    });
  });
  const video = await openVideo(page);
  const tracks = () =>
    video.evaluate((element: HTMLVideoElement) =>
      Array.from(element.textTracks).map((track) => ({
        label: track.label,
        language: track.language,
        mode: track.mode,
        cue: (track.cues?.[0] as VTTCue | undefined)?.text ?? null,
      })),
    );
  // The default stream shows; the other stream is not extracted until it is selected.
  await expect.poll(tracks).toEqual([
    { label: "example.ass", language: "", mode: "disabled", cue: null },
    { label: "Japanese · Dialogue", language: "ja", mode: "showing", cue: "Synthetic stream 2" },
    { label: "English", language: "en", mode: "disabled", cue: null },
  ]);
  expect([...new Set(streamRequests)]).toEqual([2]);

  await video.evaluate((element: HTMLVideoElement) => {
    element.textTracks[0].mode = "hidden";
    element.textTracks[2].mode = "hidden";
  });
  await expect
    .poll(async () => (await tracks()).map((track) => track.cue))
    .toEqual(["Synthetic\nASS line", "Synthetic stream 2", "Synthetic stream 3"]);
  expect([...new Set(streamRequests)].sort()).toEqual([2, 3]);
});

async function storeSeekSteps(page: Page, backward: number, forward: number) {
  await page.addInitScript(
    ({ seekBackwardSeconds, seekForwardSeconds }) => {
      const key = `kikoto:player-seek-preferences:v1:${encodeURIComponent(window.location.origin)}:anonymous`;
      localStorage.setItem(key, JSON.stringify({ seekBackwardSeconds, seekForwardSeconds }));
    },
    { seekBackwardSeconds: backward, seekForwardSeconds: forward },
  );
}

test("the on-screen back and forward buttons seek by the playback settings", async ({ page }) => {
  await mockLocalVideo(page);
  await mockDirectPlayback(page);
  await storeSeekSteps(page, 7, 20);
  const video = await openPausedVideo(page);

  await page.getByRole("button", { name: "Forward 20 seconds", exact: true }).click();
  await expect.poll(() => video.evaluate(currentTime)).toBe(20);
  await page.getByRole("button", { name: "Back 7 seconds", exact: true }).click();
  await expect.poll(() => video.evaluate(currentTime)).toBe(13);

  await page.getByRole("button", { name: "Play", exact: true }).click();
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(false);
  await page.getByRole("button", { name: "Pause", exact: true }).click();
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(true);
  await page.getByRole("button", { name: "Mute", exact: true }).click();
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.muted)).toBe(true);
  await expect(page.getByRole("button", { name: "Unmute", exact: true })).toBeVisible();
});

test("double taps on either side of the video seek and add up", async ({ page }) => {
  await mockLocalVideo(page);
  await mockDirectPlayback(page);
  const video = await openPausedVideo(page);
  await video.evaluate((element: HTMLVideoElement) => {
    element.currentTime = 100;
  });
  await expect.poll(() => video.evaluate(currentTime)).toBe(100);
  const box = await video.boundingBox();
  if (!box) throw new Error("The video has no layout box.");
  const y = box.y + box.height * 0.25;
  const right = box.x + box.width * 0.9;
  const left = box.x + box.width * 0.1;

  await page.touchscreen.tap(right, y);
  await page.touchscreen.tap(right, y);
  await page.touchscreen.tap(right, y);
  await expect.poll(() => video.evaluate(currentTime)).toBe(160);
  const forwardHint = page.getByRole("status").filter({ hasText: "+60 seconds" });
  await expect(forwardHint).toBeVisible();

  await expect(forwardHint).toHaveCount(0);
  await page.touchscreen.tap(left, y);
  await page.touchscreen.tap(left, y);
  await expect.poll(() => video.evaluate(currentTime)).toBe(150);
  await expect(page.getByRole("status").filter({ hasText: "−10 seconds" })).toBeVisible();
});

test("Settings sets the playback rate and shows the speed notice", async ({ page }) => {
  await mockLocalVideo(page);
  await mockDirectPlayback(page);
  const video = await openVideo(page);
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.readyState)).toBeGreaterThan(0);

  const menu = await openSetting(page, "Playback speed");
  await expect(menu.getByRole("menuitemradio", { name: "1×", exact: true })).toHaveAttribute("aria-checked", "true");
  await menu.getByRole("menuitemradio", { name: "1.5×", exact: true }).click();
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.playbackRate)).toBe(1.5);
  await expect(page.getByRole("status").filter({ hasText: "Speed 1.5×" })).toBeVisible();
  await expect(menu).toHaveCount(0);
});

test("the subtitle menu shows one track and extracts an embedded stream only once chosen", async ({ page }) => {
  await mockLocalVideo(
    page,
    [mediaFixture(2, "example.srt", `${work.primaryCode}/example.srt`, "text")],
    [{ lyricsMediaItemId: 2, locationId: 2, reason: "same_stem" }],
  );
  await page.route(/\/api\/media\/\d+\/text\?format=webvtt$/, (route) =>
    route.fulfill({ contentType: "text/vtt", body: "WEBVTT\n\n00:00:01.000 --> 00:00:03.500\nSynthetic SRT line\n" }),
  );
  await page.route("**/api/media/1/playback*", (route) =>
    route.fulfill({
      json: {
        delivery: "direct",
        url: "/api/media/1/stream",
        durationSeconds: 180,
        seekable: true,
        subtitles: [
          {
            stream: 3,
            codec: "subrip",
            language: "eng",
            default: false,
            forced: false,
            url: "/api/media/1/subtitles/3.vtt?v=synthetic",
          },
        ],
      } satisfies VideoPlaybackInfo,
    }),
  );
  const streamRequests: number[] = [];
  await page.route(/\/api\/media\/1\/subtitles\/\d+\.vtt/, (route) => {
    streamRequests.push(Number(/subtitles\/(\d+)\.vtt/.exec(route.request().url())?.[1]));
    return route.fulfill({
      contentType: "text/vtt",
      body: "WEBVTT\n\n00:00:01.000 --> 00:00:05.000\nSynthetic stream\n",
    });
  });
  const video = await openVideo(page);
  const modes = () =>
    video.evaluate((element: HTMLVideoElement) =>
      Array.from(element.textTracks).map((track) => `${track.label}:${track.mode}`),
    );
  await expect.poll(modes).toEqual(["example.srt:showing", "English:disabled"]);

  const subtitlesButton = page.getByRole("button", { name: "Subtitles", exact: true });
  const menu = page.getByRole("menu", { name: "Subtitles", exact: true });
  const choose = async (name: string) => {
    await subtitlesButton.click();
    await menu.getByRole("menuitemradio", { name, exact: true }).click();
  };
  await subtitlesButton.click();
  await expect(menu.getByRole("menuitemradio")).toHaveText(["Off", "example.srt", "English"]);
  await expect(menu.getByRole("menuitemradio", { name: "example.srt", exact: true })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
  await expect(subtitlesButton).toBeFocused();
  expect(streamRequests).toEqual([]);

  await choose("English");
  await expect.poll(modes).toEqual(["example.srt:disabled", "English:showing"]);
  await expect.poll(() => [...new Set(streamRequests)]).toEqual([3]);
  await expect
    .poll(() => video.evaluate((element: HTMLVideoElement) => element.textTracks[1].cues?.length ?? 0))
    .toBe(1);

  await choose("Off");
  await expect.poll(modes).toEqual(["example.srt:disabled", "English:disabled"]);
});

test("fullscreen holds the player with its menus, and stays from one video to the next @desktop", async ({ page }) => {
  await mockLocalVideo(page, [videoFixture(5, "second.avi")]);
  await mockDirectPlayback(page);
  const video = await openPausedVideo(page);
  const fullscreenLabel = () => page.evaluate(() => document.fullscreenElement?.getAttribute("aria-label") ?? null);

  await page.getByRole("button", { name: "Full screen", exact: true }).click();
  await expect.poll(fullscreenLabel).toBe("Video player");
  const menu = await openSetting(page, "Playback speed");
  await expect(menu).toBeVisible();
  expect(await menu.evaluate((element) => document.fullscreenElement?.contains(element) ?? false)).toBe(true);
  await menu.getByRole("menuitemradio", { name: "2×", exact: true }).click();
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.playbackRate)).toBe(2);

  await page.getByRole("button", { name: "Exit full screen", exact: true }).click();
  await expect.poll(fullscreenLabel).toBeNull();

  // A mouse click on the picture, away from the controls, plays and pauses; a double click toggles fullscreen.
  const box = await video.boundingBox();
  if (!box) throw new Error("The video has no layout box.");
  const x = box.x + box.width * 0.15;
  const y = box.y + box.height * 0.25;
  await page.mouse.click(x, y);
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(false);
  await page.mouse.click(x, y);
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.paused)).toBe(true);
  await page.mouse.dblclick(x, y);
  await expect.poll(fullscreenLabel).toBe("Video player");
  // The fullscreen layout settles when the browser reports the change, which the controls then show.
  await expect(page.getByRole("button", { name: "Exit full screen", exact: true })).toHaveCount(1);

  await page.getByRole("button", { name: "Next video", exact: true }).click();
  await expect(page.getByRole("heading", { name: "second", exact: true })).toBeVisible();
  expect(await fullscreenLabel()).toBe("Video player");
  await expect(page.getByRole("button", { name: "Exit full screen", exact: true })).toBeVisible();
  // The shortcuts work in the next video without a click on it.
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.readyState)).toBeGreaterThan(0);
  await page.keyboard.press("f");
  await expect.poll(fullscreenLabel).toBeNull();
});
