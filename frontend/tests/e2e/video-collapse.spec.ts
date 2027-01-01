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

const evening: RecordFolder = {
  id: 4,
  name: "Evening",
  relativePath: "Evening",
  depth: 1,
  childCount: 0,
  assetCount: 2,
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
      const tree = recordTreeResponse(url, [], videos);
      return route.fulfill({ json: { ...tree, trail: [evening], favorites: favorites() } });
    }
    const [, id, action] = /^\/api\/records\/assets\/(\d+)\/(\w+)$/.exec(url.pathname) ?? [];
    if (action === "playback") {
      return route.fulfill({
        json: { delivery: "direct", url: `/api/records/assets/${id}/stream`, durationSeconds: 180, seekable: true },
      });
    }
    if (action === "siblings") return route.fulfill({ json: recordSiblingsResponse(videos, Number(id)) });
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
