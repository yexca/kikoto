import { expect, test, type Page } from "@playwright/test";

import type { RecordAsset, RecordFolder, RecordRoot } from "../../src/lib/api";
import { rolePermissions, runtimeSettingsFixture } from "./fixtures/api";
import {
  mediaFixture,
  mockApplication,
  queuedTrackFixture,
  seedPlayerQueue,
  silentWav,
  work,
} from "./fixtures/player-library";
import { recordFavorites, recordSiblingsResponse, recordTreeResponse } from "./fixtures/records";
import { mockDirectPlayback, mockLocalVideo, openVideo, serveRanges, videoFixture } from "./fixtures/work-video";

const compactBar = (page: Page) => page.locator('[data-player-surface="compact"]');
const fullPlayer = (page: Page) => page.getByRole("region", { name: "Now playing" });
const videoPlayer = (page: Page, name: string) => page.getByRole("dialog", { name: `Video player: ${name}` });
const isPaused = (element: HTMLMediaElement) => element.paused;
const time = (element: HTMLMediaElement) => element.currentTime;

/** Moves the playing video to a moment far from any other position in the test. */
async function playFrom(page: Page, seconds: number) {
  const video = page.locator("video");
  await expect.poll(() => video.evaluate(isPaused)).toBe(false);
  await video.evaluate((element: HTMLVideoElement, to) => {
    element.currentTime = to;
  }, seconds);
  await expect.poll(() => video.evaluate(time)).toBeGreaterThan(seconds);
}

/** Drags a finger from the middle of the picture, as the browser reports a touch it may also pan with. */
async function swipePicture(page: Page, { x = 0, y = 0 }: { x?: number; y?: number }) {
  const box = await page.locator("video").boundingBox();
  if (!box) throw new Error("The video has no layout box.");
  const start = { x: box.x + box.width * 0.3, y: box.y + box.height * 0.3 };
  const session = await page.context().newCDPSession(page);
  const touch = (type: "touchStart" | "touchMove" | "touchEnd", step: number) =>
    session.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: type === "touchEnd" ? [] : [{ x: start.x + x * step, y: start.y + y * step }],
    });
  await touch("touchStart", 0);
  for (let step = 1; step <= 8; step++) await touch("touchMove", step / 8);
  await touch("touchEnd", 1);
  await session.detach();
}

/**
 * Serves a file's sound apart from its picture, and keeps it back until the
 * returned function is called, as a slow conversion does.
 */
async function holdSound(page: Page, file: string) {
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  const serveSound = serveRanges(silentWav(180));
  const isSound = (url: URL, action: string) =>
    url.pathname === `${file}/${action}` && url.searchParams.get("profile") === "audio";
  await page.route(
    (url) => isSound(url, "playback"),
    (route) =>
      route.fulfill({
        json: { delivery: "direct", url: `${file}/stream?profile=audio`, durationSeconds: 180, seekable: true },
      }),
  );
  await page.route(
    (url) => isSound(url, "stream"),
    async (route) => {
      await held;
      await serveSound(route);
    },
  );
  return release;
}

test("a phone swipes a playing video down into the Compact bar, which leads back to it", async ({ page }) => {
  await mockLocalVideo(page, [
    videoFixture(5, "second.avi"),
    mediaFixture(9, "earlier.mp3", `${work.primaryCode}/Extra/earlier.mp3`, "audio"),
  ]);
  await mockDirectPlayback(page);
  await seedPlayerQueue(page, [queuedTrackFixture(8, "earlier.mp3")]);
  await openVideo(page);
  await playFrom(page, 42);
  const audio = page.locator("audio");

  // A short pull springs back, and a sideways one is not a pull.
  await swipePicture(page, { y: 20 });
  await swipePicture(page, { x: 120 });
  await expect(videoPlayer(page, "example")).toBeVisible();
  await expect.poll(() => page.locator("video").evaluate(isPaused)).toBe(false);

  await swipePicture(page, { y: 260 });
  await expect(videoPlayer(page, "example")).toHaveCount(0);
  await expect(page.locator("video")).toHaveCount(0);
  await expect(audio).toHaveJSProperty("paused", false);
  await expect.poll(() => audio.evaluate(time)).toBeGreaterThan(42);
  await expect(compactBar(page)).toContainText("example.avi");

  await compactBar(page).getByText("example.avi").click();
  await expect(videoPlayer(page, "example")).toBeVisible();
  await expect.poll(() => page.locator("video").evaluate(isPaused)).toBe(false);
  await expect.poll(() => page.locator("video").evaluate(time)).toBeGreaterThan(42);
  await expect(audio).toHaveJSProperty("paused", true);
  await expect(page.getByText("1 of 2", { exact: true })).toBeVisible();

  // Closing the video ends it, and brings back what was queued before it shrank.
  await page.getByRole("button", { name: "Close player", exact: true }).click();
  await expect(videoPlayer(page, "example")).toHaveCount(0);
  await expect(compactBar(page)).toContainText("earlier.mp3");
  await expect(audio).toHaveJSProperty("paused", true);
});

test("Play as audio opens the full player, which offers the video where the sound stands", async ({ page }) => {
  await mockLocalVideo(page);
  await mockDirectPlayback(page);
  await openVideo(page);
  await playFrom(page, 42);
  await page.getByRole("button", { name: "Play as audio", exact: true }).click();
  await expect(videoPlayer(page, "example")).toHaveCount(0);
  await expect(fullPlayer(page)).toBeVisible();
  const audio = page.locator("audio");
  await expect(audio).toHaveJSProperty("paused", false);
  await expect(page.locator("video")).toHaveCount(0);

  // Its bar opens the full player again, not the video.
  await page.getByRole("button", { name: "Collapse player", exact: true }).click();
  await compactBar(page).getByText("example.avi").click();
  await expect(fullPlayer(page)).toBeVisible();

  await audio.evaluate((element: HTMLAudioElement) => {
    element.currentTime = 100;
  });
  await expect.poll(() => audio.evaluate(time)).toBeGreaterThan(100);
  await page.getByRole("button", { name: "Watch video", exact: true }).click();
  await expect(videoPlayer(page, "example")).toBeVisible();
  await expect.poll(() => page.locator("video").evaluate(time)).toBeGreaterThan(100);
  await expect(audio).toHaveJSProperty("paused", true);

  // The handle does what the swipe does, and a paused video leaves its sound paused.
  await page.locator("video").evaluate((element: HTMLVideoElement) => element.pause());
  await videoPlayer(page, "example").getByRole("button", { name: "Collapse player", exact: true }).click();
  await expect(videoPlayer(page, "example")).toHaveCount(0);
  await expect(compactBar(page)).toContainText("example.avi");
  await expect(audio).toHaveJSProperty("paused", true);
});

test("a video continues from where its sound was left", async ({ page }) => {
  await mockLocalVideo(page);
  await mockDirectPlayback(page);
  await openVideo(page);
  await playFrom(page, 42);
  await page.getByRole("button", { name: "Play as audio", exact: true }).click();
  const audio = page.locator("audio");
  await expect(audio).toHaveJSProperty("paused", false);
  await expect(page.locator("video")).toHaveCount(0);
  await audio.evaluate((element: HTMLAudioElement) => {
    element.currentTime = 120;
  });
  await expect.poll(() => audio.evaluate(time)).toBeGreaterThan(120);
  await fullPlayer(page).getByRole("button", { name: "Pause", exact: true }).click();
  await expect(audio).toHaveJSProperty("paused", true);

  const reopened = await openVideo(page);
  await expect.poll(() => reopened.evaluate(time)).toBeGreaterThanOrEqual(120);
});

test("the next track ends a shrunk video whose sound has not started", async ({ page }) => {
  await mockLocalVideo(page, [videoFixture(5, "second.avi")]);
  await mockDirectPlayback(page);
  await holdSound(page, "/api/media/1");
  await openVideo(page);
  await playFrom(page, 42);
  await swipePicture(page, { y: 260 });
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.locator("video")).toHaveJSProperty("paused", false);

  await compactBar(page).getByRole("button", { name: "Next", exact: true }).click();
  // Sooner than the video gives up on its own sound, after ten seconds.
  await expect(page.locator("video")).toHaveCount(0, { timeout: 5_000 });
  await expect(compactBar(page)).toContainText("second.avi");
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
});

test("a video opened while another one leaves plays on the screen", async ({ page }) => {
  await mockLocalVideo(page, [videoFixture(5, "second.avi")]);
  await mockDirectPlayback(page);
  await holdSound(page, "/api/media/1");
  await openVideo(page);
  await playFrom(page, 42);
  await swipePicture(page, { y: 260 });
  await expect(page.getByRole("dialog")).toHaveCount(0);

  await page.getByText("second.avi", { exact: true }).click();
  await expect(videoPlayer(page, "second")).toBeVisible();
  await expect(page.locator("video")).toHaveCount(1);
  await expect(page.locator("video")).toHaveJSProperty("paused", false);
  await expect(page.locator("audio")).toHaveJSProperty("paused", true);
});

test("a paused video that shrinks before its sound has loaded keeps its place", async ({ page }) => {
  await mockLocalVideo(page, [videoFixture(5, "second.avi")]);
  await mockDirectPlayback(page);
  const releaseSound = await holdSound(page, "/api/media/5");
  await openVideo(page);
  await playFrom(page, 42);
  await swipePicture(page, { y: 260 });
  await expect(page.locator("video")).toHaveCount(0);

  // The next video's sound starts at its beginning, and the video itself is then watched further.
  await compactBar(page).getByRole("button", { name: "Next", exact: true }).click();
  await compactBar(page).getByText("second.avi").click();
  await expect(videoPlayer(page, "second")).toBeVisible();
  await playFrom(page, 90);
  await page.locator("video").evaluate((element: HTMLVideoElement) => element.pause());
  await swipePicture(page, { y: 260 });
  await expect(page.locator("video")).toHaveCount(0);

  releaseSound();
  const audio = page.locator("audio");
  await expect.poll(() => audio.evaluate(time)).toBeGreaterThanOrEqual(90);
  await expect(audio).toHaveJSProperty("paused", true);
});

const evening: RecordFolder = {
  id: 4,
  name: "Evening",
  relativePath: "Evening",
  depth: 1,
  childCount: 1,
  assetCount: 3,
  artwork: {},
};
const morning: RecordFolder = {
  id: 5,
  parentId: evening.id,
  name: "Morning",
  relativePath: "Evening/Morning",
  depth: 2,
  childCount: 0,
  assetCount: 0,
  artwork: {},
};

const recordVideo = (id: number, name: string): RecordAsset => ({
  id,
  folderId: evening.id,
  name,
  relativePath: `${evening.relativePath}/${name}`,
  kind: "video",
  mimeType: "video/mp4",
  durationSeconds: 180,
  availability: "available",
  streamUrl: `/api/records/assets/${id}/stream`,
});

const recordPhoto: RecordAsset = {
  id: 9,
  folderId: evening.id,
  name: "Harbor.jpg",
  relativePath: `${evening.relativePath}/Harbor.jpg`,
  kind: "image",
  mimeType: "image/jpeg",
  availability: "available",
  streamUrl: "/api/records/assets/9/stream",
};

async function openRecordFolder(page: Page) {
  const videos = [recordVideo(1, "Example clip.mp4"), recordVideo(2, "Second clip.mp4")];
  const serveMedia = serveRanges(silentWav(180));
  const marked = new Set<number>();
  const favorites = () => recordFavorites([], videos, { folders: new Set(), assets: marked });
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: rolePermissions.user,
  });
  await page.route("**/api/runtime-settings", (route) =>
    route.fulfill({ json: { ...runtimeSettingsFixture(), recordLibraryEnabled: true } }),
  );
  await page.route("**/api/records**", async (route) => {
    const url = new URL(route.request().url());
    const root: RecordRoot = {
      id: 1,
      displayName: "Record",
      state: "online",
      lastScannedAt: "2026-01-01T00:00:00Z",
      scanGeneration: 1,
    };
    if (url.pathname === "/api/records") return route.fulfill({ json: { root } });
    if (url.pathname === "/api/records/continue") return route.fulfill({ json: { assets: [] } });
    if (url.pathname === "/api/records/tree") {
      const inside = url.searchParams.get("folderId") === String(morning.id);
      const tree = inside
        ? recordTreeResponse(url, [], [])
        : recordTreeResponse(url, [morning], [...videos, recordPhoto]);
      const trail = inside ? [evening, morning] : [evening];
      return route.fulfill({ json: { ...tree, trail, favorites: favorites() } });
    }
    const [, id, action] = /^\/api\/records\/assets\/(\d+)\/(\w+)$/.exec(url.pathname) ?? [];
    if (action === "playback") {
      return route.fulfill({
        json: { delivery: "direct", url: `/api/records/assets/${id}/stream`, durationSeconds: 180, seekable: true },
      });
    }
    if (action === "siblings") {
      const section = Number(id) === recordPhoto.id ? [recordPhoto] : videos;
      return route.fulfill({ json: recordSiblingsResponse(section, Number(id)) });
    }
    if (action === "stream") return serveMedia(route);
    if (action === "favorite") {
      if ((route.request().postDataJSON() as { favorite: boolean }).favorite) marked.add(Number(id));
      else marked.delete(Number(id));
      return route.fulfill({ json: { folderId: evening.id, favorites: favorites() } });
    }
    if (action === "progress") return route.fulfill({ json: { positionSeconds: 0, completed: false } });
    return route.fulfill({ status: 404, json: { error: "not found" } });
  });
  await page.goto(`/records?folder=${evening.id}`);
}

test("a Record video shrinks into the Compact bar and comes back over another page with its actions", async ({
  page,
}) => {
  await openRecordFolder(page);
  await page.getByRole("button", { name: /Example clip$/ }).click();
  await expect(videoPlayer(page, "Example clip")).toBeVisible();
  await playFrom(page, 42);

  await swipePicture(page, { y: 260 });
  await expect(videoPlayer(page, "Example clip")).toHaveCount(0);
  await expect(page).toHaveURL(new RegExp(`folder=${evening.id}$`));
  const audio = page.locator("audio");
  await expect.poll(() => audio.evaluate(time)).toBeGreaterThan(42);

  await page.getByRole("button", { name: "Library", exact: true }).click();
  await expect(page).not.toHaveURL(/records/);
  await compactBar(page).getByText("Example clip.mp4").click();
  const player = videoPlayer(page, "Example clip");
  await expect(player).toBeVisible();
  await expect.poll(() => page.locator("video").evaluate(time)).toBeGreaterThan(42);
  await expect(audio).toHaveJSProperty("paused", true);

  await player.getByRole("button", { name: "Add favorite", exact: true }).click();
  await expect(player.getByRole("button", { name: "Remove favorite", exact: true })).toBeVisible();
  await player.getByRole("button", { name: "Next video", exact: true }).click();
  await expect(videoPlayer(page, "Second clip")).toBeVisible();

  // The new video shrinks as the first did, in the same queue.
  await expect.poll(() => page.locator("video").evaluate(isPaused)).toBe(false);
  await swipePicture(page, { y: 260 });
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(compactBar(page)).toContainText("Second clip.mp4");
  await expect(audio).toHaveJSProperty("paused", false);
});

test("a shrunk Record video gives way to the next file opened and stays out of the history", async ({ page }) => {
  await openRecordFolder(page);
  await holdSound(page, "/api/records/assets/1");
  const releaseSound = await holdSound(page, "/api/records/assets/2");
  const inFolder = new RegExp(`folder=${evening.id}$`);
  await page.getByRole("button", { name: /Example clip$/ }).click();
  await playFrom(page, 42);
  await swipePicture(page, { y: 260 });
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page).toHaveURL(inFolder);

  // Called back before its sound has started, the same player returns, to the address too.
  await compactBar(page).getByText("Example clip.mp4").click();
  await expect(videoPlayer(page, "Example clip")).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`folder=${evening.id}&play=1$`));
  await expect(page.locator("video")).toHaveJSProperty("paused", false);
  await videoPlayer(page, "Example clip").getByRole("button", { name: "Collapse player", exact: true }).click();
  await expect(page).toHaveURL(inFolder);

  await page.getByRole("button", { name: /Second clip$/ }).click();
  await expect(videoPlayer(page, "Second clip")).toBeVisible();
  await playFrom(page, 42);
  await swipePicture(page, { y: 260 });
  await expect(page.getByRole("dialog")).toHaveCount(0);

  await page.getByRole("button", { name: "Harbor", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`folder=${evening.id}&photo=${recordPhoto.id}$`));
  await expect(page.locator("video")).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(inFolder);
  await expect(page.getByRole("dialog")).toHaveCount(0);

  // Another folder leaves the sound on its way, and Back leads to the folder alone.
  await page.getByRole("button", { name: /Second clip$/ }).click();
  await playFrom(page, 90);
  await swipePicture(page, { y: 260 });
  await page.getByRole("button", { name: /^Morning/ }).click();
  await expect(page).toHaveURL(new RegExp(`folder=${morning.id}$`));
  releaseSound();
  const audio = page.locator("audio");
  await expect.poll(() => audio.evaluate(time)).toBeGreaterThan(90);
  await expect(page.locator("video")).toHaveCount(0);
  await page.goBack();
  await expect(page).toHaveURL(inFolder);
  await expect(page.getByRole("button", { name: /^Morning/ })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(audio).toHaveJSProperty("paused", false);
});
