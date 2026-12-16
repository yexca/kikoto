import { expect, test } from "@playwright/test";

import {
  directedFillCardsFixture,
  listedCircleFixture,
  listedItemFixture,
  listedSummaryFixture,
  mockListed,
  ownedListedItemFixture,
  type ListedServer,
} from "./fixtures/listed";

function listedServer(overrides: Partial<ListedServer> = {}): ListedServer {
  const newItems = [listedItemFixture(1, "listing"), listedItemFixture(2)];
  return {
    summary: listedSummaryFixture(),
    newPage: {
      batches: [
        { key: "b2", listedAt: "2026-10-14T09:00:00Z", total: 2 },
        { key: "b1", listedAt: "2026-10-07T09:00:00Z", total: 5 },
      ],
      batch: "b2",
      items: newItems,
      total: newItems.length,
      page: 1,
      pageSize: 24,
    },
    works: { items: [listedItemFixture(3), ownedListedItemFixture(4)], total: 2, page: 1, pageSize: 24 },
    circles: { items: [listedCircleFixture()], total: 1, page: 1, pageSize: 24 },
    picks: {
      items: [{ ...listedItemFixture(5), reason: { kind: "liked_circle", name: "Example Circle 1" } }],
      coldStart: false,
      directedFill: null,
    },
    requests: [],
    ...overrides,
  };
}

test("@desktop Listed shows its sections, records the visit, and keeps All's filters in the address", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const server = listedServer();
  await mockListed(page, server);
  await page.goto("/discover");

  const tab = page.getByRole("tab", { name: /^Listed/ });
  await expect(tab).toContainText("New listings since your last visit");
  await tab.click();
  await expect(page).toHaveURL(/[?&]view=listed(&|$)/);
  await expect.poll(() => server.requests).toContain("POST /api/dltree/new/seen");
  await expect(tab).not.toContainText("New listings since your last visit");

  const listed = page.getByRole("region", { name: "Listed", exact: true });
  // A code that has only the list's details says so while its card fills.
  await expect(listed.getByText("Example Listed Work 1", { exact: true })).toBeVisible();
  await expect(listed.getByText("Filling card")).toBeVisible();
  await expect(listed.getByText("Example Listed Work 5", { exact: true })).toBeVisible();
  await expect(listed.getByText("Example Owned Work 4", { exact: true })).toBeVisible();

  await listed.getByRole("button", { name: "View all" }).click();
  await expect.poll(() => new URL(page.url()).searchParams.get("order")).toBe("added");
  expect(new URL(page.url()).searchParams.get("section")).toBe("all");
  await expect
    .poll(() => server.requests.some((request) => request.includes("/api/dltree/works?order=added")))
    .toBe(true);

  // A circle the library does not know filters All by its name.
  await listed.getByRole("radio", { name: "Circles" }).click();
  await expect(page).toHaveURL(/[?&]browse=circles(&|$)/);
  await listed.getByRole("button", { name: "Open Example Circle 1", exact: true }).click();
  await expect.poll(() => new URL(page.url()).searchParams.getAll("circle")).toEqual(["Example Circle 1"]);
  expect(new URL(page.url()).searchParams.get("browse")).toBeNull();
  await expect(listed.getByText("Circle: Example Circle 1")).toBeVisible();

  // Back returns to the circles.
  await page.goBack();
  await expect(page).toHaveURL(/[?&]browse=circles(&|$)/);
});

test("Listed stays hidden while no DLTree source is enabled", async ({ page }) => {
  const server = listedServer({ summary: listedSummaryFixture({ enabled: false, sources: [], newUnseen: 0 }) });
  await mockListed(page, server);
  await page.goto("/discover?view=listed");
  await expect(page.getByRole("tab", { name: /^New releases/ })).toBeVisible();
  await expect(page.getByRole("tab", { name: /^Listed/ })).toHaveCount(0);
});

test("@desktop the Maybe like card fill shows its progress after a reload and stops", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const server = listedServer();
  server.picks = {
    ...server.picks,
    directedFill: { entities: 2, codes: 0, requests: 0, seconds: 0, running: true },
  };
  server.picksFill = directedFillCardsFixture();
  await mockListed(page, server);
  await page.goto("/discover?view=listed");

  const listed = page.getByRole("region", { name: "Listed", exact: true });
  await expect(listed.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "25");
  await listed.getByRole("button", { name: "Stop", exact: true }).click();
  await expect.poll(() => server.requests).toContain("DELETE /api/dltree/picks/fill");
  await expect(listed.getByRole("progressbar")).toHaveCount(0);
});

test("@desktop New listings names the batches the list held before the first sync", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const server = listedServer();
  server.newPage = {
    ...server.newPage,
    batches: [
      { key: "t:2026-10-14T09:00:00Z", listedAt: "2026-10-14T09:00:00Z", total: 2 },
      { key: "r:9:12", listedAt: null, total: 30 },
      { key: "r:9:11", listedAt: null, total: 40 },
    ],
    batch: "t:2026-10-14T09:00:00Z",
  };
  await mockListed(page, server);
  await page.goto("/discover?view=listed");

  const batches = page.getByRole("radiogroup", { name: "Listing batches" });
  await expect(batches.getByRole("radio", { name: /^Before first sync · 1/ })).toBeVisible();
  await batches.getByRole("radio", { name: /^Before first sync · 2/ }).click();
  await expect.poll(() => new URL(page.url()).searchParams.get("batch")).toBe("r:9:11");
});

test("@desktop Listed opens on Maybe like while the list holds only what it held before the first sync", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const server = listedServer();
  server.newPage = {
    ...server.newPage,
    batches: [{ key: "r:9:1", listedAt: null, total: 3 }],
    batch: "r:9:1",
  };
  await mockListed(page, server);
  await page.goto("/discover?view=listed");

  const listed = page.getByRole("region", { name: "Listed", exact: true });
  await expect(listed.getByRole("heading", { name: /^Maybe like/ })).toBeVisible();
  await expect(listed.getByRole("heading", { name: /^All/ })).toBeVisible();
  await expect.poll(() => server.requests.some((request) => request.startsWith("GET /api/dltree/new"))).toBe(true);
  // Both other sections have their answers, so New listings has had its own.
  await expect(listed.getByText("Example Listed Work 5", { exact: true })).toBeVisible();
  await expect(listed.getByText("Example Listed Work 3", { exact: true })).toBeVisible();
  await expect(listed.getByRole("heading", { name: /^New listings/ })).toHaveCount(0);
  await expect(listed.getByRole("radiogroup", { name: "Listing batches" })).toHaveCount(0);
});
