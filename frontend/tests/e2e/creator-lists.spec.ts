import { expect, test, type Page } from "@playwright/test";

import type {
  CatalogSyncState,
  CircleSeries,
  CircleSummary,
  CircleSummaryPage,
  CreatorLatestWork,
  CreatorRefreshRun,
  VoiceMergeReview,
  VoiceSummary,
  VoiceSummaryPage,
  WorkflowPreset,
} from "../../src/lib/api";
import {
  authenticatedStateFixture,
  circleCatalogWorkFixture,
  circleDetailFixture,
  circleSummaryFixture,
  circleSummaryPageFixture,
  sourceStatFixture,
  subscriptionLookupFixture,
  voiceCatalogRefreshFixture,
  voiceDetailFixture,
  voiceRouteFixture,
  voiceKnownWorkFixture,
  voiceWorksPageFixture,
  voiceSummaryFixture,
  type ApiErrorBody,
  type ApiResponse,
} from "./fixtures/api";
import { showFullWorkCards } from "./fixtures/library-view";

const latestWork: CreatorLatestWork = {
  primaryCode: "RJ00000000",
  title: "Latest known work",
  releaseDate: "2026-07-01",
  coverUrl: "/api/assets/covers/RJ00000000.png",
};

const circle = circleSummaryFixture({
  externalId: "RG09999",
  displayName: "Example Circle",
  aliases: ["Circle alias"],
  favorite: true,
  userTags: [{ id: 1, name: "Relax", color: "" }],
  localWorks: 2,
  playableWorks: 3,
  remoteWorks: 1,
  missingWorks: 2,
  catalogWorks: 5,
  lastSyncedAt: "2026-07-01T00:00:00Z",
  sourceSummaries: [
    sourceStatFixture({ key: "local", displayName: "Local", count: 2 }),
    sourceStatFixture({ key: "remote", displayName: "Remote", count: 1 }),
  ],
  latestWork,
});

const circleCatalogWorkDefaults = {
  circle: "Example Circle",
  circleExternalId: "RG09999",
  ageRating: "R15",
  priceCurrency: "JPY",
  permanentlyFree: false,
};

const circleCatalogWorks = [
  circleCatalogWorkFixture({
    ...circleCatalogWorkDefaults,
    workId: 1,
    primaryCode: "RJ00000003",
    title: "Example Circle Work",
    releaseDate: "2026-07-02",
    updatedAt: "2026-07-02T00:00:00Z",
    catalogStatus: "imported",
    local: true,
    sourceTags: [sourceStatFixture({ key: "local", displayName: "Local", count: 1 })],
  }),
  circleCatalogWorkFixture({
    ...circleCatalogWorkDefaults,
    workId: null,
    primaryCode: "RJ00000004",
    title: "Example Catalog-only Work",
    releaseDate: "2026-07-03",
    updatedAt: "2026-07-03T00:00:00Z",
    catalogStatus: "catalog_only",
  }),
];

const circleSeries: CircleSeries[] = [
  {
    titleId: "SRI0999999999",
    name: "Example Circle Series",
    url: "https://example.invalid/series/example-circle-series",
    declaredWorks: 1,
    works: 1,
    localWorks: 1,
    remoteWorks: 0,
    missingWorks: 0,
    workCodes: ["RJ00000003"],
  },
  {
    titleId: "SRI0888888888",
    name: "Second Circle Series",
    url: "https://example.invalid/series/second-circle-series",
    declaredWorks: 1,
    works: 1,
    localWorks: 0,
    remoteWorks: 0,
    missingWorks: 1,
    workCodes: ["RJ00000004"],
  },
];

const voice = voiceSummaryFixture({
  personId: 7,
  routeKey: "00000001",
  displayName: "Example Voice",
  aliases: ["Voice alias"],
  knownWorks: 5,
  localWorks: 2,
  remoteWorks: 1,
  cachedWorks: 1,
  playableWorks: 4,
  lastSeenAt: "2026-07-01T00:00:00Z",
  lastSyncedAt: "2026-07-01T00:00:00Z",
  userTags: [{ id: 2, name: "Soft", color: "" }],
  sourceSummaries: [
    sourceStatFixture({ key: "local", displayName: "Local", count: 2 }),
    sourceStatFixture({ key: "cache", displayName: "Cache", count: 1 }),
    sourceStatFixture({ key: "remote", displayName: "Remote", count: 1 }),
  ],
  latestWork,
});

const memberPermissions = ["library:read", "favorites:write", "tags:write"];
const adminPermissions = [...memberPermissions, "metadata:sync", "workflows:run"];

function roleAuthState(role: "admin" | "member") {
  return role === "admin"
    ? authenticatedStateFixture({ role: "admin", permissions: adminPermissions, devMode: true })
    : authenticatedStateFixture({ role: "user", permissions: memberPermissions, devMode: true });
}

// Deliberately off-contract: a server may send a legacy catalog sync state
// (such as "fresh") or none at all, and src/lib/catalogSyncState.ts normalizes
// both. Only these two fields leave the current creator summary contract.
type LegacySyncCreator<T extends CircleSummary | VoiceSummary> = Omit<T, "syncState" | "syncReason"> & {
  syncState?: string;
  syncReason?: string;
};

async function mockCreatorLists(page: Page, options: { circleSyncState?: string; omitVoiceSyncState?: boolean } = {}) {
  const circleSummary: LegacySyncCreator<CircleSummary> = {
    ...circle,
    syncState: options.circleSyncState ?? circle.syncState,
  };
  const voiceSummary: LegacySyncCreator<VoiceSummary> = options.omitVoiceSyncState
    ? withoutCatalogSyncState(voice)
    : voice;

  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/auth/me") {
      await route.fulfill({ json: authenticatedStateFixture({ permissions: memberPermissions, devMode: true }) });
      return;
    }
    if (url.pathname === latestWork.coverUrl) {
      await route.fulfill({
        contentType: "image/png",
        body: Buffer.from(
          "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
          "base64",
        ),
      });
      return;
    }
    if (url.pathname === "/api/circles") {
      const circlesPage: Omit<CircleSummaryPage, "circles"> & { circles: LegacySyncCreator<CircleSummary>[] } = {
        ...circleSummaryPageFixture([], { total: 30, catalogWorks: 75, availableWorks: 45 }),
        circles: [
          circleSummary,
          {
            ...circleSummary,
            id: 2,
            externalId: "RG10000",
            displayName: "No Cover Circle",
            latestWork: { ...latestWork, primaryCode: "RJ00000001", coverUrl: "" },
          },
        ],
      };
      await route.fulfill({ json: circlesPage });
      return;
    }
    if (url.pathname === "/api/voices") {
      const voicesPage: Omit<VoiceSummaryPage, "voices"> & { voices: LegacySyncCreator<VoiceSummary>[] } = {
        page: 1,
        pageSize: 24,
        total: 30,
        tagOptions: ["Soft"],
        voices: [
          voiceSummary,
          {
            ...voiceSummary,
            personId: 8,
            routeKey: "local-8",
            displayName: "No Cover Voice",
            userTags: [
              { id: 3, name: "Warm", color: "" },
              { id: 4, name: "Calm", color: "" },
              { id: 5, name: "Clear", color: "" },
              { id: 6, name: "Story", color: "" },
              { id: 7, name: "Drama", color: "" },
            ],
            latestWork: { ...latestWork, primaryCode: "RJ00000002", coverUrl: "" },
          },
        ],
      };
      await route.fulfill({ json: voicesPage });
      return;
    }
    await route.fulfill({ status: 404, json: { error: `Not mocked: ${url.pathname}` } satisfies ApiErrorBody });
  });
}

function withoutCatalogSyncState<T extends CircleSummary | VoiceSummary>(creator: T): LegacySyncCreator<T> {
  const { syncState: _syncState, syncReason: _syncReason, ...legacyCreator } = creator;
  return legacyCreator;
}

const circleCatalogSyncPreset: WorkflowPreset = {
  code: "circle_catalog_sync",
  displayName: "Sync a circle catalog",
  description: "",
  target: "circle",
  defaultTagTemplate: "circle_{target}",
  parameters: [
    { key: "circleId", kind: "circle_id", group: "input", required: true },
    { key: "metadata", kind: "boolean", group: "action", required: false, default: true },
  ],
};

async function mockCreatorDetails(
  page: Page,
  options: {
    circleSyncState?: CatalogSyncState;
    voiceSyncState?: CatalogSyncState;
    circleSeries?: CircleSeries[];
    circleWorks?: typeof circleCatalogWorks;
    onRefresh?: (path: string, payload: unknown) => void;
  } = {},
) {
  const circleWorks = options.circleWorks ?? circleCatalogWorks;
  const voiceCatalogRefresh = voiceCatalogRefreshFixture({ queries: [voice.displayName, "Voice alias"] });
  const voiceDetail = voiceDetailFixture(
    {
      ...voice,
      syncState: options.voiceSyncState ?? voice.syncState,
      aliases: [voice.displayName, "Voice alias"],
    },
    {
      aliasRecords: [
        { id: 1, alias: voice.displayName, source: "primary_name", createdAt: "2026-07-01T00:00:00Z" },
        { id: 2, alias: "Voice alias", source: "manual", createdAt: "2026-07-01T00:00:00Z" },
      ],
      metadataMissingWorks: 1,
    },
  );
  const circleDetail = circleDetailFixture(
    {
      ...circle,
      syncState: options.circleSyncState ?? circle.syncState,
      aliases: ["Circle alias", "Second alias"],
      localWorks: 1,
      playableWorks: 1,
      remoteWorks: 0,
      missingWorks: 1,
      catalogWorks: circleWorks.length,
    },
    { availableWorks: 1, works: circleWorks, series: options.circleSeries ?? [], metadataMissingWorks: 1 },
  );

  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/auth/me") {
      await route.fulfill({ json: authenticatedStateFixture({ permissions: adminPermissions, devMode: true }) });
      return;
    }
    if (url.pathname === "/api/subscriptions/lookup") {
      await route.fulfill({ json: subscriptionLookupFixture() });
      return;
    }
    // The voice holds two DLsite ids; 00000001 is canonical.
    if (url.pathname === "/api/voice-routes/00000001" || url.pathname === "/api/voice-routes/00000002") {
      await route.fulfill({ json: voiceRouteFixture(voice) });
      return;
    }
    if (url.pathname === "/api/voices/7") {
      await route.fulfill({ json: voiceDetail });
      return;
    }
    if (url.pathname === "/api/voices/7/works") {
      await route.fulfill({ json: voiceWorksPageFixture() });
      return;
    }
    if (url.pathname === "/api/voices/7/remote-matches") {
      await route.fulfill({
        json: {
          personId: 7,
          remoteMatches: [
            {
              sourceId: 3,
              sourceCode: "example",
              displayName: "Example Remote",
              status: "ok",
              error: "",
              elapsedMs: 12,
              total: 0,
              works: [],
            },
          ],
          refresh: voiceCatalogRefresh,
        } satisfies ApiResponse<"getVoiceRemoteMatches">,
      });
      return;
    }
    if (url.pathname === "/api/voices/7/catalog/refresh" && route.request().method() === "POST") {
      options.onRefresh?.(url.pathname, route.request().postDataJSON());
      await route.fulfill({ status: 202, json: voiceCatalogRefresh });
      return;
    }
    if (url.pathname === "/api/voices/7/merges") {
      await route.fulfill({ json: [] satisfies VoiceMergeReview[] });
      return;
    }
    if (url.pathname === "/api/circles/RG09999") {
      await route.fulfill({ json: circleDetail });
      return;
    }
    if (url.pathname === "/api/circles") {
      await route.fulfill({
        json: circleSummaryPageFixture([circle], {
          page: Number(url.searchParams.get("page") ?? "1"),
          total: 30,
          catalogWorks: circle.catalogWorks,
          availableWorks: circle.playableWorks,
        }),
      });
      return;
    }
    if (url.pathname === "/api/circles/RG09999/refresh" && route.request().method() === "POST") {
      options.onRefresh?.(url.pathname, route.request().postDataJSON());
      await route.fulfill({ status: 202, json: { runId: 1, status: "queued" } satisfies CreatorRefreshRun });
      return;
    }
    await route.fulfill({ status: 404, json: { error: `Not mocked: ${url.pathname}` } satisfies ApiErrorBody });
  });
}

test("circle list uses cover tiles, one-tap filters, and shared pagination", async ({ page }) => {
  await mockCreatorLists(page);
  await page.goto("/circles?pageSize=24");

  await expect(page.locator("footer").getByRole("button", { name: "Circles", exact: true })).toBeVisible();
  await expect(page.getByText("Latest 2026-07-01", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("No cover", { exact: true })).toBeVisible();
  await expect(page.getByText("Synced", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("Available 3/5", { exact: true }).first()).toBeVisible();
  await expect(
    page.getByRole("img", { name: "Local 2 · Remote only 1 · Unavailable 2", exact: true }).first(),
  ).toBeVisible();
  await expect(page.getByText("Local 2", { exact: true })).toHaveCount(0);
  await expect(page.getByText("Remote 1", { exact: true })).toHaveCount(0);
  await expect(page.getByText("2 unavailable", { exact: true })).toHaveCount(0);
  await expect(page.getByText("5 works", { exact: true })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Circle totals" })).toHaveCount(0);
  const header = page.locator("header");
  await expect(header.getByRole("heading", { name: "Circles", exact: true })).toBeVisible();
  await expect(header.getByRole("paragraph")).toHaveText("3030 Circles");
  await expect(page.getByRole("navigation", { name: "Circle pages" })).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  const filters = page.getByRole("group", { name: "Circles filters" });
  await expect(filters.getByRole("button")).toHaveText(["All circles", "Favorite", "Tagged", "Attention", "Never"]);
  await expect(filters.getByRole("button", { name: "All circles" })).toHaveAttribute("aria-pressed", "true");
  await filters.getByRole("button", { name: "Attention" }).click();
  await expect(page).toHaveURL(/filter=attention/);
  await expect(filters.getByRole("button", { name: "Attention" })).toHaveAttribute("aria-pressed", "true");
  await expect(filters.getByRole("button", { name: "All circles" })).toHaveAttribute("aria-pressed", "false");

  // A phone's search takes the header over, and Cancel clears it and gives the header back.
  const openSearch = header.getByRole("button", { name: "Search", exact: true });
  await openSearch.click();
  const searchField = header.getByPlaceholder("Search circles");
  await expect(searchField).toBeFocused();
  await expect(header.getByRole("button", { name: "Notifications" })).toBeHidden();
  await searchField.fill("Example");
  await expect(page).toHaveURL(/q=Example/);
  await header.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(openSearch).toBeFocused();
  await expect(page).not.toHaveURL(/q=Example/);

  // The last view sits past the row's edge and comes into view when a link opens it.
  await page.goto("/circles?filter=never&pageSize=24");
  await expect(filters.getByRole("button", { name: "Never" })).toBeInViewport({ ratio: 1 });

  await page.getByRole("button", { name: "Items per page: 24" }).click();
  await expect(page.getByRole("menu", { name: "Items per page" })).toBeVisible();
  await page.getByRole("menuitemradio", { name: "48 / page" }).click();
  await expect(page).toHaveURL(/pageSize=48/);
});

test("voice list keeps latest work, tags, and availability visible on mobile", async ({ page }) => {
  await mockCreatorLists(page);
  await page.goto("/voices?pageSize=24");

  await expect(page.locator("footer").getByRole("button", { name: "Voice Actors", exact: true })).toBeVisible();
  await expect(page.getByText("Latest 2026-07-01", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("Local 2", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("Remote 1", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("Cache 1", { exact: true })).toHaveCount(0);
  await expect(page.getByText("5 works", { exact: true })).toHaveCount(0);
  await expect(page.getByText("2 unavailable", { exact: true })).toHaveCount(0);
  await expect(page.getByText("Drama", { exact: true })).toBeVisible();
  await expect(page.getByText("Synced", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("+1", { exact: true })).toHaveCount(0);
  await expect(page.getByText("Soft", { exact: true }).first()).toBeVisible();
  await expect(page.locator("header").getByRole("paragraph")).toHaveText("3030 Voice actors");
  await expect(page.getByRole("navigation", { name: "Voice actor pages" })).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  const filters = page.getByRole("group", { name: "Voice actors filters" });
  await expect(filters.getByRole("button")).toHaveText(["All voices", "Favorite", "Tagged", "Attention", "Never"]);
  const pageSizeButton = page.getByRole("button", { name: "Items per page: 24" });
  await expect(pageSizeButton).toBeVisible();
  await pageSizeButton.click();
  await expect(page.getByRole("menu", { name: "Items per page" })).toBeVisible();
  await expect(page.getByRole("menuitemradio", { name: "24 / page" })).toHaveAttribute("aria-checked", "true");
  await page.getByRole("menuitemradio", { name: "48 / page" }).click();
  await expect(page).toHaveURL(/pageSize=48/);
});

test("@desktop creator list toolbars keep search left and filters right on desktop", async ({ page }) => {
  await mockCreatorLists(page);
  await page.setViewportSize({ width: 1440, height: 900 });

  await page.goto("/circles");
  const circleSearch = page.getByPlaceholder("Search circles");
  const circleFilter = page.getByRole("button", { name: "All circles" });
  await expect(circleSearch).toBeVisible();
  await expect(circleFilter).toBeVisible();
  await expect(page.getByRole("button", { name: "Items per page: 24" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Search circles" })).toHaveCount(0);
  const circleSearchBox = await circleSearch.boundingBox();
  const circleFilterBox = await circleFilter.boundingBox();
  expect(circleSearchBox).not.toBeNull();
  expect(circleFilterBox).not.toBeNull();
  expect(circleSearchBox!.x + circleSearchBox!.width).toBeLessThanOrEqual(circleFilterBox!.x);

  await page.goto("/voices");
  const voiceSearch = page.getByPlaceholder("Search voices or tags");
  const voiceFilter = page.getByRole("button", { name: "All voices" });
  await expect(voiceSearch).toBeVisible();
  await expect(voiceFilter).toBeVisible();
  await expect(page.getByRole("button", { name: "Items per page: 24" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Search voice actors" })).toHaveCount(0);
  const voiceSearchBox = await voiceSearch.boundingBox();
  const voiceFilterBox = await voiceFilter.boundingBox();
  expect(voiceSearchBox).not.toBeNull();
  expect(voiceFilterBox).not.toBeNull();
  expect(voiceSearchBox!.x + voiceSearchBox!.width).toBeLessThanOrEqual(voiceFilterBox!.x);
});

test("creator lists render a label for legacy catalog sync responses", async ({ page }) => {
  await mockCreatorLists(page, { circleSyncState: "fresh", omitVoiceSyncState: true });

  await page.goto("/circles");
  await expect(page.getByText("Synced", { exact: true }).first()).toBeVisible();

  await page.goto("/voices");
  await expect(page.getByText("Attention", { exact: true }).first()).toBeVisible();
});

test("creator detail does not auto-refresh and offers First pull beside More", async ({ page }) => {
  const legacyAutoRefreshRequests: string[] = [];
  const refreshRequests: Array<{ path: string; payload: unknown }> = [];
  await mockCreatorDetails(page, {
    circleSyncState: "never",
    voiceSyncState: "never",
    onRefresh: (path, payload) => refreshRequests.push({ path, payload }),
  });
  page.on("request", (request) => {
    if (new URL(request.url()).pathname.endsWith("/auto-refresh")) {
      legacyAutoRefreshRequests.push(request.url());
    }
  });

  const circleLoaded = page.waitForResponse((response) => new URL(response.url()).pathname === "/api/circles/RG09999");
  await page.goto("/circles/RG09999");
  await circleLoaded;
  const circleSummary = page.getByRole("region", { name: "Circle summary" });
  await expect(circleSummary.getByRole("button", { name: "First pull" })).toBeVisible();
  expect(legacyAutoRefreshRequests).toEqual([]);

  const circlePullRequest = page.waitForRequest(
    (request) => new URL(request.url()).pathname === "/api/circles/RG09999/refresh" && request.method() === "POST",
  );
  await circleSummary.getByRole("button", { name: "First pull" }).click();
  await circlePullRequest;
  expect(refreshRequests).toContainEqual({
    path: "/api/circles/RG09999/refresh",
    payload: { catalogRefresh: "full", metadataRefresh: "missing" },
  });
  // While the pull runs, the button follows it and opens the run.
  await expect(circleSummary.getByRole("button", { name: "View this refresh's run" })).toBeVisible();
  await expect(circleSummary.getByRole("button", { name: "First pull" })).toHaveCount(0);

  const voiceCatalogLoaded = page.waitForResponse(
    (response) => new URL(response.url()).pathname === "/api/voices/7/remote-matches",
  );
  await page.goto("/voices/00000001");
  await voiceCatalogLoaded;
  const voiceSummary = page.getByRole("region", { name: "Voice actor summary" });
  await expect(voiceSummary.getByRole("button", { name: "First pull" })).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  expect(legacyAutoRefreshRequests).toEqual([]);

  const voicePullRequest = page.waitForRequest(
    (request) => new URL(request.url()).pathname === "/api/voices/7/catalog/refresh" && request.method() === "POST",
  );
  await voiceSummary.getByRole("button", { name: "First pull" }).click();
  await voicePullRequest;
  expect(refreshRequests).toContainEqual({
    path: "/api/voices/7/catalog/refresh",
    payload: { catalogRefresh: "full", metadataRefresh: "missing" },
  });
});

// Counts React commits through the devtools hook, so a render loop that
// leaves the DOM unchanged is still observable. It also installs the page
// clock, which expectReactCommitsToSettle advances instead of sleeping.
async function countReactCommits(page: Page) {
  await page.clock.install();
  await page.addInitScript(() => {
    const renderers = new Map<number, unknown>();
    const counter = window as unknown as { __reactCommitCount: number };
    counter.__reactCommitCount = 0;
    Object.assign(window, {
      __REACT_DEVTOOLS_GLOBAL_HOOK__: {
        renderers,
        supportsFiber: true,
        inject: (renderer: unknown) => {
          const id = renderers.size + 1;
          renderers.set(id, renderer);
          return id;
        },
        checkDCE: () => {},
        onScheduleFiberRoot: () => {},
        onCommitFiberRoot: () => {
          counter.__reactCommitCount += 1;
        },
        onCommitFiberUnmount: () => {},
        onPostCommitFiberRoot: () => {},
      },
    });
  });
}

async function expectReactCommitsToSettle(page: Page) {
  const commitCount = () =>
    page.evaluate(() => (window as unknown as { __reactCommitCount: number }).__reactCommitCount);
  await expect
    .poll(async () => {
      const before = await commitCount();
      await page.clock.runFor(250);
      return (await commitCount()) - before;
    })
    .toBe(0);
}

for (const role of ["admin", "member"] as const) {
  test(`an unknown circle ${role === "admin" ? "offers the catalog sync workflow" : "asks a member to contact an administrator"}`, async ({
    page,
  }) => {
    await page.route("**/api/**", async (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === "/api/auth/me") {
        await route.fulfill({ json: roleAuthState(role) });
        return;
      }
      if (url.pathname === "/api/circles/RG09999") {
        await route.fulfill({
          status: 404,
          json: { error: "circle not found", code: "circle_not_in_database" } satisfies ApiErrorBody,
        });
        return;
      }
      if (url.pathname === "/api/workflow-presets") {
        await route.fulfill({ json: [circleCatalogSyncPreset] });
        return;
      }
      if (url.pathname === "/api/library-sources") {
        await route.fulfill({ json: [] });
        return;
      }
      await route.fulfill({ status: 404, json: { error: `Not mocked: ${url.pathname}` } satisfies ApiErrorBody });
    });

    await countReactCommits(page);
    await page.goto("/circles/RG09999");
    await expect(page.getByRole("heading", { name: "Circle not in this site's database" })).toBeVisible();
    await expectReactCommitsToSettle(page);
    const fetchButton = page.getByRole("button", { name: "Try fetching" });
    if (role === "member") {
      await expect(page.getByText(/Contact an administrator to add it/)).toBeVisible();
      await expect(fetchButton).toHaveCount(0);
      return;
    }
    await expect(page.getByText(/Try fetching it from DLsite\?/)).toBeVisible();
    // The catalog sync opens here with this maker id filled in.
    await fetchButton.click();
    const dialog = page.getByRole("dialog", { name: "Sync a circle catalog" });
    await expect(dialog.getByLabel("Circle ID")).toHaveValue("RG09999");
    await expect(page).toHaveURL(/\/circles\/RG09999$/);
  });
}

for (const role of ["admin", "member"] as const) {
  test(`an unknown voice actor ${role === "admin" ? "explains how a metadata sync creates it" : "asks a member to contact an administrator"}`, async ({
    page,
  }) => {
    await page.route("**/api/**", async (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === "/api/auth/me") {
        await route.fulfill({ json: roleAuthState(role) });
        return;
      }
      await route.fulfill({ status: 404, json: { error: "voice actor not found" } satisfies ApiErrorBody });
    });

    await countReactCommits(page);
    await page.goto("/voices/99");
    await expect(page.getByRole("heading", { name: "Voice actor not in this site's database" })).toBeVisible();
    await expectReactCommitsToSettle(page);
    await expect(
      page.getByText(
        role === "admin"
          ? "Voice actor 99 is not in this site's database. Sync the metadata of any work by this voice actor to create the page."
          : "Voice actor 99 is not in this site's database. Contact an administrator to add it.",
      ),
    ).toBeVisible();
  });
}

test("a voice route by another of the voice's DLsite ids shows the canonical id", async ({ page }) => {
  await mockCreatorDetails(page);
  await page.goto("/voices/00000002?view=works");

  await expect(page.getByRole("heading", { name: "Example Voice", exact: true })).toBeVisible();
  await expect(page).toHaveURL(/\/voices\/00000001\?view=works$/);
  await page.goBack();
  await expect(page).not.toHaveURL(/\/voices\/00000002/);
});

test("a one-circle result keeps the initial creator region height", async ({ page }) => {
  let releaseRequest: () => void = () => undefined;
  const requestGate = new Promise<void>((resolve) => {
    releaseRequest = resolve;
  });
  await mockCreatorLists(page);
  await page.route("**/api/circles?**", async (route) => {
    await requestGate;
    await route.fulfill({ json: circleSummaryPageFixture([circle], { catalogWorks: 5, availableWorks: 3 }) });
  });

  await page.goto("/circles?pageSize=24");
  const loading = page.getByRole("status", { name: "Loading circles" });
  await expect(loading).toBeVisible();
  const loadingBox = await loading.boundingBox();

  releaseRequest();
  const openCircle = page.getByRole("button", { name: "Open Example Circle" });
  await expect(openCircle).toBeVisible();
  const results = page.getByRole("region", { name: "Circle results" });
  const resultsBox = await results.boundingBox();

  expect(loadingBox).not.toBeNull();
  expect(resultsBox).not.toBeNull();
  expect(Math.abs(resultsBox!.height - loadingBox!.height)).toBeLessThanOrEqual(1);
});

test("voice detail renders one stable work-loading region for local and remote discovery", async ({ page }) => {
  let releaseWorks: () => void = () => undefined;
  let releaseRemote: () => void = () => undefined;
  const worksGate = new Promise<void>((resolve) => {
    releaseWorks = resolve;
  });
  const remoteGate = new Promise<void>((resolve) => {
    releaseRemote = resolve;
  });
  await mockCreatorDetails(page);
  await page.route("**/api/voices/7/works*", async (route) => {
    await worksGate;
    await route.fulfill({ json: voiceWorksPageFixture() });
  });
  await page.route("**/api/voices/7/remote-matches*", async (route) => {
    await remoteGate;
    await route.fulfill({
      json: {
        personId: 7,
        remoteMatches: [],
        refresh: voiceCatalogRefreshFixture({ queries: ["Example Voice"] }),
      } satisfies ApiResponse<"getVoiceRemoteMatches">,
    });
  });

  await page.goto("/voices/00000001");
  await expect(page.getByRole("heading", { name: "Example Voice", exact: true })).toBeVisible();
  const loading = page.getByRole("status", { name: "Loading voice works" });
  await expect(loading).toHaveCount(1);

  releaseWorks();
  await expect(loading).toHaveCount(1);
  releaseRemote();
  await expect(page.getByText("No works match this view.", { exact: true })).toBeVisible();
  await expect(loading).toHaveCount(0);
});

test("voice detail keeps quiet actions, statistics, and the View sheet on mobile", async ({ page }) => {
  await mockCreatorDetails(page);
  await page.goto("/voices/00000001");

  await expect(page.getByRole("heading", { name: "Example Voice", exact: true })).toBeVisible();
  const summary = page.getByRole("region", { name: "Voice actor summary" });
  await expect(summary.getByText("Soft", { exact: true })).toBeVisible();
  const statistics = summary.getByRole("group", { name: "Voice actor statistics" });
  await expect(statistics).toBeVisible();
  await expect(statistics.getByRole("term")).toHaveText(["Works", "Local", "Remote", "Missing"]);
  await expect(statistics.getByRole("definition")).toHaveText(["5", "2", "1", "1"]);
  // The counts keep to one line.
  const statisticItems = statistics.locator(":scope > *");
  const statisticTops = await statisticItems.evaluateAll((elements) =>
    elements.map((element) => Math.round(element.getBoundingClientRect().top)),
  );
  expect(Math.max(...statisticTops) - Math.min(...statisticTops)).toBeLessThanOrEqual(4);

  // Personal actions stay quiet and the catalog management waits in More.
  const actions = summary.getByRole("group", { name: "Voice actor actions" });
  const moreActions = actions.getByRole("button", { name: "More voice actor actions" });
  await expect(moreActions).toHaveAttribute("aria-expanded", "false");
  await expect(actions.getByText("Favorite", { exact: true })).toBeHidden();
  await expect(actions.getByText("More", { exact: true })).toBeHidden();
  const actionMetrics = await actions.locator(":scope button[aria-label]").evaluateAll((elements) =>
    elements.map((element) => {
      // The visible control may be compact; the hit area extends to 44px on coarse pointers.
      const box = element.getBoundingClientRect();
      const hit = getComputedStyle(element, "::after");
      const extend = (value: string) => Math.max(0, -(Number.parseFloat(value) || 0));
      return {
        label: element.getAttribute("aria-label"),
        height: box.height + extend(hit.top) + extend(hit.bottom),
        width: box.width + extend(hit.left) + extend(hit.right),
        top: Math.round(box.top),
      };
    }),
  );
  expect(actionMetrics.map((metric) => metric.label)).toEqual([
    "Add favorite",
    "Subscribe",
    "Refresh",
    "More voice actor actions",
  ]);
  expect(actionMetrics.every((metric) => metric.height >= 44 && metric.width >= 44)).toBe(true);
  expect(
    Math.max(...actionMetrics.map((metric) => metric.top)) - Math.min(...actionMetrics.map((metric) => metric.top)),
  ).toBeLessThanOrEqual(1);
  // The counts lead the name and the personal tags follow it.
  const [statisticsBox, headingBox, tagBox] = await Promise.all([
    statistics.boundingBox(),
    summary.getByRole("heading", { name: "Example Voice", exact: true }).boundingBox(),
    summary.getByText("Soft", { exact: true }).boundingBox(),
  ]);
  expect(statisticsBox!.y + statisticsBox!.height).toBeLessThanOrEqual(headingBox!.y);
  expect(tagBox!.y).toBeGreaterThanOrEqual(headingBox!.y + headingBox!.height);

  await moreActions.click();
  const moreMenu = page.getByRole("menu", { name: "More voice actor actions" });
  await expect(moreMenu.getByRole("menuitem")).toHaveText([
    "Change cover…",
    /^Retry metadata/,
    "Sync catalog…",
    "Manage aliases",
  ]);
  await page.keyboard.press("Escape");
  await expect(moreMenu).toHaveCount(0);
  const refreshRequest = page.waitForRequest((request) => {
    if (new URL(request.url()).pathname !== "/api/voices/7/catalog/refresh" || request.method() !== "POST") {
      return false;
    }
    return (request.postDataJSON() as { catalogRefresh?: string }).catalogRefresh === "incremental";
  });
  await actions.getByRole("button", { name: "Refresh" }).click();
  expect((await refreshRequest).postDataJSON()).toEqual({ catalogRefresh: "incremental", metadataRefresh: "missing" });

  // Search, the order, the filter, and View share one row; Search opens its field above it.
  await expect(page.getByRole("textbox", { name: "Search voice works" })).toBeHidden();
  await page.getByRole("button", { name: "Search", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Search voice works" })).toBeFocused();
  await expect(page.getByRole("button", { name: "Sort: Release date" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Voice work availability:/ })).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: /works$/ })).toHaveCount(0);
  await expect(page.getByRole("navigation", { name: "Pages" })).toHaveCount(0);

  await page.getByRole("button", { name: "View", exact: true }).click();
  const viewSheet = page.getByRole("dialog", { name: "View" });
  await expect(viewSheet).toBeVisible();
  await viewSheet.getByRole("radio", { name: "2 columns" }).click();
  await expect(viewSheet.getByRole("radio", { name: "2 columns" })).toHaveAttribute("aria-checked", "true");
  await expect(viewSheet.getByRole("radiogroup", { name: "Cards" }).getByRole("radio")).toHaveText([
    "Full",
    "Simple",
    "Compact",
    "Mini",
  ]);
  await viewSheet.getByRole("radio", { name: "96 per page" }).click();
  await expect(viewSheet.getByRole("radio", { name: "96 per page" })).toHaveAttribute("aria-checked", "true");
  await viewSheet.getByRole("button", { name: "Select works" }).click();
  await expect(viewSheet).toHaveCount(0);
  await expect(page.getByRole("button", { name: "View, selecting works" })).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test("@desktop voice detail keeps labeled quiet actions and inline work controls", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockCreatorDetails(page);
  await page.goto("/voices/00000001");

  const actions = page.getByRole("group", { name: "Voice actor actions" });
  await expect(actions.getByText("Favorite", { exact: true })).toBeVisible();
  await expect(actions.getByText("More", { exact: true })).toBeVisible();
  await expect(actions.getByRole("button", { name: "Retry metadata" })).toHaveCount(0);
  // Opening More with a click keeps the button's size and highlights no item until the keyboard moves focus.
  const moreActions = actions.getByRole("button", { name: "More voice actor actions" });
  const closedBox = await moreActions.boundingBox();
  await moreActions.click();
  const firstItem = page.getByRole("menu", { name: "More voice actor actions" }).getByRole("menuitem").first();
  await expect(firstItem).toBeFocused();
  expect(await moreActions.boundingBox()).toEqual(closedBox);
  await page.mouse.move(0, 0);
  await expect(firstItem).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("textbox", { name: "Search voice works" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Voice work availability:/ })).toBeVisible();
  await expect(page.getByRole("button", { name: "View", exact: true })).toBeVisible();
  // The summary states the work count, and results that fit one page show no caption or page bar.
  await expect(page.getByRole("status").filter({ hasText: /^\d+ works$/ })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Next page" })).toHaveCount(0);
});

test("@desktop voice detail orders its works and switches card modes like the Library", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockCreatorDetails(page);
  const voiceWork = (index: number, title: string, releaseDate: string, sales: number) =>
    voiceKnownWorkFixture({
      workId: 20 + index,
      primaryCode: `RJ0000001${index}`,
      title,
      releaseDate,
      sales,
      local: true,
    });
  const works = [
    voiceWork(0, "Beta work", "2026-03-01", 300),
    voiceWork(1, "Alpha work", "2026-01-01", 100),
    voiceWork(2, "Gamma work", "2026-02-01", 200),
  ];
  // The server orders the works; this stand-in orders by the requested fact.
  await page.route("**/api/voices/7/works*", (route) => {
    const params = new URL(route.request().url()).searchParams;
    const fact = (work: (typeof works)[number]) =>
      params.get("sort") === "title" ? work.title : (work.releaseDate ?? "");
    const sign = params.get("direction") === "asc" ? 1 : -1;
    return route.fulfill({
      json: voiceWorksPageFixture([...works].sort((left, right) => sign * fact(left).localeCompare(fact(right)))),
    });
  });
  await page.goto("/voices/00000001");

  const titles = page.getByTestId("work-card").getByRole("heading");
  // Newest release first is the default order.
  await expect(titles).toHaveText(["Beta work", "Gamma work", "Alpha work"]);

  await page.getByRole("button", { name: "Sort: Release date" }).click();
  await page.getByRole("menu", { name: "Sort" }).getByRole("menuitemradio", { name: "Title" }).click();
  await expect(titles).toHaveText(["Gamma work", "Beta work", "Alpha work"]);
  await page.getByRole("button", { name: "Descending", exact: true }).click();
  await expect(titles).toHaveText(["Alpha work", "Beta work", "Gamma work"]);

  await page.getByRole("button", { name: "View", exact: true }).click();
  const display = page.getByRole("dialog", { name: "View" });
  await expect(display.getByRole("radiogroup", { name: "Items per page" }).getByRole("radio")).toHaveText([
    "24",
    "48",
    "96",
  ]);
  await display.getByRole("radio", { name: "Mini cards with the cover and title only" }).click();
  await expect(page.getByTestId("work-card").first()).toHaveAttribute("data-card-layout", "cover");

  // The order stays chosen for the next visit and for every voice actor.
  await page.reload();
  await expect(page.getByRole("button", { name: "Sort: Title" })).toBeVisible();
  await expect(titles).toHaveText(["Alpha work", "Beta work", "Gamma work"]);
});

test("@desktop voice detail reads its works one server page at a time", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockCreatorDetails(page);
  const requests: Record<string, string>[] = [];
  await page.route("**/api/voices/7/works*", (route) => {
    const params = new URL(route.request().url()).searchParams;
    requests.push(Object.fromEntries(params));
    const requestedPage = Number(params.get("page"));
    const filtered = params.has("q") || params.has("availability");
    return route.fulfill({
      json: voiceWorksPageFixture(
        [
          voiceKnownWorkFixture({
            workId: 30 + requestedPage,
            primaryCode: `RJ0000002${requestedPage}`,
            title: filtered ? "Filtered work" : `Page ${requestedPage} work`,
          }),
        ],
        { page: requestedPage, total: filtered ? 1 : 60 },
      ),
    });
  });
  await page.goto("/voices/00000001");

  const titles = page.getByTestId("work-card").getByRole("heading");
  await expect(titles).toHaveText(["Page 1 work"]);
  expect(requests.at(-1)).toEqual({ page: "1", pageSize: "24" });

  const pagination = page.getByRole("navigation", { name: "Pages", exact: true });
  await pagination.getByRole("button", { name: "Page 3", exact: true }).click();
  await expect(titles).toHaveText(["Page 3 work"]);
  expect(requests.at(-1)).toEqual({ page: "3", pageSize: "24" });

  // A filter or search returns to the first page of the narrowed works.
  await page.getByRole("button", { name: "Voice work availability: All works" }).click();
  await page.getByRole("menuitemradio", { name: "Local", exact: true }).click();
  await expect(titles).toHaveText(["Filtered work"]);
  expect(requests.at(-1)).toEqual({ page: "1", pageSize: "24", availability: "local" });
  await page.getByRole("textbox", { name: "Search voice works" }).fill("  filtered ");
  await expect.poll(() => requests.at(-1)).toEqual({ page: "1", pageSize: "24", availability: "local", q: "filtered" });
});

test("circle detail keeps availability and quiet actions compact on mobile", async ({ page }) => {
  await mockCreatorDetails(page);
  await page.goto("/circles/RG09999");

  await expect(page.getByRole("heading", { name: "Example Circle", exact: true })).toBeVisible();
  const summary = page.getByRole("region", { name: "Circle summary" });
  const catalogCounts = summary.getByRole("group", { name: "Catalog availability" });
  // The Works tab states the catalog's size; the summary leaves out zero counts.
  await expect(catalogCounts.getByRole("term")).toHaveText(["Local", "Unavailable"]);
  await expect(catalogCounts.getByRole("definition")).toHaveText(["1", "1"]);
  await expect(catalogCounts.getByRole("button")).toHaveCount(0);
  // The sync time is a detail of the Refresh button.
  await expect(summary.getByText("Catalog synced", { exact: false })).toHaveCount(0);
  const actions = summary.getByRole("group", { name: "Circle actions" });
  await expect(actions.getByRole("button", { name: "Remove favorite" })).toHaveAttribute("aria-pressed", "true");
  await expect(actions.getByText("Favorite", { exact: true })).toBeHidden();
  await expect(actions.getByText("More", { exact: true })).toBeHidden();
  const dlsiteLink = summary.getByRole("link", { name: "Open DLsite for RG09999" });
  await expect(dlsiteLink).toBeVisible();
  await expect(dlsiteLink).toContainText("RG09999");
  await expect(dlsiteLink).toHaveAttribute(
    "href",
    "https://www.dlsite.com/maniax/circle/profile/=/maker_id/RG09999.html",
  );
  await expect(dlsiteLink).toHaveAttribute("target", "_blank");
  await expect(dlsiteLink).toHaveAttribute("rel", "noreferrer");
  const codeAndTitle = await Promise.all([
    dlsiteLink.boundingBox(),
    summary.getByRole("heading", { name: "Example Circle", exact: true }).boundingBox(),
  ]);
  expect(codeAndTitle[0]).not.toBeNull();
  expect(codeAndTitle[1]).not.toBeNull();
  expect(codeAndTitle[0]!.y).toBeLessThan(codeAndTitle[1]!.y);
  // The counts follow the code on its line.
  const countsBox = await catalogCounts.boundingBox();
  expect(countsBox!.x).toBeGreaterThan(codeAndTitle[0]!.x + codeAndTitle[0]!.width);
  expect(
    Math.abs(countsBox!.y + countsBox!.height / 2 - (codeAndTitle[0]!.y + codeAndTitle[0]!.height / 2)),
  ).toBeLessThanOrEqual(4);
  await expect(actions.getByRole("button", { name: "More circle actions" })).toHaveAttribute("aria-expanded", "false");
  const actionMetrics = await actions.locator(":scope button[aria-label]").evaluateAll((elements) =>
    elements.map((element) => {
      // The visible control may be compact; the hit area extends to 44px on coarse pointers.
      const box = element.getBoundingClientRect();
      const hit = getComputedStyle(element, "::after");
      const extend = (value: string) => Math.max(0, -(Number.parseFloat(value) || 0));
      return {
        label: element.getAttribute("aria-label"),
        height: box.height + extend(hit.top) + extend(hit.bottom),
        width: box.width + extend(hit.left) + extend(hit.right),
        top: Math.round(box.top),
      };
    }),
  );
  expect(actionMetrics.map((metric) => metric.label)).toEqual([
    "Remove favorite",
    "Subscribe",
    "Refresh",
    "More circle actions",
  ]);
  await expect(actions.getByRole("button", { name: "Refresh" })).toHaveAttribute("title", /^Catalog synced /);
  expect(actionMetrics.every((metric) => metric.height >= 44 && metric.width >= 44)).toBe(true);
  expect(
    Math.max(...actionMetrics.map((metric) => metric.top)) - Math.min(...actionMetrics.map((metric) => metric.top)),
  ).toBeLessThanOrEqual(1);
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  // The rest of catalog management waits in More; the sync opens its options here with this circle filled in.
  const catalogSyncs: unknown[] = [];
  await page.route("**/api/workflow-presets", (route) => route.fulfill({ json: [circleCatalogSyncPreset] }));
  await page.route("**/api/workflow-presets/circle_catalog_sync/runs", async (route) => {
    catalogSyncs.push((route.request().postDataJSON() as { inputs: unknown }).inputs);
    await route.fulfill({
      status: 202,
      json: { runId: 82, status: "queued", workflowCode: "circle_catalog_sync", tagName: "", inputs: {} },
    });
  });
  await actions.getByRole("button", { name: "More circle actions" }).click();
  const moreMenu = page.getByRole("menu", { name: "More circle actions" });
  await expect(moreMenu.getByRole("menuitem")).toHaveText(["Change cover…", /^Retry metadata/, "Sync catalog…"]);
  await moreMenu.getByRole("menuitem", { name: "Sync catalog…" }).click();
  const dialog = page.getByRole("dialog", { name: "Sync a circle catalog" });
  await expect(dialog.getByLabel("Circle ID")).toHaveValue("RG09999");
  await dialog.getByRole("button", { name: "Run", exact: true }).click();
  await expect.poll(() => catalogSyncs).toHaveLength(1);
  expect(catalogSyncs[0]).toMatchObject({ circleId: "RG09999" });
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText("Catalog sync queued as run #82.", { exact: true })).toBeVisible();
  await expect(page).toHaveURL(/\/circles\/RG09999$/);
});

test("circle detail shows a chosen work's cover until the latest work is restored", async ({ page }) => {
  const chosenCoverUrl = "/api/assets/covers/RJ00000003.png";
  const coverRequests: string[] = [];
  await mockCreatorDetails(page, {
    circleWorks: [{ ...circleCatalogWorks[0], coverUrl: chosenCoverUrl }, circleCatalogWorks[1]],
  });
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname.startsWith("/api/assets/covers/")) {
      await route.fulfill({
        contentType: "image/png",
        body: Buffer.from(
          "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
          "base64",
        ),
      });
      return;
    }
    if (url.pathname === "/api/circles/RG09999/user-state" && route.request().method() === "PATCH") {
      const { coverPrimaryCode } = route.request().postDataJSON() as { coverPrimaryCode: string };
      coverRequests.push(coverPrimaryCode);
      await route.fulfill({
        json: {
          ...circle,
          cover: coverPrimaryCode
            ? { primaryCode: coverPrimaryCode, coverUrl: chosenCoverUrl, custom: true }
            : { primaryCode: latestWork.primaryCode, coverUrl: latestWork.coverUrl, custom: false },
        } satisfies CircleSummary,
      });
      return;
    }
    await route.fallback();
  });
  await page.goto("/circles/RG09999");

  const summary = page.getByRole("region", { name: "Circle summary" });
  const openCoverDialog = async () => {
    await summary.getByRole("button", { name: "More circle actions" }).click();
    await page.getByRole("menuitem", { name: "Change cover…" }).click();
    return page.getByRole("dialog", { name: "Change cover" });
  };

  let dialog = await openCoverDialog();
  const latestChoice = dialog.getByRole("button", { name: /^Latest work/ });
  const workChoice = dialog.getByRole("button", { name: "Use the cover of RJ00000003 Example Circle Work" });
  await expect(latestChoice).toHaveAttribute("aria-pressed", "true");
  await expect(workChoice).toHaveAttribute("aria-pressed", "false");
  await expect(
    dialog.getByRole("button", { name: "Use the cover of RJ00000004 Example Catalog-only Work" }),
  ).toBeDisabled();
  await workChoice.click();
  await expect(dialog).toHaveCount(0);
  await expect(summary.locator('img[src*="RJ00000003.png"]').first()).toBeVisible();

  dialog = await openCoverDialog();
  await expect(workChoice).toHaveAttribute("aria-pressed", "true");
  await expect(latestChoice).toHaveAttribute("aria-pressed", "false");
  await latestChoice.click();
  await expect(dialog).toHaveCount(0);
  await expect(summary.locator('img[src*="RJ00000000.png"]').first()).toBeVisible();
  expect(coverRequests).toEqual(["RJ00000003", ""]);
});

test("mobile circle detail opens search from its icon, keeps the filter on show, and moves display options into the View sheet", async ({
  page,
}) => {
  await mockCreatorDetails(page);
  await page.goto("/circles/RG09999");

  await expect(page.getByRole("heading", { name: "Example Circle", exact: true })).toBeVisible();
  await expect(page.getByTestId("work-card").first()).toBeVisible();
  await expect(page.getByRole("button", { name: "More circle actions" })).toBeVisible();
  const search = page.getByRole("textbox", { name: "Search catalog works" });
  await expect(search).toBeHidden();
  await page.getByRole("button", { name: "Search", exact: true }).click();
  await expect(search).toBeFocused();

  await page.getByRole("button", { name: "Catalog availability filter: All works" }).click();
  await page.getByRole("menuitemradio", { name: "Unavailable", exact: true }).click();
  await expect(page.getByRole("button", { name: "Catalog availability filter: Unavailable" })).toBeVisible();

  await page.getByRole("button", { name: "View", exact: true }).click();
  const viewSheet = page.getByRole("dialog", { name: "View" });
  await expect(viewSheet).toBeVisible();
  await expect(viewSheet.getByRole("radio", { name: "1 column" })).toHaveText("1");
  await expect(viewSheet.getByRole("radio", { name: "2 columns" })).toHaveText("2");
  await viewSheet.getByRole("radio", { name: "2 columns" }).click();
  await expect(viewSheet.getByRole("radio", { name: "2 columns" })).toHaveAttribute("aria-checked", "true");
  await viewSheet.getByRole("button", { name: "Select works" }).click();
  await expect(viewSheet).toHaveCount(0);
  await page.getByRole("button", { name: "View, selecting works" }).click();
  await expect(
    page.getByRole("dialog", { name: "View" }).getByRole("button", { name: "Cancel selection" }),
  ).toBeVisible();
  await page.getByRole("dialog", { name: "View" }).getByRole("button", { name: "Close" }).click();

  const dialogMetrics = await page
    .getByTestId("work-card")
    .first()
    .evaluate(() => ({
      width: document.documentElement.scrollWidth,
      viewport: window.innerWidth,
    }));
  expect(dialogMetrics.width).toBeLessThanOrEqual(dialogMetrics.viewport);
});

test("mobile circle series combines its selected row, DLsite link, and sheet control", async ({ page }) => {
  await mockCreatorDetails(page, { circleSeries });
  await page.goto("/circles/RG09999/series/SRI0999999999");

  const chooseSeries = page.getByRole("button", { name: "Series", exact: true }).first();
  await expect(chooseSeries).toContainText("Example Circle Series");
  await expect(
    page.locator('a[aria-label="Open DLsite"][href="https://example.invalid/series/example-circle-series"]'),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "Series", exact: true })).toHaveCount(2);
  await expect(page.getByText("Second Circle Series", { exact: true }).filter({ visible: true })).toHaveCount(0);

  await chooseSeries.click();
  const seriesDialog = page.getByRole("dialog", { name: "Series" });
  await expect(seriesDialog).toBeVisible();
  await expect(seriesDialog.getByText("All series", { exact: true })).toBeVisible();
  await expect(seriesDialog.getByText("Example Circle Series", { exact: true })).toBeVisible();
  await expect(seriesDialog.getByText("Second Circle Series", { exact: true })).toBeVisible();

  await seriesDialog.getByText("Second Circle Series", { exact: true }).click();
  await expect(seriesDialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/circles\/RG09999\/series\/SRI0888888888$/);
  await expect(page.getByRole("button", { name: "Series", exact: true }).first()).toContainText("Second Circle Series");
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test("circle work card tags open a local Library search", async ({ page }) => {
  await mockCreatorDetails(page, {
    circleWorks: [
      {
        ...circleCatalogWorks[0],
        tags: ["Example tag"],
        userTags: [{ id: 1, name: "Personal tag", color: "" }],
      },
    ],
  });

  await showFullWorkCards(page);
  await page.goto("/circles/RG09999");
  await page.getByRole("button", { name: "Example tag", exact: true }).click();
  await expect(page).toHaveURL(/\/\?q=tag%3A%22Example\+tag%22$/);

  await page.goto("/circles/RG09999");
  await page.getByRole("button", { name: "Personal tag", exact: true }).click();
  await expect(page).toHaveURL(/\/\?q=mytag%3A%22Personal\+tag%22$/);
});

test("@desktop circle detail keeps a frameless summary, one-line statistics, and source-aware return", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.addInitScript(() => {
    window.history.replaceState({ returnTo: "/", returnLabel: "Back to library" }, "", window.location.href);
  });
  await mockCreatorDetails(page);
  await page.goto("/circles/RG09999");

  await expect(page.getByRole("button", { name: "Back to library", exact: true })).toBeVisible();
  const summary = page.getByRole("region", { name: "Circle summary" });
  await expect(summary).toBeVisible();
  const catalogCounts = summary.getByRole("group", { name: "Catalog availability" });
  await expect(catalogCounts.getByRole("definition")).toHaveText(["1", "1"]);
  // The summary draws no frame, and its statistics share one line.
  const layout = await summary.evaluate((element) => {
    const counts = element.querySelector('[aria-label="Catalog availability"]');
    const tops = Array.from(counts?.children ?? []).map((item) => Math.round(item.getBoundingClientRect().top));
    return {
      border: getComputedStyle(element).borderTopWidth,
      rows: new Set(tops).size,
    };
  });
  expect(layout.border).toBe("0px");
  expect(layout.rows).toBe(1);

  const actions = summary.getByRole("group", { name: "Circle actions" });
  await expect(actions.getByText("Favorite", { exact: true })).toBeVisible();
  await expect(actions.getByText("More", { exact: true })).toBeVisible();
  await expect(actions.getByText("DLsite", { exact: true })).toHaveCount(0);
  const dlsiteLink = summary.getByRole("link", { name: "Open DLsite for RG09999" });
  await expect(dlsiteLink).toBeVisible();
  await expect(dlsiteLink).toContainText("RG09999");
  const actionOrder = await actions
    .locator(":scope button[aria-label]")
    .evaluateAll((elements) => elements.map((element) => element.getAttribute("aria-label")));
  expect(actionOrder).toEqual(["Remove favorite", "Subscribe", "Refresh", "More circle actions"]);
  await expect(actions.getByText("Refresh", { exact: true })).toBeVisible();
  // Wide layouts set the actions at the top right, beside the name rather than below it.
  const [headingBox, actionsBox] = await Promise.all([
    summary.getByRole("heading", { name: "Example Circle", exact: true }).boundingBox(),
    actions.boundingBox(),
  ]);
  expect(actionsBox!.x).toBeGreaterThan(headingBox!.x + headingBox!.width);
  expect(actionsBox!.y).toBeLessThan(headingBox!.y + headingBox!.height);

  // The toolbar holds the view tabs, search, order, filter, and View; the Works tab states the count.
  await expect(page.getByRole("textbox", { name: "Search catalog works" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Sort: Release date" })).toBeVisible();
  await expect(page.getByRole("button", { name: "View", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Select" })).toHaveCount(0);
  await expect(page.getByRole("status").filter({ hasText: /^\d+ works$/ })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Next page" })).toHaveCount(0);

  await page.getByRole("button", { name: "Catalog availability filter" }).click();
  await page.getByRole("menuitemradio", { name: "Unavailable", exact: true }).click();
  // The summary counts describe the whole catalog, whatever the works below are filtered to.
  await expect(catalogCounts.getByRole("definition")).toHaveText(["1", "1"]);
  await expect(page.getByRole("button", { name: "More circle actions" })).toBeVisible();
});

test("@desktop circle detail orders its works and switches card modes like the Library", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockCreatorDetails(page);
  await page.goto("/circles/RG09999");
  await expect(page.getByTestId("work-card").first()).toBeVisible();

  const circleRequest = (expected: Record<string, string | null>) =>
    page.waitForRequest((request) => {
      const url = new URL(request.url());
      return (
        url.pathname === "/api/circles/RG09999" &&
        Object.entries(expected).every(([key, value]) => url.searchParams.get(key) === value)
      );
    });

  // Newest release first is the default, so the request names no order.
  const salesRequest = circleRequest({ sort: "sales", direction: null });
  await page.getByRole("button", { name: "Sort: Release date" }).click();
  const sortDialog = page.getByRole("menu", { name: "Sort" });
  await expect(sortDialog.getByRole("menuitemradio")).toHaveText(["Release date", "Code", "Title", "Rating", "Sales"]);
  await sortDialog.getByRole("menuitemradio", { name: "Sales" }).click();
  await salesRequest;

  const ascendingRequest = circleRequest({ sort: "sales", direction: "asc" });
  await page.getByRole("button", { name: "Descending", exact: true }).click();
  await ascendingRequest;

  await page.getByRole("button", { name: "View", exact: true }).click();
  const display = page.getByRole("dialog", { name: "View" });
  await expect(display.getByRole("radiogroup", { name: "Items per page" }).getByRole("radio")).toHaveText([
    "24",
    "48",
    "96",
  ]);
  // A card mode starts from automatic columns and its own page size.
  const miniPageRequest = circleRequest({ pageSize: "48" });
  await display.getByRole("radio", { name: "Mini cards with the cover and title only" }).click();
  await miniPageRequest;
  await expect(page.getByTestId("work-card").first()).toHaveAttribute("data-card-layout", "cover");
  await expect(display.getByRole("radio", { name: "Automatic columns" })).toHaveAttribute("aria-checked", "true");
  await display.getByRole("radio", { name: "Compact cards with fewer details" }).click();
  await expect(page.getByTestId("work-card").first()).toHaveAttribute("data-card-layout", "tile");
  await expect(display.getByRole("radio", { name: "24 per page" })).toHaveAttribute("aria-checked", "true");
  const largePageRequest = circleRequest({ pageSize: "96" });
  await display.getByRole("radio", { name: "96 per page" }).click();
  await largePageRequest;

  // The order and page size stay chosen for the next visit.
  const restoredRequest = circleRequest({ sort: "sales", direction: "asc", pageSize: "96" });
  await page.reload();
  await restoredRequest;
  await expect(page.getByRole("button", { name: "Sort: Sales" })).toBeVisible();

  // The series overview lists series, so it offers no order.
  await page.getByRole("button", { name: /^Series/ }).click();
  await expect(page).toHaveURL(/\/circles\/RG09999\/series$/);
  await expect(page.getByRole("button", { name: /^Sort:/ })).toHaveCount(0);
});

test("mobile circle detail keeps the order on show and card modes in the View sheet", async ({ page }) => {
  await mockCreatorDetails(page);
  await page.goto("/circles/RG09999");
  await expect(page.getByTestId("work-card").first()).toBeVisible();

  const titleRequest = page.waitForRequest((request) => {
    const url = new URL(request.url());
    return url.pathname === "/api/circles/RG09999" && url.searchParams.get("sort") === "title";
  });
  await page.getByRole("button", { name: "Sort: Release date" }).click();
  await page.getByRole("menu", { name: "Sort" }).getByRole("menuitemradio", { name: "Title" }).click();
  await titleRequest;
  await expect(page.getByRole("button", { name: "Sort: Title" })).toBeVisible();

  await page.getByRole("button", { name: "View", exact: true }).click();
  const viewSheet = page.getByRole("dialog", { name: "View" });
  await expect(viewSheet.getByRole("radiogroup", { name: "Cards" }).getByRole("radio")).toHaveText([
    "Full",
    "Simple",
    "Compact",
    "Mini",
  ]);
  await viewSheet.getByRole("radio", { name: "Compact cards with fewer details" }).click();
  await expect(page.getByTestId("work-card").first()).toHaveAttribute("data-card-layout", "row");
  await viewSheet.getByRole("radio", { name: "96 per page" }).click();
  await expect(viewSheet.getByRole("radio", { name: "96 per page" })).toHaveAttribute("aria-checked", "true");
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test("mobile circle detail returns to the circle list entry that opened it", async ({ page }) => {
  await mockCreatorDetails(page);
  await page.goto("/circles?q=Example&page=2&pageSize=24");

  await page.getByRole("button", { name: "Open Example Circle" }).click();
  await expect(page).toHaveURL(/\/circles\/RG09999$/);
  await expect(page.getByRole("heading", { name: "Example Circle", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Back to circles", exact: true }).click();
  await expect(page).toHaveURL(/\/circles\?q=Example&page=2&pageSize=24$/);
  const header = page.locator("header");
  await expect(header.getByRole("searchbox", { name: "Search circles" })).toHaveValue("Example");

  // The list stays mounted behind a detail page and keeps its search out of that page's header.
  const openSearch = header.getByRole("button", { name: "Search", exact: true });
  await header.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(openSearch).toBeVisible();
  await page.getByRole("button", { name: "Open Example Circle" }).click();
  await expect(header.getByRole("button", { name: "Back to circles", exact: true })).toBeVisible();
  await expect(openSearch).toHaveCount(0);
  await page.getByRole("button", { name: "Back to circles", exact: true }).click();
  await expect(openSearch).toBeVisible();
  await expect(page.locator("footer").getByRole("button", { name: "Circles", exact: true })).toBeVisible();
});

test("mobile circle Back returns to its source and the active tab returns to the retained circle list", async ({
  page,
}) => {
  await mockCreatorDetails(page);
  await page.goto("/circles?q=Example&page=2&pageSize=24");
  await expect(page.getByRole("button", { name: "Open Example Circle" })).toBeVisible();

  const libraryTab = page.locator("footer").getByRole("button", { name: "Library", exact: true });
  await libraryTab.click();
  await expect(page).toHaveURL(/\/$/);

  await page.evaluate(() => {
    window.history.pushState({ returnTo: "/", returnLabel: "Back to library" }, "", "/circles/RG09999");
    window.dispatchEvent(new Event("kikoto:navigation"));
  });
  await expect(page.getByRole("heading", { name: "Example Circle", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Back to library", exact: true }).click();
  await expect(page).toHaveURL(/\/$/);
  const circlesTab = page.locator("footer").getByRole("button", { name: "Circles", exact: true });
  await circlesTab.click();
  await expect(page.getByRole("heading", { name: "Example Circle", exact: true })).toBeVisible();
  await circlesTab.click();
  await expect(page).toHaveURL(/\/circles\?q=Example&page=2&pageSize=24$/);

  await libraryTab.click();
  await expect(page).toHaveURL(/\/$/);
  await page.locator("footer").getByRole("button", { name: "Circles", exact: true }).click();
  await expect(page).toHaveURL(/\/circles\?q=Example&page=2&pageSize=24$/);
  await expect(page.locator("footer").getByRole("button", { name: "Circles", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Back to circles", exact: true })).toHaveCount(0);
});

test("a mobile sheet stays in the visual viewport and closes on a downward swipe", async ({ page }) => {
  await page.setViewportSize({ width: 412, height: 915 });
  await mockCreatorDetails(page);
  await page.goto("/circles/RG09999");

  await page.getByRole("button", { name: "View", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "View" });
  await expect(dialog).toBeVisible();
  await expect(dialog).toHaveAttribute("data-mobile-sheet");
  await expect(dialog).toHaveAttribute("data-state", "open");

  await page.setViewportSize({ width: 412, height: 430 });
  await expect
    .poll(async () => {
      const box = await dialog.boundingBox();
      return box ? box.y + box.height <= 430 : false;
    })
    .toBe(true);
  await expect(dialog.getByRole("button", { name: "Close", exact: true })).toBeVisible();

  const handleBox = await dialog.locator("[data-mobile-sheet-handle]").boundingBox();
  expect(handleBox).not.toBeNull();
  await page.mouse.move(handleBox!.x + handleBox!.width / 2, handleBox!.y + handleBox!.height / 2);
  await page.mouse.down();
  await page.mouse.move(handleBox!.x + handleBox!.width / 2, handleBox!.y + handleBox!.height / 2 + 140, {
    steps: 4,
  });
  await page.mouse.up();
  await expect(dialog).toHaveCount(0);
});

test("a tall mobile sheet stays below the top safe area and leaves a strip that dismisses it", async ({ page }) => {
  const safeAreaTop = 59;
  await page.setViewportSize({ width: 412, height: 360 });
  await mockCreatorDetails(page);
  await page.goto("/circles/RG09999");
  await page.addStyleTag({ content: `:root { --safe-area-top: ${safeAreaTop}px !important; }` });

  await page.getByRole("button", { name: "View", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "View" });
  await expect(dialog).toHaveAttribute("data-state", "open");

  // The View options are taller than this viewport, so the settled sheet reaches its height cap.
  await expect.poll(async () => (await dialog.boundingBox())?.y ?? 0).toBeCloseTo(safeAreaTop + 40, 0);
  const handleBox = await dialog.locator("[data-mobile-sheet-handle]").boundingBox();
  expect(handleBox).not.toBeNull();
  expect(handleBox!.y).toBeGreaterThan(safeAreaTop + 24);

  await page.mouse.click(handleBox!.x + handleBox!.width / 2, safeAreaTop + 20);
  await expect(dialog).toHaveCount(0);
});
