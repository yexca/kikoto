import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import type { LibrarySource, RecentlyPlayedWorksResponse } from "../../src/lib/api";
import {
  anonymousAuthState,
  appUpdateFixture,
  authenticatedStateFixture,
  runtimeSettingsFixture,
  worksPageFixture,
  type ApiErrorBody,
} from "./fixtures/api";

const appVersion = readFileSync(resolve(__dirname, "../../../VERSION"), "utf8").trim();

async function mockAppShell(page: Page, anonymousAccessEnabled = true, onLibraryRequest: () => void = () => undefined) {
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/auth/me") {
      await route.fulfill({ json: anonymousAuthState });
      return;
    }
    if (url.pathname === "/api/runtime-settings") {
      await route.fulfill({ json: runtimeSettingsFixture({ mode: "production", anonymousAccessEnabled }) });
      return;
    }
    if (url.pathname === "/api/app-update") {
      await route.fulfill({ json: appUpdateFixture(appVersion) });
      return;
    }
    if (url.pathname === "/api/works") {
      onLibraryRequest();
      await route.fulfill({ json: worksPageFixture([]) });
      return;
    }
    if (url.pathname === "/api/library-sources") {
      await route.fulfill({ json: [] satisfies LibrarySource[] });
      return;
    }
    if (url.pathname === "/api/recently-played-works") {
      await route.fulfill({ json: { works: [] } satisfies RecentlyPlayedWorksResponse });
      return;
    }
    await route.fulfill({ status: 404, json: { error: "Not mocked" } satisfies ApiErrorBody });
  });
}

test("@smoke requires sign-in before mounting the library when anonymous access is off", async ({ page }) => {
  let libraryRequests = 0;
  await mockAppShell(page, false, () => {
    libraryRequests += 1;
  });
  await page.goto("/");

  await expect(page.getByRole("heading", { name: "Sign in to Kikoto", exact: true })).toBeVisible();
  await expect(page.locator("footer").getByRole("button", { name: "Library", exact: true })).toHaveCount(0);
  expect(libraryRequests).toBe(0);
});

test("a server outage at startup offers a retry instead of the sign-in page", async ({ page }) => {
  await mockAppShell(page, false);
  let serverDown = true;
  await page.route("**/api/auth/me", async (route) => {
    if (!serverDown) {
      await route.fulfill({ json: authenticatedStateFixture() });
      return;
    }
    await route.fulfill({ status: 503, json: { error: "Service unavailable" } satisfies ApiErrorBody });
  });
  await page.goto("/");

  const notice = page.getByRole("alert");
  await expect(notice.getByRole("heading", { name: "Can't reach Kikoto" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Sign in to Kikoto", exact: true })).toHaveCount(0);

  serverDown = false;
  await notice.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(page.locator("footer").getByRole("button", { name: "Library", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Sign in to Kikoto", exact: true })).toHaveCount(0);
});

// The session ends on the server while the app stays open, as when it expires.
async function mockEndingSession(page: Page, { refusedPath }: { refusedPath?: string } = {}) {
  await mockAppShell(page, false);
  const session = { signedIn: true };
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/auth/me") {
      await route.fulfill({ json: session.signedIn ? authenticatedStateFixture() : anonymousAuthState });
      return;
    }
    if (!session.signedIn && path === refusedPath) {
      await route.fulfill({
        status: 401,
        json: { error: "login required", code: "authentication_required" } satisfies ApiErrorBody,
      });
      return;
    }
    await route.fallback();
  });
  return session;
}

test("a request refused for an ended session returns to the sign-in page", async ({ page }) => {
  const session = await mockEndingSession(page, { refusedPath: "/api/circles" });
  await page.goto("/");
  await expect(page.locator("footer").getByRole("button", { name: "Library", exact: true })).toBeVisible();

  session.signedIn = false;
  await page.locator("footer").getByRole("button", { name: "Circles", exact: true }).click();

  await expect(page.getByRole("heading", { name: "Sign in to Kikoto", exact: true })).toBeVisible();
});

test("returning to the foreground after a while notices an ended session", async ({ page }) => {
  await page.clock.install();
  const session = await mockEndingSession(page);
  await page.goto("/");
  await expect(page.locator("footer").getByRole("button", { name: "Library", exact: true })).toBeVisible();

  session.signedIn = false;
  await page.clock.fastForward(61_000);
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));

  await expect(page.getByRole("heading", { name: "Sign in to Kikoto", exact: true })).toBeVisible();
});

test("@smoke renders the anonymous library shell", async ({ page }) => {
  await mockAppShell(page);
  await page.goto("/");

  await expect(page.locator("footer").getByRole("button", { name: "Library", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Sign in", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Account menu" })).toHaveCount(0);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  const accountSheet = page.getByRole("dialog", { name: "Account" });
  await expect(accountSheet).toBeVisible();
  await expect(accountSheet.getByRole("button", { name: "Sign in", exact: true })).toBeVisible();
  // On phones Appearance is a view of the account panel instead of a header control.
  await expect(accountSheet.getByRole("button", { name: /^Appearance/ })).toBeVisible();
  await expect(page.locator("header").getByRole("button", { name: "Open appearance settings" })).toHaveCount(0);
  // Anonymous visitors choose the UI language here but have no personal metadata language.
  await accountSheet.getByRole("button", { name: /^Language/ }).click();
  await expect(accountSheet.getByRole("combobox", { name: "UI language" })).toBeVisible();
  await expect(accountSheet.getByRole("combobox", { name: "Preferred metadata language" })).toHaveCount(0);
});

test("@smoke opens About without an update icon when current", async ({ page }) => {
  await mockAppShell(page);
  await page.goto("/about");

  await expect(page.getByRole("heading", { name: "About", exact: true })).toBeVisible();
  const identity = page.getByRole("region", { name: "About Kikoto", exact: true });
  await expect(identity.getByText(appVersion, { exact: true })).toBeVisible();
  await expect(identity.getByRole("link", { name: /Update available/ })).toHaveCount(0);
});

test("About lists reference projects compactly until details are requested", async ({ page }) => {
  await mockAppShell(page);
  await page.goto("/about");

  const references = page.getByRole("region", { name: "Reference projects", exact: true });
  const note = references.getByText("Reports that combine playback position with listening time.");
  await expect(references.getByText("Playback reporting", { exact: true })).toBeVisible();
  await expect(references.getByRole("link", { name: "advplyr/audiobookshelf" })).toBeVisible();
  await expect(note).toHaveCount(0);

  await references.getByRole("button", { name: "Show details", exact: true }).click();
  await expect(note).toBeVisible();
  await expect(references.getByRole("link", { name: "advplyr/audiobookshelf" })).toBeVisible();

  await references.getByRole("button", { name: "Hide details", exact: true }).click();
  await expect(note).toHaveCount(0);
});

test("About project links keep their touch area on their own button", async ({ page }) => {
  await mockAppShell(page);
  await page.goto("/about");

  // A touch area that escapes its link would take every tap and scroll on the page.
  const references = page.getByRole("region", { name: "Reference projects", exact: true });
  await references.getByRole("link", { name: "advplyr/audiobookshelf" }).tap({ trial: true, timeout: 2_000 });
  await page
    .getByText("Your personal audio library, built around listening.", { exact: true })
    .tap({ trial: true, timeout: 2_000 });
});
