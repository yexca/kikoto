import { expect, test } from "@playwright/test";

import { circleSummaryFixture, circleSummaryPageFixture } from "./fixtures/api";
import { mockApplication, seedPlayer, silentWav, work } from "./fixtures/player-library";

test("an outage is said once, keeps playback, and loads what it stopped when the server is back", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true });
  await seedPlayer(page, undefined, 1);
  await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) =>
    route.fulfill({ contentType: "audio/wav", body: silentWav(60) }),
  );
  await page.route("**/api/circles?*", (route) =>
    route.fulfill({
      json: circleSummaryPageFixture([circleSummaryFixture({ externalId: "RG00001", displayName: "Example Circle" })]),
    }),
  );
  let serverDown = false;
  await page.route("**/api/**", (route) => (serverDown ? route.abort("connectionrefused") : route.fallback()));

  await page.goto("/");
  await expect(page.getByText(work.title, { exact: true })).toBeVisible();
  await page.getByText("Test track.wav", { exact: true }).click();
  await page.getByRole("button", { name: "Play", exact: true }).click();
  const audio = page.locator("audio").first();
  const position = () => audio.evaluate((element: HTMLAudioElement) => element.currentTime);
  await expect.poll(position).toBeGreaterThan(0);
  await page.getByRole("button", { name: "Collapse player", exact: true }).click();

  serverDown = true;
  const outage = page.getByRole("status").filter({ hasText: "Can't connect to Kikoto." });
  // An action that fails for the outage raises no notice of its own.
  await page.getByRole("button", { name: "Mark: Unmarked" }).click();
  await page.getByRole("button", { name: "Want", exact: true }).click();
  await expect(outage).toBeVisible();
  // The loaded work stays, and a page that cannot load says only what is missing.
  await expect(page.getByText(work.title, { exact: true })).toBeVisible();
  await page.locator("footer").getByRole("button", { name: "Circles", exact: true }).click();
  await expect(page.getByText("Circles could not be loaded.", { exact: true })).toBeVisible();
  await expect(outage).toHaveCount(1);
  await expect(page.locator("[data-app-toast-region] > *")).toHaveCount(0);
  await expect(page.getByText("Failed to fetch")).toHaveCount(0);

  serverDown = false;
  const outageEndsAt = await position();
  await outage.getByRole("button", { name: "Retry now", exact: true }).click();
  await expect(outage).toHaveCount(0);
  await expect(page.getByText("Example Circle", { exact: true })).toBeVisible();
  await expect(page.locator("[data-app-toast-region] > *")).toHaveCount(0);
  await expect.poll(position).toBeGreaterThan(outageEndsAt);
});
