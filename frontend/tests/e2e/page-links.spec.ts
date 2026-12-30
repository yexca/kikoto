import { expect, test, type BrowserContext, type Page } from "@playwright/test";

import { showFullWorkCards, showSimpleWorkCards } from "./fixtures/library-view";
import { mockApplication, work } from "./fixtures/player-library";

const workPath = `/${work.primaryCode}`;

/** The address a click opens in a new tab. The tab itself gets no server. */
async function openedTab(context: BrowserContext, click: () => Promise<void>) {
  const opened = context.waitForEvent("page");
  await click();
  const tab = await opened;
  await tab.waitForURL((url) => url.protocol.startsWith("http"));
  const { pathname, search } = new URL(tab.url());
  await tab.close();
  return pathname + search;
}

const location = (page: Page) => page.evaluate(() => window.location.pathname + window.location.search);

for (const [layout, showCards] of [
  ["full", showFullWorkCards],
  ["simple", showSimpleWorkCards],
] as const) {
  test(`@desktop a ${layout} work card is a link that its own controls lie above`, async ({ page, context }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await context.route("**/api/**", (route) => route.abort());
    await showCards(page);
    await mockApplication(page);
    await page.goto("/");

    const card = page.getByTestId("work-card");
    const link = card.getByRole("link", { name: work.title, exact: true });
    const href = await link.getAttribute("href");
    const home = await location(page);

    // Anywhere on the card belongs to the link, such as its cover.
    expect(await openedTab(context, () => card.click({ button: "middle", position: { x: 60, y: 60 } }))).toBe(href);
    expect(await openedTab(context, () => link.click({ modifiers: ["ControlOrMeta"] }))).toBe(href);
    expect(await location(page)).toBe(home);

    // A control on the card does its own work.
    await card.hover();
    await card.getByRole("button", { name: work.circle, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/circles/${work.circleExternalId}$`));
    await page.goBack();

    // A plain click and the keyboard open the same address in place.
    await link.focus();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { name: work.title, exact: true })).toBeVisible();
    expect(await location(page)).toBe(href);
    await page.goBack();
    await expect.poll(() => location(page)).toBe(home);
  });
}

test("@desktop a sidebar item opens in a new tab, and a work opened that way belongs to Library", async ({
  page,
  context,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await context.route("**/api/**", (route) => route.abort());
  await mockApplication(page);
  await page.goto("/circles");
  const sidebar = page.locator("aside nav");
  await expect(page).toHaveURL(/\/circles\?/);
  const circles = await location(page);
  const about = sidebar.getByRole("link", { name: "About", exact: true });

  expect(await openedTab(context, () => about.click({ modifiers: ["ControlOrMeta"] }))).toBe("/about");
  expect(await openedTab(context, () => about.click({ button: "middle" }))).toBe("/about");
  expect(await location(page)).toBe(circles);

  // The new tab itself starts without history state.
  const tab = await context.newPage();
  await mockApplication(tab);
  await tab.goto(workPath);
  await expect(tab.getByRole("heading", { name: work.title, exact: true })).toBeVisible();
  await expect(tab.locator("aside nav").getByRole("link", { name: "Library", exact: true })).toHaveAttribute(
    "aria-current",
    "page",
  );
  await tab.locator("header").getByRole("button", { name: "Back", exact: true }).click();
  await expect(tab).toHaveURL((url) => url.pathname === "/");
  await expect(tab.getByTestId("work-card")).toBeVisible();
});

test("the tab title names the section or the item on show and never the page before it", async ({ page }) => {
  let releaseDetail = () => {};
  const detail = new Promise<void>((resolve) => {
    releaseDetail = resolve;
  });
  const voicedWork = {
    ...work,
    voiceActors: ["Example Voice"],
    voiceCredits: [{ personId: 7, routeKey: "00000001", displayName: "Example Voice" }],
  };
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    work: voicedWork,
    beforeWorkDetailResponse: () => detail,
  });

  // A title that has not loaded leaves the section's name.
  await page.goto(workPath);
  await expect(page).toHaveTitle("Library · Kikoto");
  releaseDetail();
  await expect(page).toHaveTitle(`${work.title} · Kikoto`);

  await page.getByRole("button", { name: "Example Voice", exact: true }).first().click();
  await expect(page).toHaveTitle("Example Voice · Kikoto");
  await page.goBack();
  await expect(page).toHaveTitle(`${work.title} · Kikoto`);
  await page.locator("footer").getByRole("button", { name: "Circles", exact: true }).click();
  await expect(page).toHaveTitle("Circles · Kikoto");

  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  const account = page.getByRole("dialog", { name: "Account" });
  await account.getByRole("button", { name: /^Language/ }).click();
  await account.getByRole("combobox", { name: "UI language" }).click();
  await page.getByRole("option", { name: "日本語", exact: true }).click();
  await expect(page).toHaveTitle("サークル · Kikoto");

  await page.goto("/no-such-page");
  await expect(page).toHaveTitle("Kikoto");
});
