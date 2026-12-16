import type { Page } from "@playwright/test";

import type {
  DLTreeCircle,
  DLTreeFallback,
  DLTreeNewPage,
  DLTreePage,
  DLTreePicks,
  DLTreeSummary,
  DLTreeWorkItem,
  OpenListCards,
} from "../../../src/lib/api";
import { syntheticWorkCode } from "../../../src/test-support/workCode";
import {
  authenticatedStateFixture,
  releaseFeedPageFixture,
  rolePermissions,
  workFixture,
  type ApiErrorBody,
} from "./api";

/** A listed work the library does not hold; `described` says what its card shows. */
export function listedItemFixture(
  ordinal: number,
  described: DLTreeFallback["described"] = "card",
  overrides: Partial<DLTreeWorkItem> = {},
): DLTreeWorkItem {
  const code = syntheticWorkCode("RJ", ordinal);
  return {
    code,
    work: null,
    inLibrary: false,
    ownership: "none",
    watched: false,
    addedAt: "2026-10-14T09:00:00Z",
    sources: [{ sourceId: 9, displayName: "Example List" }],
    fallback: {
      code,
      title: `Example Listed Work ${ordinal}`,
      circle: "Example Circle 1",
      voiceActors: described === "card" ? ["Example Voice 1"] : [],
      tags: described === "card" ? ["Example Tag"] : [],
      saleDate: described === "card" ? "2026-10-01" : "",
      workType: "",
      rating: described === "card" ? 4.5 : null,
      ratingCount: described === "card" ? 120 : null,
      sales: described === "card" ? 800 : null,
      sizeBytes: null,
      coverUrl: "",
      dlsiteUrl: "",
      described,
    },
    ...overrides,
  };
}

/** A listed work the library holds a local copy of. */
export function ownedListedItemFixture(ordinal: number): DLTreeWorkItem {
  const code = syntheticWorkCode("RJ", ordinal);
  return {
    ...listedItemFixture(ordinal),
    work: workFixture({ id: ordinal, primaryCode: code, title: `Example Owned Work ${ordinal}` }),
    inLibrary: true,
    ownership: "local",
  };
}

export function listedSummaryFixture(overrides: Partial<DLTreeSummary> = {}): DLTreeSummary {
  return {
    enabled: true,
    sources: [{ sourceId: 9, displayName: "Example List", fields: [] }],
    fields: [],
    coverage: { codes: 200, described: 20, found: 60, notFound: 10, remaining: 110, foundOlderThan: {} },
    newSeenAt: "2026-10-10T00:00:00Z",
    newUnseen: 2,
    ...overrides,
  };
}

export function listedCircleFixture(overrides: Partial<DLTreeCircle> = {}): DLTreeCircle {
  return {
    name: "Example Circle 1",
    circleId: null,
    total: 12,
    local: 3,
    remote: 2,
    unowned: 7,
    coverCode: syntheticWorkCode("RJ", 1),
    coverUrl: "",
    followed: false,
    affinity: 0,
    ...overrides,
  };
}

/** A directed card fill of the liked circles' listed works, `done` of `codes` asked. */
export function directedFillCardsFixture(overrides: Partial<OpenListCards> = {}): OpenListCards {
  return {
    codes: 40,
    described: 0,
    found: 10,
    notFound: 0,
    remaining: 30,
    foundOlderThan: {},
    running: true,
    waiting: false,
    path: "",
    kind: "fill",
    retry: false,
    auto: false,
    cacheCovers: false,
    current: "",
    done: 10,
    left: 30,
    failed: 0,
    stopReason: null,
    etaSeconds: 60,
    secondsPerRequest: 2,
    ...overrides,
  };
}

/** Stands for an answer of JSON `null`. */
const jsonNull = Symbol("json null");

export type ListedServer = {
  summary: DLTreeSummary;
  newPage: DLTreeNewPage;
  works: DLTreePage<DLTreeWorkItem>;
  circles: DLTreePage<DLTreeCircle>;
  picks: DLTreePicks;
  /** The directed fill `GET /api/dltree/picks/fill` answers; DELETE stops it. */
  picksFill?: OpenListCards | null;
  /** Every request to the DLTree endpoints, as `METHOD path?query`. */
  requests: string[];
};

/** Answers the Discover page's requests with the DLTree endpoints `server` describes. */
export async function mockListed(page: Page, server: ListedServer) {
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (url.pathname.startsWith("/api/dltree/"))
      server.requests.push(`${request.method()} ${url.pathname}${url.search}`);
    const json = (() => {
      switch (url.pathname) {
        case "/api/auth/me":
          return authenticatedStateFixture({ role: "admin", permissions: rolePermissions.admin });
        case "/api/subscriptions/feed":
          return releaseFeedPageFixture();
        case "/api/subscriptions/feed/unread":
          return { count: 0 };
        case "/api/dltree/summary":
          return server.summary;
        case "/api/dltree/new/seen":
          server.summary = { ...server.summary, newUnseen: 0, newSeenAt: "2026-10-15T00:00:00Z" };
          return server.summary;
        case "/api/dltree/new":
          return server.newPage;
        case "/api/dltree/works":
          return server.works;
        case "/api/dltree/types":
          return { items: [] };
        case "/api/dltree/circles":
          return server.circles;
        case "/api/dltree/picks":
          return server.picks;
        case "/api/dltree/picks/fill":
          if (request.method() === "DELETE" && server.picksFill) {
            server.picksFill = { ...server.picksFill, running: false, stopReason: "canceled" };
          }
          return server.picksFill ?? jsonNull;
        default:
          return null;
      }
    })();
    await route.fulfill(
      json === null
        ? { status: 404, json: { error: `Not mocked: ${url.pathname}` } satisfies ApiErrorBody }
        : json === jsonNull
          ? { contentType: "application/json", body: "null" }
          : { json },
    );
  });
}
