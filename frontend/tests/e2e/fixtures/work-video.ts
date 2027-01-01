import type { Page, Route } from "@playwright/test";

import type { MediaItem, MediaLyricsChoice, VideoPlaybackInfo } from "../../../src/lib/api";
import { mediaFixture, mockApplication, silentWav, work } from "./player-library";

/** Answers a media stream with the range asked for, which a seek past what has loaded needs. */
export function serveRanges(media: Buffer) {
  return (route: Route) => {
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
}

/** A video whose location carries the lyrics choices the server ranks for it. */
export function videoFixture(id: number, title: string, lyricsChoices?: MediaLyricsChoice[]): MediaItem {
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

export async function mockLocalVideo(page: Page, otherItems: MediaItem[] = [], lyricsChoices?: MediaLyricsChoice[]) {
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
  const serveMedia = serveRanges(silentWav(180));
  await page.route(/\/api\/media\/\d+\/stream/, serveMedia);
  await page.route("**/api/media/1/native-hls.wav", serveMedia);
}

export async function mockDirectPlayback(page: Page) {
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

export const currentTime = (element: HTMLVideoElement) => element.currentTime;

export async function openVideo(page: Page) {
  await page.goto(`/${work.primaryCode}`);
  await page.getByText("example.avi", { exact: true }).click();
  return page.getByLabel("Video preview, duration 3:00", { exact: true });
}
