import { expect, test, type Page, type Route } from "@playwright/test";

import type { RecordAsset, RecordFolder, RecordProgress, RecordRoot, VideoPlaybackInfo } from "../../src/lib/api";
import { rolePermissions, runtimeSettingsFixture } from "./fixtures/api";
import { mockApplication, silentWav } from "./fixtures/player-library";
import { recordFavorites, recordSiblingsResponse, recordTreeResponse } from "./fixtures/records";

const savedProgress: RecordProgress = { positionSeconds: 60, durationSeconds: 180, completed: false };

const clip: RecordAsset = {
  id: 1,
  folderId: 0,
  name: "Example clip.mp4",
  relativePath: "Example clip.mp4",
  kind: "video",
  mimeType: "video/mp4",
  durationSeconds: 180,
  availability: "available",
  streamUrl: "/api/records/assets/1/stream",
  downloadUrl: "/api/records/assets/1/download",
  progress: savedProgress,
};

const episode: RecordAsset = {
  id: 2,
  folderId: 0,
  name: "Episode 1.wav",
  relativePath: "Episode 1.wav",
  kind: "audio",
  mimeType: "audio/wav",
  durationSeconds: 180,
  availability: "available",
  streamUrl: "/api/records/assets/2/stream",
  // The file embeds cover art.
  thumbnailUrl: "/api/records/assets/2/thumbnail?v=1",
  progress: { positionSeconds: 30, durationSeconds: 180, completed: false },
};

// A 1×1 PNG.
const coverImage = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64",
);

async function mockRecordLibrary(
  page: Page,
  assets: readonly RecordAsset[] = [clip, episode],
  pageSize?: number,
  folders: readonly RecordFolder[] = [],
  favoriteAssets: readonly number[] = [],
) {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    // A listener who cannot manage the library still saves where they stopped.
    permissions: rolePermissions.user,
  });
  await page.route("**/api/runtime-settings", (route) =>
    route.fulfill({ json: { ...runtimeSettingsFixture(), recordLibraryEnabled: true } }),
  );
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
  const playbackRequests: URL[] = [];
  const savedPositions: RecordProgress[] = [];
  const savedAudioPositions: RecordProgress[] = [];
  const marked = { folders: new Set<number>(), assets: new Set<number>(favoriteAssets) };
  await page.route("**/api/records**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    if (path === "/api/records") {
      const root: RecordRoot = {
        id: 1,
        displayName: "Record",
        state: "online",
        lastScannedAt: "2026-01-01T00:00:00Z",
        scanGeneration: 1,
      };
      return route.fulfill({ json: { root } });
    }
    if (path === "/api/records/tree") {
      const tree = recordTreeResponse(url, folders, assets, pageSize);
      const favorites = recordFavorites(folders, assets, marked);
      return route.fulfill({ json: url.searchParams.has("section") ? tree : { ...tree, favorites } });
    }
    const favorite = /^\/api\/records\/(assets|folders)\/(\d+)\/favorite$/.exec(path);
    if (favorite) {
      const ids = marked[favorite[1] as "assets" | "folders"];
      if ((route.request().postDataJSON() as { favorite: boolean }).favorite) ids.add(Number(favorite[2]));
      else ids.delete(Number(favorite[2]));
      return route.fulfill({ json: { folderId: 0, favorites: recordFavorites(folders, assets, marked) } });
    }
    const siblings = /^\/api\/records\/assets\/(\d+)\/siblings$/.exec(path);
    if (siblings) return route.fulfill({ json: recordSiblingsResponse(assets, Number(siblings[1])) });
    if (path === "/api/records/continue") return route.fulfill({ json: { assets: [] } });
    if (path === "/api/records/assets/1/playback") {
      playbackRequests.push(url);
      // The original file fails in the browser as video; the conversion plays,
      // and its sound plays as it is in the audio player.
      const converted = url.searchParams.get("forceTranscode") === "1" || url.searchParams.get("profile") === "audio";
      return route.fulfill({
        json: {
          delivery: "direct",
          url: converted ? "/api/records/assets/1/stream" : "/api/records/assets/1/unplayable",
          durationSeconds: 180,
          seekable: true,
        } satisfies VideoPlaybackInfo,
      });
    }
    if (path === "/api/records/assets/1/unplayable") return route.fulfill({ status: 415, body: "" });
    if (/^\/api\/records\/assets\/\d+\/stream$/.test(path)) return serveMedia(route);
    if (path === "/api/records/assets/2/thumbnail") {
      return route.fulfill({ contentType: "image/png", body: coverImage });
    }
    const progress = /^\/api\/records\/assets\/(\d+)\/progress$/.exec(path);
    if (progress) {
      if (route.request().method() === "PUT") {
        const saved = progress[1] === "1" ? savedPositions : savedAudioPositions;
        saved.push(route.request().postDataJSON() as RecordProgress);
        return route.fulfill({ status: 204, body: "" });
      }
      return route.fulfill({ json: progress[1] === "1" ? savedProgress : episode.progress });
    }
    return route.fulfill({ status: 404, json: { error: "not found" } });
  });
  return { playbackRequests, savedPositions, savedAudioPositions };
}

const audioTime = (page: Page) => page.locator("audio").evaluate((audio: HTMLAudioElement) => audio.currentTime);

test("a Record audio file plays in the global player from where it was left, with its cover, and saves its position @desktop", async ({
  page,
}) => {
  const { savedAudioPositions } = await mockRecordLibrary(page);
  await page.goto("/records");
  await page.getByRole("button", { name: /^Episode 1\.wav/ }).click();

  // The global player plays it; Record opens no player of its own.
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  // A pause within a second of the last save writes nothing, and the save as
  // playback starts can be a little past 30.
  await expect.poll(() => audioTime(page)).toBeGreaterThan(32);
  const pause = page.getByRole("button", { name: "Pause", exact: true });
  await expect(pause).toBeVisible();
  await expect(page.locator('img[src*="/api/records/assets/2/thumbnail"]').first()).toBeVisible();

  await pause.click();
  await expect.poll(() => savedAudioPositions.at(-1)?.positionSeconds ?? 0).toBeGreaterThan(31);
});

test("quick clicks on Record audio queue the folder's later pages once @desktop", async ({ page }) => {
  const episodes = [1, 2, 3].map((number) => ({
    ...episode,
    id: number + 1,
    name: `Episode ${number}.wav`,
    relativePath: `Episode ${number}.wav`,
    streamUrl: `/api/records/assets/${number + 1}/stream`,
    thumbnailUrl: undefined,
  }));
  await mockRecordLibrary(page, episodes, 2);
  // The audio section's later page waits until both clicks have played.
  let releaseLaterPage = () => {};
  const laterPage = new Promise<void>((resolve) => (releaseLaterPage = resolve));
  await page.route(
    (url) => url.pathname === "/api/records/tree" && url.searchParams.get("section") === "audio",
    async (route) => {
      await laterPage;
      await route.fallback();
    },
  );
  await page.goto("/records");

  await page.getByRole("button", { name: /^Episode 1\.wav/ }).click();
  await page.getByRole("button", { name: /^Episode 2\.wav/ }).click();
  const laterPageServed = page.waitForResponse((response) => {
    const url = new URL(response.url());
    return url.pathname === "/api/records/tree" && url.searchParams.get("section") === "audio";
  });
  releaseLaterPage();
  await laterPageServed;

  await page.getByRole("button", { name: "Playback queue" }).click();
  const queue = page.getByRole("list", { name: "Playback queue" });
  await expect(queue.getByRole("listitem")).toHaveCount(3);
  await expect(queue.getByText("Episode 3.wav")).toHaveCount(1);
});

test("a Record video says it continued from where it was left, and Start over plays the beginning @desktop", async ({
  page,
}) => {
  await page.clock.install();
  await mockRecordLibrary(page);
  await page.goto("/records");
  await page.getByRole("button", { name: /Example clip$/ }).click();

  const player = page.getByRole("dialog", { name: "Video player: Example clip" });
  const notice = player.getByRole("group", { name: "Continued from 1:00", exact: true });
  const video = player.getByLabel("Video preview, duration 3:00", { exact: true });
  const position = () => video.evaluate((element: HTMLVideoElement) => element.currentTime);
  await expect.poll(position).toBeGreaterThan(60);
  await notice.getByRole("button", { name: "Start over", exact: true }).click();
  await expect(notice).toHaveCount(0);
  await expect.poll(position).toBeLessThan(30);
  await expect(video).toHaveJSProperty("paused", false);
  // The button took the focus with it, and the shortcuts work without a click on the video.
  await page.keyboard.press("k");
  await expect(video).toHaveJSProperty("paused", true);

  // Left alone, the notice goes once the video has played for a while.
  await player.getByRole("button", { name: "Close player", exact: true }).click();
  await page.reload();
  await page.getByRole("button", { name: /Example clip$/ }).click();
  await expect.poll(position).toBeGreaterThan(60);
  await expect(notice).toBeVisible();
  await page.clock.fastForward(10_000);
  await expect(notice).toHaveCount(0);
});

test("a Record video hands its sound to the global player from the moment it reached @desktop", async ({ page }) => {
  await mockRecordLibrary(page);
  await page.goto("/records");
  await page.getByRole("button", { name: /Example clip$/ }).click();

  const player = page.getByRole("dialog", { name: "Video player: Example clip" });
  const video = player.getByLabel("Video preview, duration 3:00", { exact: true });
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.currentTime)).toBeGreaterThan(61);

  await player.getByRole("button", { name: "Play as audio", exact: true }).click();
  await expect(player).toHaveCount(0);
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await expect.poll(() => audioTime(page)).toBeGreaterThan(61);
});

test("a Record video tile plays its sound in the global player from where the video was left @desktop", async ({
  page,
}) => {
  await mockRecordLibrary(page);
  await page.goto("/records");
  await page.getByRole("button", { name: "Play Example clip as audio", exact: true }).click();

  // The video player stays closed.
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(() => audioTime(page)).toBeGreaterThan(60);
});

test("the Record list view stays after a reload, and its menus play a video's sound and show a photo's details @desktop", async ({
  page,
}) => {
  const photo: RecordAsset = {
    id: 3,
    folderId: 0,
    name: "Beach.png",
    relativePath: "Beach.png",
    kind: "image",
    mimeType: "image/png",
    availability: "available",
    thumbnailUrl: "/api/records/assets/3/thumbnail?v=1",
  };
  await mockRecordLibrary(page, [clip, photo]);
  await page.goto("/records");
  await page.getByRole("button", { name: "List view", exact: true }).click();
  await page.reload();
  await expect(page.getByRole("button", { name: "Grid view", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "More actions for Beach.png", exact: true }).click();
  await page.getByRole("menuitem", { name: "Details", exact: true }).click();
  const details = page.getByRole("dialog", { name: "Details" });
  await expect(details.getByText("Beach.png", { exact: true }).first()).toBeVisible();
  await details.getByRole("button", { name: "Close", exact: true }).click();

  await page.getByRole("button", { name: "More actions for Example clip.mp4", exact: true }).click();
  await page.getByRole("menuitem", { name: "Play as audio", exact: true }).click();
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await expect.poll(() => audioTime(page)).toBeGreaterThan(60);
});

test("Record favorites show first in their folder and leave the order of playback alone @desktop", async ({ page }) => {
  const episodes = [1, 2, 3].map((number) => ({
    ...episode,
    id: number + 1,
    name: `Episode ${number}.wav`,
    relativePath: `Episode ${number}.wav`,
    streamUrl: `/api/records/assets/${number + 1}/stream`,
    thumbnailUrl: undefined,
  }));
  const photo: RecordAsset = {
    id: 9,
    folderId: 0,
    name: "Beach.png",
    relativePath: "Beach.png",
    kind: "image",
    mimeType: "image/png",
    availability: "available",
  };
  // A folder may carry the number of a file.
  const folder: RecordFolder = { id: 2, name: "Extras", depth: 1, childCount: 0, assetCount: 1, artwork: {} };
  await mockRecordLibrary(page, [...episodes, photo], undefined, [folder]);
  await page.goto("/records");
  const favorites = page.getByRole("region", { name: "Favorites", exact: true });
  const files = page.getByRole("region", { name: "Files", exact: true });
  await expect(files).toBeVisible();
  await expect(favorites).toHaveCount(0);

  await page.getByRole("button", { name: "More actions for Episode 3.wav", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add favorite", exact: true }).click();
  await expect(favorites.getByText("Episode 3.wav", { exact: true })).toBeVisible();
  await expect(files.getByRole("button", { name: "More actions for Episode 3.wav", exact: true })).toBeFocused();
  await page.getByRole("button", { name: "More actions for Extras", exact: true }).click();
  await page.getByRole("menuitem", { name: "Add favorite", exact: true }).click();
  await expect(favorites.getByText("Extras", { exact: true })).toBeVisible();
  // A photo tile has no menu; its viewer marks it.
  await page.getByRole("button", { name: "Beach" }).click();
  const viewer = page.getByRole("dialog", { name: "Photo viewer: Beach" });
  await viewer.getByRole("button", { name: "Add favorite", exact: true }).click();
  await expect(viewer.getByRole("button", { name: "Remove favorite", exact: true })).toBeVisible();
  await viewer.getByRole("button", { name: "Close photo", exact: true }).click();

  // The marks are saved, and the section keeps every file in its place.
  await page.reload();
  await expect(favorites.getByRole("button", { name: /^Favorite (Extras|Episode 3)/ })).toHaveCount(2);
  await expect(favorites.getByRole("button", { name: /^Beach/ })).toBeVisible();
  await expect(files.getByRole("listitem")).toHaveText([/Episode 1/, /Episode 2/, /Episode 3/]);

  await favorites.getByRole("button", { name: "More actions for Extras", exact: true }).click();
  await page.getByRole("menuitem", { name: "Remove favorite", exact: true }).click();
  await expect(favorites.getByText("Extras", { exact: true })).toHaveCount(0);
  // Its menu button left with it, so focus is on the next favorite.
  await expect(favorites.getByRole("button", { name: /^Beach/ })).toBeFocused();
  await expect(page.getByRole("region", { name: "Folders", exact: true }).getByText("Extras")).toBeVisible();

  // A favorite plays among the whole folder, in the order of the names.
  await favorites
    .getByRole("button", { name: /Episode 3\.wav/ })
    .first()
    .click();
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await page.getByRole("button", { name: "Playback queue" }).click();
  const queue = page.getByRole("list", { name: "Playback queue" });
  await expect(queue.getByRole("listitem")).toHaveText([/Episode 1/, /Episode 2/, /Episode 3/]);
});

test("a Record favorite past the listed page opens before the server places it @desktop", async ({ page }) => {
  const photos = [1, 2, 3].map((number): RecordAsset => ({
    id: number,
    folderId: 0,
    name: `Photo ${number}.png`,
    relativePath: `Photo ${number}.png`,
    kind: "image",
    mimeType: "image/png",
    availability: "available",
  }));
  await mockRecordLibrary(page, photos, 2, [], [3]);
  await page.route("**/api/records/assets/*/siblings", (route) => route.fulfill({ status: 503, json: {} }));
  await page.goto("/records");
  await page
    .getByRole("region", { name: "Favorites", exact: true })
    .getByRole("button", { name: /^Photo 3/ })
    .click();
  const viewer = page.getByRole("dialog", { name: "Photo viewer: Photo 3" });
  await expect(viewer.getByRole("button", { name: "Remove favorite", exact: true })).toBeVisible();
});

test("a Record video past the listed page follows in fullscreen before the server places it @desktop", async ({
  page,
}) => {
  const clips = [1, 2, 3].map((number): RecordAsset => ({
    ...clip,
    id: number,
    name: `Clip ${number}.mp4`,
    relativePath: `Clip ${number}.mp4`,
    streamUrl: `/api/records/assets/${number}/stream`,
    progress: undefined,
  }));
  await mockRecordLibrary(page, clips, 2);
  await page.route(/\/api\/records\/assets\/\d+\/playback/, (route) =>
    route.fulfill({
      json: {
        delivery: "direct",
        url: "/api/records/assets/1/stream",
        durationSeconds: 180,
        seekable: true,
      } satisfies VideoPlaybackInfo,
    }),
  );
  await page.route(
    (url) => url.pathname === "/api/records/tree" && url.searchParams.get("section") === "videos",
    (route) => route.fulfill({ status: 503, json: {} }),
  );
  await page.goto("/records");
  await page.getByRole("button", { name: /Clip 2$/ }).click();
  const next = page.getByRole("button", { name: "Next video", exact: true });
  await expect(next).toBeEnabled();
  await page.getByRole("button", { name: "Full screen", exact: true }).click();

  // The player keeps its place on screen while the server has not placed the next video.
  await page.route("**/api/records/assets/3/siblings", (route) => route.fulfill({ status: 503, json: {} }));
  await next.click();
  await expect(page.getByRole("dialog", { name: "Video player: Clip 3" })).toBeVisible();
  expect(await page.evaluate(() => document.fullscreenElement?.getAttribute("aria-label"))).toBe("Video player");
});

test("a Record video continues from its saved position, retries as a conversion, and saves where it stopped @desktop", async ({
  page,
}) => {
  const { playbackRequests, savedPositions } = await mockRecordLibrary(page);
  await page.goto("/records");
  await page.getByRole("button", { name: /Example clip$/ }).click();

  const player = page.getByRole("dialog", { name: "Video player: Example clip" });

  // The original file fails, so the same moment plays from the conversion.
  await expect.poll(() => playbackRequests.some((url) => url.searchParams.get("forceTranscode") === "1")).toBe(true);
  const video = player.getByLabel("Video preview, duration 3:00", { exact: true });
  await expect.poll(() => video.evaluate((element: HTMLVideoElement) => element.currentTime)).toBeGreaterThan(61);
  await expect(player.getByRole("alert")).toHaveCount(0);

  await player.getByRole("button", { name: "Close player" }).click();
  await expect(player).toHaveCount(0);
  await expect.poll(() => savedPositions.at(-1)?.positionSeconds ?? 0).toBeGreaterThan(61);
});
