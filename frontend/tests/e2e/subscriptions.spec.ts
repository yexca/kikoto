import { expect, test, type Page } from "@playwright/test";

import {
  authenticatedStateFixture,
  circleCatalogWorkFixture,
  circleDetailFixture,
  circleSummaryFixture,
  creatorSubscriptionFixture,
  intervalScheduleFixture,
  librarySourceFixture,
  releaseFeedFamilyFixture,
  releaseFeedPageFixture,
  rolePermissions,
  runtimeSettingsFixture,
  subscriptionLookupFixture,
  subscriptionViewFixture,
  workFixture,
  workflowRunDetailFixture,
  workflowRunFixture,
  workflowStatusFixture,
  type ApiErrorBody,
} from "./fixtures/api";
import type {
  CreatorSubscriptionLookup,
  IntervalSchedule,
  RankingItem,
  RankingList,
  RankingOrder,
  RankingOverview,
  RankingPage,
  RankingRefreshRun,
  RankingSnapshotRef,
  RankingTimeline,
  RankingVariant,
  RecommendationEventInput,
  ReleaseFeedPage,
  ShownWorksActionResult,
  WorkflowRun,
  WorkflowRunDetail,
} from "../../src/lib/api";
import type { ForYouColumn, ForYouDraw, ForYouDrawRequest } from "../../src/lib/forYouApi";
import { syntheticWorkCode } from "../../src/test-support/workCode";

type SubscriptionServer = {
  feed?: ReleaseFeedPage;
  lookup?: CreatorSubscriptionLookup;
  demo?: boolean;
  /** The signed-in account's permissions; an administrator when absent. */
  permissions?: string[];
  rankings?: RankingOverview;
  /** The runs a ranking refresh queues. */
  refreshRuns?: RankingRefreshRun[];
  /** The subscription refresh schedule. */
  schedule?: IntervalSchedule;
  /** The newest run of each workflow, as the run list answers by workflow code. */
  workflowRuns?: Record<string, WorkflowRun>;
  /**
   * Ranking pages by `<list>:<compare>` for the latest order and `<list>@<at>` for history,
   * where `<list>` is the list id, followed by `~<release>/<sort>` for an order other than the default.
   */
  rankingPages?: Record<string, RankingPage>;
  /** Snapshot timelines by list id. */
  timelines?: Record<string, RankingSnapshotRef[]>;
  /** What an action on the shown works answers, by path, such as `/api/rankings/1/metadata-sync`. */
  pageActions?: Record<string, ShownWorksActionResult>;
  /** Workflow runs by id, read again each time the page follows one. */
  runs?: Record<string, WorkflowRunDetail>;
  /** The For you draw requests; each answer names its draw number in the work titles. */
  forYouDraws?: ForYouDrawRequest[];
  /** How many works a For you column draws; one when absent. */
  forYouWorks?: number;
  /** Holds back the answer to a For you draw until it resolves. */
  forYouGate?: Promise<void>;
  /** The server records a For you draw itself, as one before API level 3 does. */
  recordsForYouDraws?: boolean;
  /** The recommendation events reported. */
  recommendationEvents?: RecommendationEventInput[];
  requests: Array<{ method: string; path: string; body: unknown }>;
  feedQueries: string[];
};

const DLSITE_ORDERS: RankingOrder[] = [
  { releaseWindow: "", sort: "" },
  { releaseWindow: "30d", sort: "" },
  { releaseWindow: "", sort: "sale" },
  { releaseWindow: "30d", sort: "sale" },
];

/** A list's orders, numbered after it; `unseen` names the unread ones as `<release>/<sort>`. */
function rankingVariantsFixture(listId: number, period: RankingList["period"], unseen: string[]): RankingVariant[] {
  const orders =
    period === "year" || period === "total" ? DLSITE_ORDERS.filter((order) => !order.releaseWindow) : DLSITE_ORDERS;
  return orders.map((order, index) => ({
    ...order,
    id: listId * 10 + index,
    lastPulledAt: "2026-10-14 09:00:00",
    lastChangedAt: "2026-10-14 09:00:00",
    lastStatus: "succeeded",
    unseen: unseen.includes(`${order.releaseWindow}/${order.sort}`),
  }));
}

function rankingListFixture(patch: Partial<RankingList> & { unseen?: string[] } = {}): RankingList {
  const { unseen = ["/"], ...rest } = patch;
  const id = rest.id ?? 1;
  const period = rest.period ?? "day";
  return {
    id,
    provider: "dlsite",
    sourceId: null,
    sourceName: "",
    sourceAvailable: true,
    period,
    year: 0,
    depth: 100,
    enabled: true,
    autoRefresh: true,
    refreshIntervalMinutes: 60,
    nextPullAt: "2026-10-14 10:00:00",
    pullRequested: false,
    finalAt: null,
    followCurrentYear: true,
    lastPulledAt: "2026-10-14 09:00:00",
    lastStatus: "succeeded",
    variants: rankingVariantsFixture(id, period, unseen),
    ...rest,
  };
}

function rankingItemFixture(ordinal: number, rank: number, change: RankingItem["change"]): RankingItem {
  const code = syntheticWorkCode("RJ", ordinal);
  return {
    rank,
    code,
    change,
    firstSeenAt: "2026-10-12 09:00:00",
    streakStartedAt: "2026-10-12 09:00:00",
    bestRank: rank,
    appearances: 2,
    work: null,
    inLibrary: false,
    watched: false,
    fallback: { code, title: `Example Work ${ordinal}`, circle: "Example Circle 1", coverUrl: "", dlsiteUrl: "" },
  };
}

function rankingSnapshotFixture(id: number, pulledAt: string, confirmedUntil = pulledAt): RankingSnapshotRef {
  return { id, pulledAt, confirmedUntil };
}

function rankingOverviewFixture(patch: Partial<RankingOverview> = {}): RankingOverview {
  return {
    lists: [],
    workflows: [
      { code: "dlsite_popular_collection", nextRunAt: null, latestRun: null },
      { code: "remote_popular_collection", nextRunAt: null, latestRun: null },
    ],
    retention: { fullDays: 30, dailyDays: 365 },
    currentYear: 2026,
    timeZone: "UTC",
    timeZoneFollowsDevice: false,
    demo: false,
    ...patch,
  };
}

function rankingPageFixture(
  list: RankingList,
  baseline: RankingPage["baseline"],
  items: RankingItem[],
  patch: Partial<RankingPage> = {},
): RankingPage {
  const dropped = [
    {
      code: syntheticWorkCode("RJ", 9),
      previousRank: 3,
      work: null,
      inLibrary: false,
      watched: false,
      watchTarget: null,
      fallback: { code: syntheticWorkCode("RJ", 9), title: "Example Work 9", circle: "", coverUrl: "", dlsiteUrl: "" },
    },
  ];
  const count = (kind: string) => items.filter((item) => item.change.kind === kind).length;
  return {
    list,
    variant: list.variants[0],
    at: null,
    snapshot: rankingSnapshotFixture(30, "2026-10-14 09:00:00"),
    coverage: null,
    previousSnapshot: rankingSnapshotFixture(20, "2026-10-13 09:00:00", "2026-10-13 10:00:00"),
    nextSnapshot: null,
    baseline,
    counts: {
      new: count("new"),
      reentered: count("reentered"),
      up: count("up"),
      down: count("down"),
      dropped: dropped.length,
      notInLibrary: items.length,
    },
    items,
    dropped,
    history: { firstPulledAt: "2026-10-12 09:00:00", fullFrom: "2026-09-14 09:00:00" },
    demo: false,
    ...patch,
  };
}

/** Waits until the location names these query values; null means the key is absent. */
const FOR_YOU_COLUMNS: ForYouColumn[] = ["maybe_like", "try_new", "listen_again"];

/** A For you draw of `columns` with `works` works each, titled after the draw number. */
function forYouDrawFixture(draw: number, columns: ForYouColumn[], works = 1): ForYouDraw {
  return {
    temperature: 3,
    algorithmVersion: "for-you-v1",
    columns: columns.map((column) => {
      const first = FOR_YOU_COLUMNS.indexOf(column) + 1;
      return {
        column,
        coldStart: false,
        items: Array.from({ length: works }, (_, index) => {
          const ordinal = first + index * FOR_YOU_COLUMNS.length;
          return {
            work: workFixture({
              id: ordinal,
              primaryCode: syntheticWorkCode("RJ", ordinal),
              title: `Example Work ${ordinal} from draw ${draw}`,
            }),
            score: 50,
            reason: { kind: "unexplored" as const },
          };
        }),
      };
    }),
  };
}

async function expectSearch(page: Page, expected: Record<string, string | null>) {
  await expect
    .poll(() => {
      const params = new URL(page.url()).searchParams;
      return Object.fromEntries(Object.keys(expected).map((key) => [key, params.get(key)]));
    })
    .toEqual(expected);
}

async function mockSubscriptions(page: Page, server: SubscriptionServer) {
  if (server.demo) {
    await page.route("**/api/runtime-settings", (route) =>
      route.fulfill({ json: runtimeSettingsFixture({ mode: "demo", demoMode: true }) }),
    );
  }
  let unread = server.feed?.unreadCount ?? 0;
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (
      ["/api/subscriptions", "/api/rankings", "/api/availability-watch"].some((path) => url.pathname.startsWith(path))
    ) {
      server.requests.push({ method: request.method(), path: url.pathname, body: request.postDataJSON() });
    }
    if (url.pathname === "/api/rankings" && request.method() === "POST") {
      const body = request.postDataJSON() as Partial<RankingList>;
      await route.fulfill({
        status: 201,
        json: { list: rankingListFixture({ ...body, id: 90, pullRequested: true }), runId: 51 },
      });
      return;
    }
    if (url.pathname === "/api/rankings") {
      await route.fulfill({ json: server.rankings ?? rankingOverviewFixture({ demo: Boolean(server.demo) }) });
      return;
    }
    if (url.pathname === "/api/rankings/refresh") {
      await route.fulfill({ json: { runs: server.refreshRuns ?? [] } });
      return;
    }
    const rankingPage = /^\/api\/rankings\/(\d+)$/.exec(url.pathname);
    if (rankingPage && request.method() === "DELETE") {
      await route.fulfill({ json: { ok: true } });
      return;
    }
    if (rankingPage && request.method() === "PATCH") {
      const current = server.rankings?.lists.find((list) => list.id === Number(rankingPage[1]));
      await route.fulfill({ json: { ...current, ...(request.postDataJSON() as object) } });
      return;
    }
    if (rankingPage) {
      const at = url.searchParams.get("at");
      const release = url.searchParams.get("release") ?? "";
      const sort = url.searchParams.get("sort") ?? "";
      const list = release || sort ? `${rankingPage[1]}~${release}/${sort}` : rankingPage[1];
      const key = at ? `${list}@${at}` : `${list}:${url.searchParams.get("compare") ?? ""}`;
      const page = server.rankingPages?.[key];
      await route.fulfill(page ? { json: page } : { status: 404, json: { error: "ranking not found" } });
      return;
    }
    if (/^\/api\/(rankings\/\d+|subscriptions\/feed)\/(metadata-sync|source-check)$/.test(url.pathname)) {
      const result = server.pageActions?.[url.pathname];
      await route.fulfill(
        result
          ? { status: result.runId > 0 ? 202 : 200, json: result }
          : { status: 409, json: { error: "no remote source can be checked", code: "no_remote_source" } },
      );
      return;
    }
    if (url.pathname === "/api/workflow-status") {
      const workflows = url.searchParams.getAll("code").map((code) => {
        const latest = server.workflowRuns?.[code];
        return workflowStatusFixture(
          { id: 0, code, definitionJson: "{}" },
          latest ? [{ ...latest, workflowCode: code }] : [],
        );
      });
      await route.fulfill({ json: { workflows } });
      return;
    }
    if (url.pathname === "/api/subscriptions/refresh") {
      await route.fulfill({ status: 202, json: { runId: 63, status: "queued" } });
      return;
    }
    if (url.pathname === "/api/availability-watch") {
      await route.fulfill({ json: { id: 1, sourceId: null, revision: 1, targets: [] } });
      return;
    }
    const run = /^\/api\/workflow-runs\/(\d+)(\/events)?(\/stream)?$/.exec(url.pathname);
    if (run) {
      const detail = server.runs?.[run[1]];
      if (run[3]) {
        // Each stream reports the run's current status once and closes.
        await route.fulfill({
          contentType: "text/event-stream",
          body: `event: tick\ndata: ${JSON.stringify({ status: detail?.status ?? "", lastEventId: 0 })}\n\n`,
        });
        return;
      }
      await route.fulfill(
        run[2] ? { json: [] } : detail ? { json: detail } : { status: 404, json: { error: "run not found" } },
      );
      return;
    }
    if (url.pathname === "/api/availability-watch/targets" && request.method() === "POST") {
      await route.fulfill({
        json: { id: 1, action: "notify", sourceId: null, excludeExtensions: [], revision: 2, targets: [] },
      });
      return;
    }
    const timeline = /^\/api\/rankings\/(\d+)\/snapshots$/.exec(url.pathname);
    if (timeline) {
      const from = url.searchParams.get("from") ?? "";
      const to = url.searchParams.get("to") ?? "";
      const snapshots = (server.timelines?.[timeline[1]] ?? []).filter((snapshot) => {
        const pulled = new Date(`${snapshot.pulledAt.replace(" ", "T")}Z`).toISOString();
        return (!from || pulled >= from) && (!to || pulled < to);
      });
      const body: RankingTimeline = {
        snapshots,
        nextAfterId: null,
        firstPulledAt: null,
        lastPulledAt: null,
        demo: false,
      };
      await route.fulfill({ json: body });
      return;
    }
    if (url.pathname === "/api/library-sources") {
      await route.fulfill({
        json: [
          librarySourceFixture({
            id: 7,
            displayName: "Example Remote",
            sourceType: "kikoeru_compatible",
            enabled: true,
          }),
        ],
      });
      return;
    }
    if (/^\/api\/rankings\/\d+\/seen$/.test(url.pathname)) {
      await route.fulfill({ json: { ok: true } });
      return;
    }
    if (url.pathname === "/api/auth/me") {
      await route.fulfill({
        json: server.demo
          ? authenticatedStateFixture({
              username: "__demo__",
              role: "user",
              permissions: ["library:read"],
              demoMode: true,
            })
          : server.permissions
            ? authenticatedStateFixture({ role: "user", permissions: server.permissions })
            : authenticatedStateFixture({ role: "admin", permissions: rolePermissions.admin }),
      });
      return;
    }
    if (url.pathname === "/api/subscriptions/feed/unread") {
      await route.fulfill({ json: { count: unread } });
      return;
    }
    if (url.pathname === "/api/subscriptions/feed/seen") {
      unread = 0;
      await route.fulfill({ json: { count: 0 } });
      return;
    }
    if (url.pathname === "/api/subscriptions/feed") {
      server.feedQueries.push(url.search);
      await route.fulfill({ json: server.feed ?? releaseFeedPageFixture() });
      return;
    }
    if (url.pathname === "/api/subscriptions/lookup") {
      await route.fulfill({ json: server.lookup ?? subscriptionLookupFixture() });
      return;
    }
    if (url.pathname === "/api/subscriptions" && request.method() === "POST") {
      await route.fulfill({
        status: 201,
        json: {
          subscription: creatorSubscriptionFixture({ status: "pending", activatedAt: null }),
          removedSeries: server.lookup?.series ?? [],
          pullRun: { runId: 41, status: "queued" },
        },
      });
      return;
    }
    if (url.pathname === "/api/subscriptions") {
      await route.fulfill({
        json: subscriptionViewFixture(server.schedule ? { schedule: server.schedule } : {}),
      });
      return;
    }
    if (url.pathname === "/api/for-you/draw" && server.forYouDraws) {
      const body = request.postDataJSON() as ForYouDrawRequest;
      const number = server.forYouDraws.push(body);
      const draw = forYouDrawFixture(number, body.columns ?? [...FOR_YOU_COLUMNS], server.forYouWorks);
      if (!server.recordsForYouDraws) draw.drawId = `draw-${number}`;
      await server.forYouGate;
      await route.fulfill({ json: draw });
      return;
    }
    if (url.pathname === "/api/recommendation-events") {
      const { events } = request.postDataJSON() as { events: RecommendationEventInput[] };
      server.recommendationEvents?.push(...events);
      await route.fulfill({ status: 201, json: { recorded: events.length } });
      return;
    }
    if (url.pathname === "/api/circles/RG00001") {
      await route.fulfill({
        json: circleDetailFixture(
          circleSummaryFixture({ externalId: "RG00001", displayName: "Example Circle 1", syncState: "never" }),
          {
            // A full grid sits under the centered dialog, so a dialog trapped
            // in the header's stacking context would be covered by the cards.
            works: Array.from({ length: 12 }, (_, index) =>
              circleCatalogWorkFixture({
                primaryCode: syntheticWorkCode("RJ", index),
                title: `Example Work ${index + 1}`,
                circleExternalId: "RG00001",
              }),
            ),
          },
        ),
      });
      return;
    }
    await route.fulfill({ status: 404, json: { error: `Not mocked: ${url.pathname}` } satisfies ApiErrorBody });
  });
}

test("@desktop the feed groups families by day, pages by days, and opening it clears the new-release badge", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    feed: releaseFeedPageFixture([
      releaseFeedFamilyFixture({
        unread: true,
        events: [
          {
            type: "edition",
            code: "RJ00000002",
            language: "en-us",
            at: "2026-10-14 09:00:00",
            subject: { kind: "series", circleId: "RG00001", seriesId: "SRI0000000001", seriesName: "Example Series 1" },
          },
        ],
      }),
      releaseFeedFamilyFixture({
        key: "code:RJ00000003",
        latestAt: "2026-10-12 09:00:00",
        day: "2026-10-12",
        events: [
          {
            type: "available",
            code: "RJ00000003",
            language: "",
            at: "2026-10-12 09:00:00",
            subject: { kind: "watch" },
          },
        ],
        fallback: { ...releaseFeedFamilyFixture().fallback, code: "RJ00000003", title: "Example Work 3" },
      }),
    ]),
  };
  server.feed!.totalDays = 12;
  await mockSubscriptions(page, server);
  await page.goto("/");
  const navigation = page.getByRole("link", { name: /^Discover/ });
  await expect(navigation.getByLabel("1 new release")).toBeVisible();

  await navigation.click();
  const feed = page.getByRole("region", { name: "New releases", exact: true });
  const yesterday = feed.getByRole("region", { name: "New releases, Yesterday" });
  await expect(yesterday.getByRole("heading", { name: /^Yesterday/ })).toBeVisible();
  await expect(yesterday.getByText("1 work", { exact: true })).toBeAttached();
  const entry = yesterday.getByRole("listitem");
  await expect(entry).toContainText("New English edition");
  await expect(entry).toContainText("Series · Example Series 1");
  await expect(entry.getByText("New since your last visit")).toBeAttached();
  const older = feed.getByRole("region", { name: /^New releases, .*October 12/ }).getByRole("listitem");
  await expect(older).toContainText("Now available");
  // The event already says the watch found it, so the line does not repeat it.
  await expect(older).not.toContainText("Availability Watch");
  await expect(feed.getByRole("navigation", { name: "Pages" }).getByRole("button", { name: "Page 2" })).toBeVisible();

  // Days per page is a display option beside the Library card choices.
  await page.getByRole("button", { name: /^Display options/ }).click();
  await page.getByRole("radio", { name: "5 days per page", exact: true }).click();
  await expect.poll(() => server.feedQueries.at(-1)).toMatch(/days=5/);
  await page.keyboard.press("Escape");
  await expect
    .poll(() => server.requests.some((request) => request.path === "/api/subscriptions/feed/seen"))
    .toBe(true);
  await expect(navigation.getByLabel("1 new release")).toHaveCount(0);

  // The settings open in a dialog named in the address; Close ends it.
  const settingsButton = page.getByRole("button", { name: "Discover settings" });
  await settingsButton.click();
  await expect(page).toHaveURL(/\/discover\?panel=subscriptions$/);
  const settings = page.getByRole("dialog", { name: "Discover settings" });
  await expect(settings.getByRole("tab", { name: "Subscriptions", selected: true })).toBeVisible();
  await expect(settings.getByText("Refresh schedule")).toBeVisible();
  await settings.getByRole("button", { name: "Close settings" }).click();
  await expect(settings).toHaveCount(0);
  await expect(page).toHaveURL(/\/discover$/);

  // Escape closes the dialog and returns focus to the toolbar icon.
  await settingsButton.click();
  await expect(settings).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(settings).toHaveCount(0);
  await expect(settingsButton).toBeFocused();
});

test("@desktop subscribing to a circle confirms replacing its series and pulls the catalog for a baseline", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const series = creatorSubscriptionFixture({
    id: 2,
    kind: "series",
    seriesId: "SRI0000000001",
    seriesName: "Example Series 1",
  });
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    lookup: subscriptionLookupFixture({ series: [series], catalog: { syncState: "never", lastSyncedAt: null } }),
  };
  await mockSubscriptions(page, server);
  await page.goto("/circles/RG00001");
  await expect(page.getByText("Example Work 1", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Subscribe", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Subscribe to Example Circle 1" });
  await expect(dialog).toContainText("replaces your subscription to this series");
  await expect(dialog.getByRole("listitem")).toHaveText(["Example Series 1"]);
  await expect(dialog).toContainText("Pull it now to set the baseline");
  await dialog.getByRole("button", { name: "Pull now and subscribe", exact: true }).click();

  await expect(page.getByText("Subscribed. The catalog pull that sets the baseline is queued.")).toBeVisible();
  const created = server.requests.find((request) => request.method === "POST" && request.path === "/api/subscriptions");
  expect(created?.body).toEqual({ kind: "circle", circleId: "RG00001", replaceSeries: true, pullNow: true });
  await expect(page.getByRole("button", { name: "Subscribed; waiting for the first catalog pull" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
});

test("@desktop rankings mark changes since the last visit and compare with the previous update", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const day = rankingListFixture();
  const week = rankingListFixture({ id: 2, period: "week", unseen: [] });
  // A work in the library shows its local source on the cover; the others carry no mark.
  const owned = {
    ...rankingItemFixture(3, 3, { kind: "same", from: 3, delta: 0 }),
    work: workFixture({
      id: 3,
      primaryCode: syntheticWorkCode("RJ", 3),
      title: "Example Work 3",
      rating: null,
      sourcePresence: [{ type: "local", availability: "available" }],
      availability: ["local"],
    }),
    inLibrary: true,
  };
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [day, week] }),
    rankingPages: {
      "1:": rankingPageFixture(day, { ...rankingSnapshotFixture(10, "2026-10-12 09:00:00"), kind: "seen" }, [
        rankingItemFixture(1, 1, { kind: "new", from: null, delta: 0 }),
        rankingItemFixture(2, 2, { kind: "up", from: 5, delta: 3 }),
        owned,
      ]),
      "1:previous": rankingPageFixture(
        day,
        { ...rankingSnapshotFixture(20, "2026-10-13 09:00:00"), kind: "previous" },
        [
          rankingItemFixture(1, 1, { kind: "reentered", from: null, delta: 0 }),
          rankingItemFixture(2, 2, { kind: "down", from: 1, delta: -1 }),
          rankingItemFixture(3, 3, { kind: "same", from: 3, delta: 0 }),
        ],
      ),
    },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings");

  await expect(page.getByRole("tab", { name: /^Rankings/, selected: true })).toBeVisible();
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  await expect(ranking.getByRole("tab", { name: /^DLsite · 24 hours/, selected: true })).toBeVisible();
  const status = ranking.getByRole("button", { name: /^Updated .* · vs your last visit$/ });
  await expect(status).toBeVisible();
  const items = ranking.getByRole("list").first().getByRole("listitem");
  await expect(items).toHaveCount(3);
  await expect(items.nth(0)).toContainText("New");
  await expect(items.nth(1).getByText("Up 3")).toBeAttached();
  await expect(items.nth(0).getByRole("img", { name: /^Local/ })).toHaveCount(0);
  await expect(items.nth(2).getByRole("img", { name: /^Local/ })).toBeVisible();
  // A best rank equal to the current rank says nothing.
  await expect(items.nth(2)).not.toContainText("Best #");

  // Opening the ranking records the displayed update as seen.
  await expect
    .poll(() => server.requests.find((request) => request.path === "/api/rankings/1/seen")?.body)
    .toEqual({ snapshotId: 30 });

  await ranking.getByRole("button", { name: /^Moved/ }).click();
  await expect(items).toHaveCount(1);
  await expect(items.first()).toHaveAccessibleName("Example Work 2");
  await ranking.getByRole("button", { name: /^All/ }).click();

  // The status opens the full update time and the comparison choice.
  await status.click();
  const details = page.getByRole("dialog", { name: "Update details" });
  await expect(details).toContainText("Compared with your last visit");
  await details
    .getByRole("radiogroup", { name: "Compare with" })
    .getByRole("radio", { name: "Previous update" })
    .click();
  await expect(page).toHaveURL(/compare=previous/);
  await expect(ranking.getByRole("button", { name: /· vs the previous update$/ })).toBeVisible();
  await expect(items.nth(0)).toContainText("Back");

  await ranking.getByRole("button", { name: "Dropped out" }).click();
  await expect(ranking.getByRole("listitem", { name: "Example Work 9" })).toContainText("Was #3");

  // The settings icon opens the ranking settings from this view.
  await page.getByRole("button", { name: "Discover settings" }).click();
  const settings = page.getByRole("dialog", { name: "Discover settings" });
  await expect(settings.getByRole("tab", { name: "Rankings", selected: true })).toBeVisible();
  await expect(
    settings
      .getByRole("region", { name: "DLsite voice rankings" })
      .getByRole("switch", { name: "Show 7 days", exact: true }),
  ).toBeChecked();
});

/** A long ranking whose second entry moved, so the toolbar has to stay in reach while it scrolls. */
async function mockLongRanking(page: Page) {
  const day = rankingListFixture();
  const items = Array.from({ length: 40 }, (_, index) =>
    rankingItemFixture(
      index + 1,
      index + 1,
      index === 1 ? { kind: "up", from: 4, delta: 2 } : { kind: "same", from: index + 1, delta: 0 },
    ),
  );
  await mockSubscriptions(page, {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [day] }),
    rankingPages: { "1:": rankingPageFixture(day, null, items) },
  });
  await page.goto("/discover?view=rankings");
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  return { ranking, items: ranking.getByRole("list").first().getByRole("listitem") };
}

test("@desktop the ranking toolbar stays in reach while the entries scroll", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const { ranking, items } = await mockLongRanking(page);
  await expect(items).toHaveCount(40);

  await items.last().scrollIntoViewIfNeeded();
  await expect(items.first()).not.toBeInViewport();
  await expect(ranking.getByRole("tab", { name: "DLsite · 24 hours" })).toBeInViewport();
  // A filter chosen from the end of the list applies without scrolling back.
  await ranking.getByRole("button", { name: /^Moved/ }).click();
  await expect(items).toHaveCount(1);
  await expect(items.first()).toHaveAccessibleName("Example Work 2");
});

test("phones show the first entry on the first screen and keep the toolbar in reach", async ({ page }) => {
  const { ranking, items } = await mockLongRanking(page);
  await expect(items.first()).toBeInViewport();
  // The page never scrolls sideways; the control rows scroll on their own.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await items.last().scrollIntoViewIfNeeded();
  await expect(ranking.getByRole("tab", { name: "DLsite · 24 hours" })).toBeInViewport();
  await expect(ranking.getByRole("radio", { name: "Popularity" })).toBeInViewport();
});

test("@desktop ranking history shows the order at a chosen time without marking it seen", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const day = rankingListFixture();
  const items = [rankingItemFixture(1, 1, { kind: "same", from: 1, delta: 0 })];
  const earlier = rankingSnapshotFixture(25, "2026-10-14 03:00:00", "2026-10-14 05:00:00");
  const latest = rankingSnapshotFixture(30, "2026-10-14 09:00:00");
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [day] }),
    timelines: { "1": [rankingSnapshotFixture(20, "2026-10-13 09:00:00"), earlier, latest] },
    rankingPages: {
      "1:": rankingPageFixture(day, { ...earlier, kind: "seen" }, items, { previousSnapshot: earlier }),
      "1@2026-10-14T03:00:00.000Z": rankingPageFixture(
        day,
        { ...rankingSnapshotFixture(20, "2026-10-13 09:00:00"), kind: "previous" },
        items,
        {
          at: "2026-10-14 03:00:00",
          snapshot: earlier,
          coverage: { state: "confirmed", confirmedUntil: earlier.confirmedUntil },
          nextSnapshot: latest,
        },
      ),
      "1@2026-10-13T23:59:59.000Z": rankingPageFixture(day, null, items, {
        at: "2026-10-13 23:59:59",
        snapshot: rankingSnapshotFixture(20, "2026-10-13 09:00:00", "2026-10-13 10:00:00"),
        coverage: { state: "unpulled", confirmedUntil: "2026-10-13 10:00:00" },
        previousSnapshot: null,
        nextSnapshot: earlier,
      }),
    },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings&list=1");
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  // The status names the time briefly, leaving out the year only within the current one.
  const latestStatus = ranking.getByRole("button", { name: /^Updated Oct 14,( 2026,)? 9:00 AM · / });
  await expect(latestStatus).toBeVisible();
  await expect(ranking).toContainText(/days? in the ranking/);
  await expect.poll(() => server.requests.filter((request) => request.path === "/api/rankings/1/seen").length).toBe(1);

  await ranking.getByRole("button", { name: "History" }).click();
  const history = page.getByRole("dialog", { name: "Ranking history" });
  await expect(history.getByLabel("Date", { exact: true })).toHaveValue("2026-10-14");
  const updates = history.getByRole("group", { name: "Updates on this day" });
  await expect(updates.getByRole("button")).toHaveCount(2);
  await expect(updates.getByRole("button", { name: "9:00 AM" })).toHaveAttribute("aria-pressed", "true");

  await updates.getByRole("button", { name: "3:00 AM" }).click();
  await expect(page).toHaveURL(/at=2026-10-14T03%3A00%3A00\.000Z/);
  // A banner under the toolbar says which time is shown.
  await expect(ranking.getByRole("status").filter({ hasText: "The ranking at Oct 14, 2026, 3:00 AM" })).toBeVisible();
  await expect(history).toContainText(
    "This order was pulled Oct 14, 2026, 3:00 AM and last confirmed Oct 14, 2026, 5:00 AM.",
  );
  await expect(history).toContainText("Times are in UTC.");
  // History shows ranks and movement, not the current statistics.
  await expect(ranking).not.toContainText(/days? in the ranking/);

  await history.getByLabel("Date", { exact: true }).fill("2026-10-13");
  await expect(page).toHaveURL(/at=2026-10-13T23%3A59%3A59\.000Z/);
  await expect(history).toContainText("No pull ran between Oct 13, 2026, 10:00 AM and this time.");

  // The banner stays after the time travel closes and leads back to the latest order.
  await page.keyboard.press("Escape");
  await expect(history).toHaveCount(0);
  await expect(ranking.getByRole("button", { name: "History" })).toBeFocused();
  await ranking.getByRole("button", { name: "Back to latest" }).click();
  await expect(page).not.toHaveURL(/at=/);
  await expect(latestStatus).toBeVisible();
  // Looking at history never recorded it as seen.
  expect(server.requests.filter((request) => request.path === "/api/rankings/1/seen")).toHaveLength(1);
});

test("@desktop a ranking's orders keep their own place in the location and their own unread state", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  // The all-time chip was last left on its sales order, which has an unread update.
  await page.addInitScript(() => {
    window.localStorage.setItem(
      `kikoto:ranking-orders:${encodeURIComponent(window.location.origin)}`,
      JSON.stringify({ "list:5": "/sale" }),
    );
  });
  const day = rankingListFixture({ unseen: ["/sale"] });
  const total = rankingListFixture({ id: 5, period: "total", unseen: ["/sale"] });
  const order = (list: RankingList, releaseWindow: "" | "30d", sort: "" | "sale") =>
    list.variants.find((variant) => variant.releaseWindow === releaseWindow && variant.sort === sort)!;
  const pageFor = (list: RankingList, variant: RankingVariant, ordinal: number, snapshotId: number) =>
    rankingPageFixture(list, null, [rankingItemFixture(ordinal, 1, { kind: "same", from: 1, delta: 0 })], {
      variant,
      snapshot: rankingSnapshotFixture(snapshotId, "2026-10-14 09:00:00"),
    });
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [total, day] }),
    rankingPages: {
      "1:": pageFor(day, order(day, "", ""), 1, 30),
      "1~/sale:": pageFor(day, order(day, "", "sale"), 2, 31),
      "1~30d/sale:": pageFor(day, order(day, "30d", "sale"), 3, 32),
      "5~/sale:": pageFor(total, order(total, "", "sale"), 4, 52),
    },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings");
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  const items = ranking.getByRole("list").first().getByRole("listitem");
  const sortOrder = ranking.getByRole("radiogroup", { name: "Ranking order" });
  const newReleases = ranking.getByRole("switch", { name: "Released in the last 30 days" });

  // The chips follow the fixed order, and each dot reflects the order its chip shows.
  await expect(ranking.getByRole("tab")).toHaveCount(2);
  await expect(ranking.getByRole("tab").first()).toHaveAccessibleName("DLsite · 24 hours");
  await expect(ranking.getByRole("tab").nth(1)).toHaveAccessibleName(
    /^DLsite · All time.*Updated since your last visit$/,
  );
  await expect(page.getByRole("tab", { name: /^Rankings.*Rankings updated since your last visit$/ })).toBeVisible();
  await expect(sortOrder.getByRole("radio", { name: "Popularity" })).toBeChecked();
  await expect(newReleases).not.toBeChecked();
  await expect(items.first()).toHaveAccessibleName("Example Work 1");

  await sortOrder.getByRole("radio", { name: "Sales" }).click();
  await expectSearch(page, { release: null, sort: "sale" });
  await expect(items.first()).toHaveAccessibleName("Example Work 2");
  // Seeing the sales order records its own update.
  await expect
    .poll(() =>
      server.requests.filter((request) => request.path === "/api/rankings/1/seen").map((request) => request.body),
    )
    .toEqual([{ snapshotId: 31 }]);

  await newReleases.click();
  await expectSearch(page, { release: "30d", sort: "sale" });
  await expect(items.first()).toHaveAccessibleName("Example Work 3");

  // Back returns to the previous order.
  await page.goBack();
  await expectSearch(page, { release: null, sort: "sale" });
  await expect(newReleases).not.toBeChecked();
  await expect(sortOrder.getByRole("radio", { name: "Sales" })).toBeChecked();
  await expect(items.first()).toHaveAccessibleName("Example Work 2");

  // A chip opens in the order last chosen on it; All time offers no 30-day window.
  await ranking.getByRole("tab").nth(1).click();
  await expectSearch(page, { list: "5", release: null, sort: "sale" });
  await expect(items.first()).toHaveAccessibleName("Example Work 4");
  await expect(newReleases).toHaveCount(0);
  await expect
    .poll(() => server.requests.find((request) => request.path === "/api/rankings/5/seen")?.body)
    .toEqual({ snapshotId: 52 });
  await expect(ranking.getByRole("tab").nth(1)).toHaveAccessibleName("DLsite · All time");
  await expect(page.getByRole("tab", { name: "Rankings", exact: true })).toBeVisible();

  await ranking.getByRole("tab").first().click();
  await expectSearch(page, { list: "1", release: "30d", sort: "sale" });
  await expect(newReleases).toBeChecked();
});

test("@desktop annual rankings share one chip and finished years read as an archive", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const current = rankingListFixture({ id: 3, period: "year", year: 2026, unseen: [] });
  const finished = rankingListFixture({
    id: 4,
    period: "year",
    year: 2025,
    unseen: [],
    autoRefresh: false,
    finalAt: "2026-01-03 00:00:00",
  });
  const items = [rankingItemFixture(1, 1, { kind: "new", from: null, delta: 0 })];
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [current, finished] }),
    rankingPages: {
      "3:": rankingPageFixture(current, null, items),
      "4:": rankingPageFixture(finished, null, items, { previousSnapshot: null }),
    },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings");
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  await expect(ranking.getByRole("tab")).toHaveCount(1);
  await expect(ranking.getByRole("tab", { name: "DLsite · Annual", selected: true })).toBeVisible();
  // An annual ranking is ordered by popularity or sales, without the 30-day window.
  await expect(ranking.getByRole("radio", { name: "Sales" })).toBeVisible();
  await expect(ranking.getByRole("switch", { name: "Released in the last 30 days" })).toHaveCount(0);

  await ranking.getByRole("combobox", { name: "Year" }).click();
  await page.getByRole("option", { name: "2025" }).click();
  await expect(page).toHaveURL(/list=4/);
  await expect(ranking).toContainText("Final order of 2025, recorded Jan 3, 2026, 12:00 AM");
  await expect(ranking.getByRole("button", { name: /^Moved/ })).toHaveCount(0);
  await expect(ranking.getByRole("button", { name: /^Not in library/ })).toBeVisible();
  // An archive has nothing to compare with, so its status is plain text.
  await expect(ranking.getByRole("button", { name: /· vs / })).toHaveCount(0);
  await expect(ranking.getByRole("list").first().getByRole("listitem").first()).not.toContainText("New");
});

test("@desktop ranking settings show fixed rows and start a ranking when it is first shown", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const day = rankingListFixture();
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [day] }),
    rankingPages: { "1:": rankingPageFixture(day, null, []) },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings&panel=rankings");
  const settings = page.getByRole("dialog", { name: "Discover settings" });
  const dlsite = settings.getByRole("region", { name: "DLsite voice rankings" });
  // The rows follow the fixed order of the chips.
  await expect
    .poll(() =>
      dlsite
        .getByRole("switch", { name: /^Show / })
        .evaluateAll((switches) => switches.map((element) => element.getAttribute("aria-label"))),
    )
    .toEqual(["Show 24 hours", "Show 7 days", "Show 30 days", "Show Annual 2026", "Show All time"]);
  await expect(dlsite.getByRole("switch", { name: "Show 24 hours" })).toBeChecked();
  await expect(settings.getByRole("region", { name: "Remote source popular lists" })).toContainText("Example Remote");
  await expect(settings.getByRole("button", { name: /^Move / })).toHaveCount(0);

  // A shown ranking summarizes its schedule and depth, and the summary expands the row to edit them.
  const dayRow = dlsite.getByRole("listitem", { name: "24 hours" });
  await expect(dayRow.getByRole("combobox")).toHaveCount(0);
  const summary = dayRow.getByRole("button", { name: "24 hours: Every hour · Top 100" });
  await summary.click();
  await expect(summary).toHaveAttribute("aria-expanded", "true");
  await dayRow.getByRole("combobox", { name: "Interval · 24 hours" }).click();
  await page.getByRole("option", { name: "20 minutes" }).click();
  await dayRow.getByRole("combobox", { name: "Depth · 24 hours" }).click();
  await page.getByRole("option", { name: "Top 50" }).click();
  const patches = () =>
    server.requests
      .filter((request) => request.method === "PATCH" && request.path === "/api/rankings/1")
      .map((request) => request.body);
  await expect.poll(patches).toEqual([{ refreshIntervalMinutes: 20 }, { depth: 50 }]);

  // Pull now queues only this ranking.
  await dayRow.getByRole("button", { name: "Pull now" }).click();
  await expect
    .poll(() => server.requests.find((request) => request.path === "/api/rankings/refresh")?.body)
    .toEqual({ listIds: [1] });

  // Deleting a ranking and its history asks first; cancelling deletes nothing.
  const deleted = () =>
    server.requests.filter((request) => request.method === "DELETE" && request.path === "/api/rankings/1");
  await dayRow.getByRole("button", { name: "Delete with history…" }).click();
  const confirm = page.getByRole("alertdialog", { name: "Delete 24 hours?" });
  await expect(confirm).toContainText("This cannot be undone.");
  expect(deleted()).toHaveLength(0);
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(confirm).toHaveCount(0);
  expect(deleted()).toHaveLength(0);
  await dayRow.getByRole("button", { name: "Delete with history…" }).click();
  await confirm.getByRole("button", { name: "Delete ranking" }).click();
  await expect(confirm).toHaveCount(0);
  await expect.poll(() => deleted().length).toBe(1);

  // History retention reads as one line until it is opened.
  const retention = settings.getByRole("region", { name: "History" });
  await expect(retention.getByRole("combobox")).toHaveCount(0);
  await retention.getByRole("button", { name: "Every change for 30 days, then daily for 1 year" }).click();
  await expect(retention.getByRole("combobox", { name: "Keep every change for" })).toBeVisible();

  await dlsite.getByRole("switch", { name: "Show 30 days", exact: true }).click();
  await expect
    .poll(() => server.requests.find((request) => request.method === "POST" && request.path === "/api/rankings")?.body)
    .toEqual({ provider: "dlsite", period: "month" });
  await dlsite.getByRole("switch", { name: "Show All time", exact: true }).click();
  await expect
    .poll(() =>
      server.requests
        .filter((request) => request.method === "POST" && request.path === "/api/rankings")
        .map((request) => request.body),
    )
    .toContainEqual({ provider: "dlsite", period: "total" });

  const earlier = dlsite.getByRole("listitem", { name: "Earlier years" });
  await earlier.getByRole("button", { name: "Add years" }).click();
  const years = page.getByRole("dialog", { name: "Add years" });
  await years.getByRole("checkbox", { name: "2024" }).check();
  await years.getByRole("checkbox", { name: "2023" }).check();
  await years.getByRole("button", { name: "Add 2 years" }).click();
  await expect
    .poll(() =>
      server.requests
        .filter((request) => request.method === "POST" && request.path === "/api/rankings")
        .map((request) => (request.body as { year?: number }).year)
        .filter(Boolean),
    )
    .toEqual([2024, 2023]);
});

/** A run of a workflow that ended two hours ago. */
function endedRun(id: number, workflowCode: string, status: string): WorkflowRun {
  const at = new Date(Date.now() - 2 * 3600_000).toISOString();
  return workflowRunFixture({ id, workflowCode, displayName: workflowCode, status, startedAt: at, finishedAt: at });
}

test("@desktop the settings state each workflow's latest run and open it in Workflows", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const day = rankingListFixture();
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({
      lists: [day],
      workflows: [
        { code: "dlsite_popular_collection", nextRunAt: null, latestRun: { id: 61, status: "failed" } },
        { code: "remote_popular_collection", nextRunAt: null, latestRun: null },
      ],
    }),
    rankingPages: { "1:": rankingPageFixture(day, null, []) },
    refreshRuns: [{ runId: 65, status: "queued", workflowCode: "dlsite_popular_collection" }],
    schedule: intervalScheduleFixture({ latestRun: { id: 62, status: "succeeded" } }),
    workflowRuns: {
      dlsite_popular_collection: endedRun(61, "dlsite_popular_collection", "failed"),
      creator_subscription_refresh: endedRun(62, "creator_subscription_refresh", "succeeded"),
      availability_watch: endedRun(64, "availability_watch", "succeeded"),
    },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings&panel=rankings");
  const settings = page.getByRole("dialog", { name: "Discover settings" });

  // A failed pull is named with its time and opens its run. A remote workflow shows once a remote list exists.
  const pull = settings.getByRole("group", { name: "Latest DLsite pull" });
  await expect(pull).toContainText("Failed");
  await expect(pull).toContainText("2 hr. ago");
  await expect(settings.getByRole("group", { name: "Latest remote source pull" })).toHaveCount(0);

  // A refresh's notice carries the run it queued.
  await settings.getByRole("button", { name: "Refresh all" }).click();
  await expect(page.getByText("Ranking pull queued.")).toBeVisible();
  await page.getByRole("button", { name: "View run" }).click();
  await expect(page).toHaveURL(/\/workflows\?run=65$/);
  await page.goto("/discover?view=rankings&panel=rankings");

  await pull.getByRole("button", { name: "Open run #61 (Failed)" }).click();
  await expect(page).toHaveURL(/\/workflows\?run=61$/);

  await page.goto("/discover?panel=subscriptions");
  const refresh = settings.getByRole("group", { name: "Latest refresh" });
  await expect(refresh).toContainText("Succeeded");
  await settings.getByRole("button", { name: "Refresh now" }).click();
  await expect(page.getByText("Refresh queued.")).toBeVisible();
  await page.getByRole("button", { name: "View run" }).click();
  await expect(page).toHaveURL(/\/workflows\?run=63$/);

  // The watch's latest run is whichever ran last, its schedule's or one started by hand.
  await page.goto("/discover?view=watch&panel=watch");
  const check = settings.getByRole("group", { name: "Latest check" });
  await expect(check).toContainText("Succeeded");
  await check.getByRole("button", { name: "Open run #64 (Succeeded)" }).click();
  await expect(page).toHaveURL(/\/workflows\?run=64$/);
});

test("@desktop an account that only syncs metadata runs the refresh and sees its latest run without a link", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    permissions: ["library:read", "metadata:sync"],
    schedule: intervalScheduleFixture({
      latestRun: { id: 62, status: "failed" },
      lastRunAt: "2026-10-14 09:00:00",
      lastError: "upstream refused",
    }),
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?panel=subscriptions");
  const settings = page.getByRole("dialog", { name: "Discover settings" });
  const refresh = settings.getByRole("group", { name: "Latest refresh" });
  await expect(refresh).toContainText("Failed");
  await expect(refresh.getByRole("button")).toHaveCount(0);
  await expect(settings.getByRole("button", { name: "Refresh now" })).toBeEnabled();
  await expect(settings.getByRole("switch", { name: "Run automatically" })).toBeEnabled();
  await settings.getByRole("button", { name: "Refresh now" }).click();
  await expect.poll(() => server.requests.some((request) => request.path === "/api/subscriptions/refresh")).toBe(true);
  // The notice has no run to open.
  await expect(page.getByText("Refresh queued.")).toBeVisible();
  await expect(page.getByRole("button", { name: "View run" })).toHaveCount(0);
});

/** A page action's run as the page follows it. */
function pageActionRun(id: number, workflowCode: string, status: string, summary: object = {}) {
  return workflowRunDetailFixture(
    workflowRunFixture({ id, workflowCode, displayName: workflowCode, status, summaryJson: JSON.stringify(summary) }),
  );
}

function pageActionResult(runId: number, queued: number): ShownWorksActionResult {
  return { runId, jobId: runId, status: "queued", queued, skipped: 0, existing: false };
}

test("@desktop syncing a ranking page's metadata follows its run and shows the works it added", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const day = rankingListFixture();
  const unknown = [
    rankingItemFixture(1, 1, { kind: "same", from: 1, delta: 0 }),
    rankingItemFixture(2, 2, { kind: "same", from: 2, delta: 0 }),
  ];
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [day] }),
    rankingPages: { "1:": rankingPageFixture(day, null, unknown) },
    pageActions: { "/api/rankings/1/metadata-sync": pageActionResult(61, 2) },
    runs: { "61": pageActionRun(61, "shown_works_metadata_sync", "running") },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings");
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  const items = ranking.getByRole("list").first().getByRole("listitem");
  await expect(items).toHaveCount(2);

  await page.getByRole("button", { name: "Actions for the shown works" }).click();
  await page.getByRole("menuitem", { name: /^Sync metadata/ }).click();
  await expect(page.getByText("Metadata sync queued for 2 works.")).toBeVisible();
  expect(server.requests.find((request) => request.path === "/api/rankings/1/metadata-sync")?.body).toEqual({
    snapshotId: 30,
  });
  await expect(ranking.getByRole("status").filter({ hasText: "Syncing metadata for 2 works…" })).toBeVisible();

  // The run added a work for the first entry: it shows the work's metadata,
  // but without files it is still not in the library.
  const synced = workFixture({
    id: 1,
    primaryCode: syntheticWorkCode("RJ", 1),
    title: "Example Work 1 Synced",
    sourcePresence: [],
    availability: ["missing"],
  });
  server.rankingPages!["1:"] = rankingPageFixture(day, null, [{ ...unknown[0], work: synced }, unknown[1]]);
  server.runs!["61"] = pageActionRun(61, "shown_works_metadata_sync", "succeeded");
  await expect(page.getByText("Metadata synced.")).toBeVisible();
  await expect(items.first()).toHaveAccessibleName("Example Work 1 Synced");
  await expect(items.first().getByRole("img", { name: /^Local/ })).toHaveCount(0);
  await expect(ranking.getByRole("status").filter({ hasText: "Syncing metadata" })).toHaveCount(0);
  await ranking.getByRole("button", { name: /^Not in library/ }).click();
  await expect(items).toHaveCount(2);
});

test("@desktop checking a ranking page's sources marks the entries a source has", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const day = rankingListFixture();
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [day] }),
    rankingPages: {
      "1:": rankingPageFixture(day, null, [
        rankingItemFixture(1, 1, { kind: "same", from: 1, delta: 0 }),
        rankingItemFixture(2, 2, { kind: "same", from: 2, delta: 0 }),
      ]),
    },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover?view=rankings");
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  const items = ranking.getByRole("list").first().getByRole("listitem");
  await expect(ranking.getByRole("button", { name: /^On a source/ })).toContainText("0");

  // Without a source to ask, the check explains what is missing.
  await page.getByRole("button", { name: "Actions for the shown works" }).click();
  await page.getByRole("menuitem", { name: /^Check sources/ }).click();
  await expect(page.getByText("No remote source can be checked.", { exact: false })).toBeVisible();

  server.pageActions = { "/api/rankings/1/source-check": pageActionResult(62, 2) };
  server.runs = {
    "62": pageActionRun(62, "shown_works_source_check", "succeeded", {
      sources: [{ id: 7, name: "Example Remote" }],
      results: [
        { code: syntheticWorkCode("RJ", 1), available: [7], missing: [] },
        { code: syntheticWorkCode("RJ", 2), available: [], missing: [7] },
      ],
    }),
  };
  await page.getByRole("button", { name: "Actions for the shown works" }).click();
  await page.getByRole("menuitem", { name: /^Check sources/ }).click();
  await expect(page.getByText("Source check finished.")).toBeVisible();
  await expect(items.first().getByRole("img", { name: "Example Remote" })).toBeVisible();
  await expect(items.nth(1).getByRole("img", { name: "Example Remote" })).toHaveCount(0);

  await ranking.getByRole("button", { name: /^On a source/ }).click();
  await expect(items).toHaveCount(1);
  await expect(items.first()).toHaveAccessibleName("Example Work 1");
});

test("@desktop release cards offer the watch action and light it on watched works", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    feed: releaseFeedPageFixture([
      releaseFeedFamilyFixture(),
      releaseFeedFamilyFixture({
        key: "code:RJ00000002",
        watched: true,
        watchTarget: null,
        fallback: { ...releaseFeedFamilyFixture().fallback, code: syntheticWorkCode("RJ", 2), title: "Example Work 2" },
      }),
      // A work the library already has files for has nothing to wait for.
      releaseFeedFamilyFixture({
        key: "code:RJ00000003",
        work: workFixture({
          id: 3,
          primaryCode: syntheticWorkCode("RJ", 3),
          title: "Example Work 3",
          sourcePresence: [{ type: "local", availability: "available" }],
          availability: ["local"],
        }),
        fallback: { ...releaseFeedFamilyFixture().fallback, code: syntheticWorkCode("RJ", 3), title: "Example Work 3" },
      }),
    ]),
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover");
  const feed = page.getByRole("region", { name: "New releases", exact: true });
  const watched = feed.getByRole("listitem", { name: "Example Work 2" });
  // Simple cards show their actions with the details, on hover.
  await watched.getByTestId("work-card").hover();
  await expect(watched.getByRole("img", { name: "In Availability Watch" })).toBeVisible();
  await expect(watched.getByRole("button", { name: "Add to Availability Watch" })).toHaveCount(0);
  const owned = feed.getByRole("listitem", { name: "Example Work 3" });
  await expect(owned).toBeVisible();
  await owned.getByTestId("work-card").hover();
  await expect(owned.getByRole("button", { name: "Add to Availability Watch" })).toHaveCount(0);
  await expect(owned.getByRole("img", { name: "In Availability Watch" })).toHaveCount(0);

  const entry = feed.getByRole("listitem", { name: "Example Work 1" });
  await entry.getByTestId("work-card").hover();
  const watch = entry.getByRole("button", { name: "Add to Availability Watch" });
  await expect(watch).toBeVisible();
  await watch.click();
  await expect(entry.getByRole("img", { name: "In Availability Watch" })).toBeVisible();
  expect(server.requests.find((request) => request.path === "/api/availability-watch/targets")?.body).toEqual({
    targetCodes: [syntheticWorkCode("RJ", 1)],
  });
});

test("@desktop the feed page's works can have their metadata synced and their sources checked", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const second = releaseFeedFamilyFixture({
    key: "code:RJ00000002",
    fallback: { ...releaseFeedFamilyFixture().fallback, code: syntheticWorkCode("RJ", 2), title: "Example Work 2" },
  });
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    feed: releaseFeedPageFixture([releaseFeedFamilyFixture(), second]),
    pageActions: {
      "/api/subscriptions/feed/metadata-sync": { ...pageActionResult(0, 0), status: "succeeded", skipped: 2 },
      "/api/subscriptions/feed/source-check": pageActionResult(63, 2),
    },
    runs: {
      "63": pageActionRun(63, "shown_works_source_check", "succeeded", {
        sources: [{ id: 7, name: "Example Remote" }],
        results: [
          { code: syntheticWorkCode("RJ", 1), available: [7], missing: [] },
          { code: syntheticWorkCode("RJ", 2), available: [], missing: [7] },
        ],
      }),
    },
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover");
  const feed = page.getByRole("region", { name: "New releases", exact: true });
  await expect(feed.getByRole("listitem")).toHaveCount(2);

  // Works whose metadata is fresh are skipped, so nothing is queued.
  await page.getByRole("button", { name: "Actions for the shown works" }).click();
  await page.getByRole("menuitem", { name: /^Sync metadata/ }).click();
  await expect(page.getByText("Every shown work's metadata is up to date.")).toBeVisible();
  expect(server.requests.find((request) => request.path === "/api/subscriptions/feed/metadata-sync")?.body).toEqual({
    page: 1,
    days: 10,
  });

  const reads = server.feedQueries.length;
  await page.getByRole("button", { name: "Actions for the shown works" }).click();
  await page.getByRole("menuitem", { name: /^Check sources/ }).click();
  await expect(page.getByText("Source check finished.")).toBeVisible();
  await expect.poll(() => server.feedQueries.length).toBeGreaterThan(reads);
  await expect(
    feed.getByRole("listitem", { name: "Example Work 1" }).getByRole("img", { name: "Example Remote" }),
  ).toBeVisible();
  await expect(
    feed.getByRole("listitem", { name: "Example Work 2" }).getByRole("img", { name: "Example Remote" }),
  ).toHaveCount(0);
});

test("phones reach the ranking page actions and the watch action", async ({ page }) => {
  const day = rankingListFixture();
  await mockSubscriptions(page, {
    requests: [],
    feedQueries: [],
    rankings: rankingOverviewFixture({ lists: [day] }),
    rankingPages: {
      "1:": rankingPageFixture(day, null, [rankingItemFixture(1, 1, { kind: "same", from: 1, delta: 0 })]),
    },
  });
  await page.goto("/discover?view=rankings");
  const ranking = page.getByRole("region", { name: "Rankings", exact: true });
  const entry = ranking.getByRole("listitem", { name: "Example Work 1" });
  // On a phone a simple card opens its details and actions with its toggle.
  await entry.getByRole("button", { name: "Show details", exact: true }).click();
  await expect(entry.getByRole("button", { name: "Add to Availability Watch" })).toBeVisible();

  await page.getByRole("button", { name: "Actions for the shown works" }).click();
  await expect(page.getByRole("menuitem", { name: /^Sync metadata/ })).toBeInViewport();
  await expect(page.getByRole("menuitem", { name: /^Check sources/ })).toBeInViewport();
  await page.keyboard.press("Escape");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  // New releases offers the same actions beside its display options.
  await page.getByRole("tab", { name: /^New releases/ }).click();
  await page.getByRole("button", { name: "Actions for the shown works" }).click();
  await expect(page.getByRole("menuitem", { name: /^Check sources/ })).toBeInViewport();
  await page.keyboard.press("Escape");
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test("@desktop For you keeps its draw across pages and reloads until a column is drawn again", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const server: SubscriptionServer = { requests: [], feedQueries: [], forYouDraws: [] };
  await mockSubscriptions(page, server);
  // For you is a page of its own; a Discover link to its former view opens it.
  await page.goto("/discover?view=for-you");
  await expect(page).toHaveURL(/\/for-you$/);
  const maybeLike = page.getByRole("region", { name: /^Maybe like/ });
  await expect(maybeLike.getByText("Example Work 1 from draw 1")).toBeVisible();
  const sidebar = page.locator("aside nav");

  await sidebar.getByRole("link", { name: "Discover", exact: true }).click();
  await expect(page.getByRole("tab", { name: "For you" })).toHaveCount(0);
  await sidebar.getByRole("link", { name: "For you", exact: true }).click();
  await expect(maybeLike.getByText("Example Work 1 from draw 1")).toBeVisible();
  await page.reload();
  await expect(maybeLike.getByText("Example Work 1 from draw 1")).toBeVisible();
  expect(server.forYouDraws).toHaveLength(1);

  // Beside the column heading on a wide page, beside the column tabs on a narrower one.
  await page.getByRole("button", { name: "Draw Maybe like again" }).click();
  await expect(maybeLike.getByText("Example Work 1 from draw 2")).toBeVisible();
  expect(server.forYouDraws?.[1]?.columns).toEqual(["maybe_like"]);
  await sidebar.getByRole("link", { name: "Discover", exact: true }).click();
  await sidebar.getByRole("link", { name: "For you", exact: true }).click();
  await expect(maybeLike.getByText("Example Work 1 from draw 2")).toBeVisible();
  expect(server.forYouDraws).toHaveLength(2);

  // The temperature shows its steps in a row; a new step draws every column with it.
  const temperature = page.getByRole("radiogroup", { name: "Temperature" });
  await expect(temperature.getByRole("radio", { name: "3", exact: true })).toHaveAttribute("aria-checked", "true");
  await temperature.getByRole("radio", { name: "5", exact: true }).click();
  await expect(maybeLike.getByText("Example Work 1 from draw 3")).toBeVisible();
  expect(server.forYouDraws?.[2]).toMatchObject({ temperature: 5 });
});

test("For you opens again on the column last chosen on a narrow screen", async ({ page }) => {
  const server: SubscriptionServer = { requests: [], feedQueries: [], forYouDraws: [] };
  await mockSubscriptions(page, server);
  await page.goto("/for-you");
  const columns = page.getByRole("tablist", { name: "For you column" });
  await expect(columns.getByRole("tab", { name: "Maybe like" })).toHaveAttribute("aria-selected", "true");
  await columns.getByRole("tab", { name: "Try new" }).click();
  await expect(page.getByText("Example Work 2 from draw 1")).toBeVisible();

  await page.goto("/discover");
  await page.goto("/for-you");
  await expect(columns.getByRole("tab", { name: "Try new" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("Example Work 2 from draw 1")).toBeVisible();
});

test("For you reports a column's works once, when the column is on screen", async ({ page }) => {
  const events: RecommendationEventInput[] = [];
  const server: SubscriptionServer = { requests: [], feedQueries: [], forYouDraws: [], recommendationEvents: events };
  await mockSubscriptions(page, server);
  const reported = () => events.map((event) => `${event.eventType} ${event.contextId} ${event.workId}`);
  const columns = page.getByRole("tablist", { name: "For you column" });
  await page.goto("/for-you");
  await expect(page.getByText("Example Work 1 from draw 1")).toBeVisible();
  await expect.poll(reported).toEqual(["impression maybe_like 1"]);
  expect(events[0]).toMatchObject({ surface: "for_you", rank: 1, score: 50, algorithmVersion: "for-you-v1" });

  await columns.getByRole("tab", { name: "Try new" }).click();
  await expect(page.getByText("Example Work 2 from draw 1")).toBeVisible();
  await expect.poll(reported).toEqual(["impression maybe_like 1", "impression try_new 2"]);

  // Showing the same draw again, by its tab or after a reload, adds nothing:
  // the next report is the column shown for the first time by a wide window,
  // tall enough here to hold all three.
  await columns.getByRole("tab", { name: "Maybe like" }).click();
  await expect(page.getByText("Example Work 1 from draw 1")).toBeVisible();
  await page.reload();
  await expect(page.getByText("Example Work 1 from draw 1")).toBeVisible();
  await page.setViewportSize({ width: 1600, height: 1300 });
  await expect(page.getByText("Example Work 3 from draw 1")).toBeVisible();
  const shown = ["impression maybe_like 1", "impression try_new 2", "impression listen_again 3"];
  await expect.poll(reported).toEqual(shown);

  await page.getByRole("button", { name: "Draw Try new again" }).click();
  await expect(page.getByText("Example Work 2 from draw 2")).toBeVisible();
  await expect.poll(reported).toEqual([...shown, "impression try_new 2"]);
});

test("@desktop For you reports a column below the fold once its works are scrolled into view", async ({ page }) => {
  // Simple cards stack the three columns, each one row that fills most of this window.
  await page.setViewportSize({ width: 1600, height: 600 });
  const events: RecommendationEventInput[] = [];
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    forYouDraws: [],
    forYouWorks: 6,
    recommendationEvents: events,
  };
  await mockSubscriptions(page, server);
  // Each report holds the works the row starts with, so the first one stands for it.
  const reported = () => events.filter((event) => event.rank === 1).map((event) => event.contextId);
  const works = (name: string) => page.getByRole("region", { name }).getByRole("list").first();
  /** Scrolls so that `visible` pixels of the works show at the bottom of the window, and lets it settle. */
  const reveal = (name: string, visible: number) =>
    works(name).evaluate(async (list, pixels) => {
      window.scrollBy(0, list.getBoundingClientRect().top - window.innerHeight + pixels);
      for (let frame = 0; frame < 3; frame += 1) await new Promise(requestAnimationFrame);
    }, visible);

  await page.goto("/for-you");
  await expect(page.getByText("Example Work 1 from draw 1")).toBeVisible();
  await expect.poll(reported).toEqual(["maybe_like"]);
  expect(events).toHaveLength(4);

  // The heading and the edge of the first cards are not the works, and neither
  // is what the page header covers: with just over half of its works left in the
  // window, Try new is still unreported when Listen again is.
  await reveal("Try new", 60);
  await expect(page.getByRole("heading", { name: "Try new" })).toBeInViewport();
  await works("Try new").evaluate((list) => {
    const { bottom, height } = list.getBoundingClientRect();
    window.scrollBy(0, bottom - height / 2 - 20);
  });
  await expect.poll(reported).toEqual(["maybe_like", "listen_again"]);

  await reveal("Try new", 400);
  await expect.poll(reported).toEqual(["maybe_like", "listen_again", "try_new"]);

  // Scrolling back shows no new draw. One that arrives while its column is out
  // of view waits for it, and one of the column in view does not.
  await page.getByRole("button", { name: "Draw Maybe like again" }).scrollIntoViewIfNeeded();
  let release = () => {};
  server.forYouGate = new Promise((resolve) => {
    release = resolve;
  });
  await page.getByRole("button", { name: "Draw Maybe like again" }).click();
  await reveal("Listen again", 400);
  release();
  await expect(page.getByText("Example Work 1 from draw 2")).toBeAttached();
  await page.getByRole("button", { name: "Draw Listen again again" }).click();
  await expect.poll(reported).toEqual(["maybe_like", "listen_again", "try_new", "listen_again"]);
  await reveal("Maybe like", 400);
  await expect.poll(reported).toEqual(["maybe_like", "listen_again", "try_new", "listen_again", "maybe_like"]);
  expect(events).toHaveLength(20);
});

test("@desktop For you keeps each column in one row that moves to the works past its end", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  const events: RecommendationEventInput[] = [];
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    forYouDraws: [],
    forYouWorks: 6,
    recommendationEvents: events,
  };
  await mockSubscriptions(page, server);
  const maybeLike = page.getByRole("region", { name: "Maybe like" });
  const work = (ordinal: number) => maybeLike.getByRole("listitem", { name: `Example Work ${ordinal} from draw 1` });
  const left = maybeLike.getByRole("button", { name: "Scroll Maybe like left" });
  const right = maybeLike.getByRole("button", { name: "Scroll Maybe like right" });
  const reported = () =>
    events.filter((event) => event.contextId === "maybe_like").map((event) => `${event.rank}: ${event.workId}`);

  // Maybe like draws works 1, 4, 7, 10, 13, and 16; four whole cards fit.
  await page.goto("/for-you");
  await expect(work(10)).toBeInViewport({ ratio: 0.99 });
  await expect(work(13)).not.toBeInViewport();
  const tops = await maybeLike
    .getByRole("listitem")
    .evaluateAll((items) => items.map((item) => Math.round(item.getBoundingClientRect().top)));
  expect(new Set(tops).size).toBe(1);
  await expect(left).toBeDisabled();
  // A work past the row's end has not been shown.
  await expect.poll(reported).toEqual(["1: 1", "2: 4", "3: 7", "4: 10"]);

  await right.click();
  await expect(work(16)).toBeInViewport({ ratio: 0.99 });
  await expect(right).toBeDisabled();
  await expect(left).toBeEnabled();
  await expect.poll(reported).toEqual(["1: 1", "2: 4", "3: 7", "4: 10", "5: 13", "6: 16"]);

  // The details a card opens over the next column are not cut at the row's edge.
  await work(16).hover();
  await expect(work(16).getByRole("button", { name: "Mark: Unmarked" })).toBeInViewport({ ratio: 0.99 });

  // Coming back from a work finds the row where it was left.
  await work(16).getByRole("link", { name: "Example Work 16 from draw 1" }).click();
  await expect(page).not.toHaveURL(/\/for-you$/);
  await page.goBack();
  await expect(work(16)).toBeInViewport({ ratio: 0.99 });
  await left.click();
  await expect(work(1)).toBeInViewport({ ratio: 0.99 });
});

test("For you leaves showings to a server that records them at the draw", async ({ page }) => {
  const events: RecommendationEventInput[] = [];
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    forYouDraws: [],
    recordsForYouDraws: true,
    recommendationEvents: events,
  };
  await mockSubscriptions(page, server);
  await page.goto("/for-you");
  const work = page.getByText("Example Work 1 from draw 1");
  await expect(work).toBeVisible();
  await work.click();
  // Opens are reported either way, and nothing was reported before this one.
  await expect.poll(() => events.map((event) => event.eventType)).toEqual(["open"]);
});

test("Demo shows a sample feed without actions", async ({ page }) => {
  const server: SubscriptionServer = {
    requests: [],
    feedQueries: [],
    demo: true,
    feed: releaseFeedPageFixture([releaseFeedFamilyFixture({ unread: true })], { demo: true }),
  };
  await mockSubscriptions(page, server);
  await page.goto("/discover");

  const entry = page.getByRole("region", { name: "New releases", exact: true }).getByRole("listitem");
  await expect(entry).toContainText("Example Work 1");
  await expect(entry.getByRole("button", { name: "Add to Availability Watch" })).toHaveCount(0);
  expect(server.requests.some((request) => request.path === "/api/subscriptions/feed/seen")).toBe(false);
});
