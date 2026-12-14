import { expect, test } from "@playwright/test";

import type { RecordAsset, RecordFolder, RecordRoot } from "../../src/lib/api";
import { rolePermissions, runtimeSettingsFixture } from "./fixtures/api";
import { mockApplication } from "./fixtures/player-library";
import { recordTreeResponse } from "./fixtures/records";

// A 1×1 PNG.
const pixel = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64",
);

const root: RecordRoot = {
  id: 1,
  displayName: "Record",
  state: "online",
  lastScannedAt: "2026-01-01T00:00:00Z",
  scanGeneration: 1,
};

function photo(id: number, name: string): RecordAsset {
  return {
    id,
    folderId: 0,
    name,
    relativePath: name,
    kind: "image",
    mimeType: "image/png",
    availability: "available",
    streamUrl: `/api/records/assets/${id}/stream`,
  };
}

test("a Record section reads its later pages as the end of the section comes into view @desktop", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: rolePermissions.user,
  });
  await page.route("**/api/runtime-settings", (route) =>
    route.fulfill({ json: { ...runtimeSettingsFixture(), recordLibraryEnabled: true } }),
  );
  const photos = [photo(1, "Beach.png"), photo(2, "Harbor.png"), photo(3, "Lighthouse.png")];
  // The cursor of each section page read after the first.
  const cursors: string[] = [];
  await page.route("**/api/records**", async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/records") return route.fulfill({ json: { root } });
    if (url.pathname === "/api/records/tree") {
      const section = url.searchParams.get("section");
      if (section) cursors.push(`${section} ${url.searchParams.get("after")}`);
      // Two children to a page.
      return route.fulfill({ json: recordTreeResponse(url, [], photos, 2) });
    }
    if (url.pathname === "/api/records/continue") return route.fulfill({ json: { assets: [] } });
    if (/^\/api\/records\/assets\/\d+\/stream$/.test(url.pathname)) {
      return route.fulfill({ contentType: "image/png", body: pixel });
    }
    return route.fulfill({ status: 404, json: { error: "not found" } });
  });

  await page.goto("/records");
  // The photo on the section's second page is listed with the others.
  for (const name of ["Beach", "Harbor", "Lighthouse"]) {
    await expect(page.getByRole("button", { name })).toBeVisible();
  }
  expect(cursors).toEqual(["photos 2"]);
});

test("a Record folder and file name themselves in full, and Details shows a file to a viewer who may not delete @desktop", async ({
  page,
}) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: rolePermissions.user,
  });
  await page.route("**/api/runtime-settings", (route) =>
    route.fulfill({ json: { ...runtimeSettingsFixture(), recordLibraryEnabled: true } }),
  );
  const folderName = "Second evening at the harbor with the lighthouse keeper and the long walk home";
  const fileName = "Notes from the lighthouse keeper on the second evening, written on the walk home.txt";
  const folder: RecordFolder = {
    id: 3,
    name: folderName,
    relativePath: folderName,
    depth: 1,
    childCount: 0,
    assetCount: 1,
    artwork: {},
  };
  const note: RecordAsset = {
    id: 1,
    folderId: 3,
    name: fileName,
    relativePath: `${folderName}/${fileName}`,
    kind: "other",
    mimeType: "text/plain",
    sizeBytes: 2048,
    availability: "available",
  };
  await page.route("**/api/records**", async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/records") return route.fulfill({ json: { root } });
    if (url.pathname === "/api/records/tree") {
      const inFolder = url.searchParams.get("folderId") === "3";
      const tree = recordTreeResponse(url, inFolder ? [] : [folder], inFolder ? [note] : []);
      return route.fulfill({ json: { ...tree, trail: inFolder ? [folder] : [] } });
    }
    if (url.pathname === "/api/records/continue") return route.fulfill({ json: { assets: [] } });
    return route.fulfill({ status: 404, json: { error: "not found" } });
  });

  await page.goto("/records");
  await page.getByText(folderName, { exact: true }).click();
  await expect(page.getByRole("heading", { level: 2, name: folderName, exact: true })).toBeVisible();

  await page.getByRole("button", { name: `More actions for ${fileName}`, exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Delete", exact: true })).toHaveCount(0);
  await page.getByRole("menuitem", { name: "Details", exact: true }).click();
  const details = page.getByRole("dialog", { name: "Details" });
  await expect(details.getByText(fileName, { exact: true })).toBeVisible();
  await expect(details.getByText(`${folderName}/${fileName}`, { exact: true })).toBeVisible();
  await expect(details.getByText("2.0 KB", { exact: true })).toBeVisible();
  await details.getByRole("button", { name: "Copy name", exact: true }).click();
  await expect(details.getByRole("button", { name: "Copied", exact: true })).toBeVisible();
  await details.getByRole("button", { name: "Close", exact: true }).click();

  await page.getByRole("button", { name: `Details for ${folderName}`, exact: true }).click();
  // The folder at the top of the root is named by its name and by its path, which is the same.
  await expect(page.getByRole("dialog", { name: "Details" }).getByText(folderName, { exact: true })).toHaveCount(2);
});
