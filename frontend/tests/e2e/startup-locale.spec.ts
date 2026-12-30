import { expect, test, type Page } from "@playwright/test";
import {
  anonymousAuthState,
  authenticatedStateFixture,
  currentUserFixture,
  runtimeSettingsFixture,
} from "./fixtures/api";
import { mockApplication, persistedTrack, seedPlayer, silentWav } from "./fixtures/player-library";

/** Holds a deferred language's module, in development and production builds, until released. */
async function holdLocale(page: Page, locale: string) {
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route(new RegExp(`/resources/${locale}\\.ts|/assets/${locale}-[^/]+\\.js`), async (route) => {
    await held;
    await route.continue();
  });
  return release;
}

test.describe("with a Chinese browser", () => {
  test.use({ locale: "zh-CN" });

  test("startup shows no English before the translated sign-in page", async ({ page }) => {
    await mockApplication(page);
    await page.route("**/api/auth/me", (route) => route.fulfill({ json: anonymousAuthState }));
    await page.route("**/api/runtime-settings", (route) =>
      route.fulfill({ json: runtimeSettingsFixture({ mode: "production", anonymousAccessEnabled: false }) }),
    );
    await page.addInitScript(() => {
      const shown: string[] = [];
      Object.assign(window, { shown });
      new MutationObserver(() => {
        const text = document.getElementById("root")?.textContent;
        if (text && text !== shown.at(-1)) shown.push(text);
      }).observe(document, { subtree: true, childList: true, characterData: true });
    });
    const requested = page.waitForRequest(/\/zh-Hans[.-]/);
    const release = await holdLocale(page, "zh-Hans");
    // The entry module has run by this event, and two frames let a render it started reach the page.
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await requested;
    await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    release();

    await expect(page.getByRole("heading", { name: "登录 Kikoto", exact: true })).toBeVisible();
    await expect(page.locator("html")).toHaveAttribute("lang", "zh-Hans");
    const shown = await page.evaluate(() => (window as Window & { shown?: string[] }).shown ?? []);
    expect(shown.length).toBeGreaterThan(0);
    expect(shown.filter((text) => !/\p{Script=Han}/u.test(text))).toEqual([]);
  });
});

test("a language chosen on the sign-in page stays for an account that has none", async ({ page }) => {
  await mockApplication(page);
  const account = authenticatedStateFixture(currentUserFixture({ uiLocale: "auto" }));
  let signedIn = false;
  await page.route("**/api/auth/me", (route) => route.fulfill({ json: signedIn ? account : anonymousAuthState }));
  await page.route("**/api/auth/login", (route) => {
    signedIn = true;
    return route.fulfill({ json: account });
  });
  await page.route("**/api/runtime-settings", (route) =>
    route.fulfill({ json: runtimeSettingsFixture({ mode: "production", anonymousAccessEnabled: false }) }),
  );
  await page.goto("/");
  await page.getByRole("combobox", { name: "UI language" }).selectOption({ label: "日本語" });
  await expect(page.getByRole("heading", { name: "Kikoto にログイン" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Kikoto にログイン" })).toBeVisible();

  await page.getByLabel("ユーザー名").fill("synthetic-user");
  await page.getByLabel("パスワード").fill("synthetic-password");
  await page.getByRole("button", { name: "ログイン", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Kikoto にログイン" })).toBeHidden();
  await expect(page.locator("html")).toHaveAttribute("lang", "ja");
});

test("the account's saved language arrives without interrupting playback", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true });
  const account = currentUserFixture({ devMode: true, uiLocale: "ja" });
  await page.route("**/api/auth/me", (route) => route.fulfill({ json: authenticatedStateFixture(account) }));
  await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) =>
    route.fulfill({ status: 200, contentType: "audio/wav", body: silentWav(30) }),
  );
  await seedPlayer(page, persistedTrack, account.id);
  const release = await holdLocale(page, "ja");
  await page.goto("/");
  await page.getByText("Test track.wav", { exact: true }).click();
  await page.getByRole("button", { name: "Play", exact: true }).click();
  const audio = page.locator("audio");
  await expect(audio).toHaveJSProperty("paused", false);
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  const playing = await audio.elementHandle();

  release();
  await expect(page.locator("html")).toHaveAttribute("lang", "ja");
  await expect(page.getByRole("button", { name: "一時停止", exact: true })).toBeVisible();
  expect(await playing!.evaluate((element) => element.isConnected && !(element as HTMLAudioElement).paused)).toBe(true);
});
