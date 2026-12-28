import { expect, test, type Page } from "@playwright/test";

import type { RecordAsset, RecordFolder, RecordRoot } from "../../src/lib/api";
import { rolePermissions, runtimeSettingsFixture } from "./fixtures/api";
import { mockApplication, silentWav } from "./fixtures/player-library";
import { recordFavorites, recordTreeResponse } from "./fixtures/records";

const root: RecordRoot = {
  id: 1,
  displayName: "Record",
  state: "online",
  lastScannedAt: "2026-01-01T00:00:00Z",
  scanGeneration: 1,
};

const concerts: RecordFolder = {
  id: 3,
  name: "Concerts",
  relativePath: "Concerts",
  depth: 1,
  childCount: 1,
  assetCount: 0,
  artwork: {},
};

const evening: RecordFolder = {
  id: 4,
  name: "Second evening at the harbor with the lighthouse keeper",
  relativePath: "Concerts/Second evening at the harbor with the lighthouse keeper",
  depth: 2,
  childCount: 0,
  assetCount: 2,
  artwork: {},
};

const clip: RecordAsset = {
  id: 1,
  folderId: evening.id,
  name: "Example clip.mp4",
  relativePath: `${evening.relativePath}/Example clip.mp4`,
  kind: "video",
  mimeType: "video/mp4",
  durationSeconds: 180,
  availability: "available",
  streamUrl: "/api/records/assets/1/stream",
  progress: { positionSeconds: 60, durationSeconds: 180, completed: false },
};

const episode: RecordAsset = {
  id: 2,
  folderId: evening.id,
  name: "Episode 1.wav",
  relativePath: `${evening.relativePath}/Episode 1.wav`,
  kind: "audio",
  mimeType: "audio/wav",
  durationSeconds: 180,
  availability: "available",
  streamUrl: "/api/records/assets/2/stream",
  progress: { positionSeconds: 30, durationSeconds: 180, completed: false },
};

/** Two folders, one in the other, with an unfinished video and audio file in the inner one. */
async function openRecordOnPhone(page: Page, path: string) {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: rolePermissions.user,
  });
  await page.route("**/api/runtime-settings", (route) =>
    route.fulfill({ json: { ...runtimeSettingsFixture(), recordLibraryEnabled: true } }),
  );
  await page.route("**/api/records**", async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/records") return route.fulfill({ json: { root } });
    if (url.pathname === "/api/records/continue") return route.fulfill({ json: { assets: [episode, clip] } });
    if (url.pathname === "/api/records/tree") {
      const folderId = Number(url.searchParams.get("folderId") ?? 0);
      const [trail, folders, assets] =
        folderId === evening.id
          ? [[concerts, evening], [], [clip, episode]]
          : folderId === concerts.id
            ? [[concerts], [evening], []]
            : [[], [concerts], []];
      const favorites = recordFavorites(folders, assets, { folders: new Set(), assets: new Set([clip.id]) });
      return route.fulfill({ json: { ...recordTreeResponse(url, folders, assets), trail, favorites } });
    }
    if (url.pathname === "/api/records/assets/1/playback") {
      return route.fulfill({ json: { delivery: "direct", url: clip.streamUrl, durationSeconds: 180, seekable: true } });
    }
    if (/^\/api\/records\/assets\/\d+\/stream$/.test(url.pathname)) {
      return route.fulfill({ contentType: "audio/wav", body: silentWav(180) });
    }
    if (url.pathname.endsWith("/progress")) return route.fulfill({ status: 204, body: "" });
    return route.fulfill({ status: 404, json: { error: "not found" } });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(path);
}

test("a phone names the open Record folder in the header, whose menu leads up the path and to Details", async ({
  page,
}) => {
  // A link to the folder has no path of its own; the listing names it.
  await openRecordOnPhone(page, `/records?folder=${evening.id}`);
  const header = page.locator("header");
  const path = header.getByRole("button", { name: `Folder path: ${evening.name}`, exact: true });
  await expect(path).toBeVisible();
  await expect(header.getByRole("heading", { name: "Record", level: 1 })).toBeHidden();

  await path.click();
  const menu = page.getByRole("menu", { name: "Folder path" });
  await expect(menu.getByRole("menuitem")).toHaveText(["Record", "Concerts", evening.name, "Details"]);
  await menu.getByRole("menuitem", { name: "Details", exact: true }).click();
  const details = page.getByRole("dialog", { name: "Details" });
  await expect(details.getByText(evening.name, { exact: true })).toBeVisible();
  await details.getByRole("button", { name: "Close", exact: true }).click();

  // The step up names the folder it opens, and the menu reaches any folder above.
  await page.getByRole("button", { name: "Up to Concerts", exact: true }).click();
  await expect(header.getByRole("button", { name: "Folder path: Concerts", exact: true })).toBeVisible();
  await page.goBack();
  await path.click();
  await menu.getByRole("menuitem", { name: "Record", exact: true }).click();
  await expect(header.getByRole("heading", { name: "Record", level: 1 })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Up to/ })).toHaveCount(0);
  await expect(page.getByText("Concerts", { exact: true })).toBeVisible();
});

test("a phone lists Continue watching on the Record root, and a video's menu plays its sound", async ({ page }) => {
  await openRecordOnPhone(page, "/records");
  const unfinished = page.getByRole("region", { name: "Continue watching", exact: true });
  await expect(unfinished.getByRole("listitem")).toHaveText([
    `Episode 1${evening.name}`,
    `Example clip${evening.name}`,
  ]);
  // The list is on the page, so its button is only in the folders.
  await expect(page.getByRole("button", { name: "Continue watching", exact: true })).toHaveCount(0);
  await unfinished.getByRole("button", { name: /Episode 1/ }).click();
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await expect(page).toHaveURL(new RegExp(`folder=${evening.id}$`));
  await expect(unfinished).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Continue watching", exact: true })).toBeVisible();

  // The favorite is a small tile in the strip and keeps its place among the videos.
  const favorites = page.getByRole("region", { name: "Favorites", exact: true });
  await expect(favorites.getByRole("listitem").getByText("Example clip", { exact: true })).toBeVisible();
  const videos = page.getByRole("region", { name: "Videos", exact: true });
  await expect(videos.getByRole("button", { name: "Play Example clip as audio", exact: true })).toHaveCount(0);
  await videos.getByRole("button", { name: "More actions for Example clip.mp4", exact: true }).click();
  await page.getByRole("menuitem", { name: "Play as audio", exact: true }).click();
  await expect(page.locator("audio")).toHaveAttribute("src", /assets\/1\//);
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
});
