import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const zhHansModule = "@/i18n/resources/zh-Hans";

/** Starts a fresh copy of the i18n module for a browser that prefers `language`. */
async function startWith(language: string) {
  vi.stubGlobal("navigator", { languages: [language], language });
  const { default: i18n } = await import("@/i18n");
  const { renderInStartupLocale, STARTUP_LOCALE_TIMEOUT_MS } = await import("@/i18n/startup");
  const rendered: string[] = [];
  renderInStartupLocale(() => rendered.push(i18n.t("account.signIn")));
  return { i18n, rendered, timeout: STARTUP_LOCALE_TIMEOUT_MS };
}

describe("startup language", () => {
  beforeEach(() => {
    vi.resetModules();
    vi.stubGlobal("document", { documentElement: { lang: "en" } });
  });

  afterEach(() => {
    vi.doUnmock(zhHansModule);
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("renders English without waiting", async () => {
    const { i18n, rendered } = await startWith("en-GB");

    expect(rendered).toEqual([i18n.t("account.signIn", { lng: "en" })]);
  });

  it.each([
    ["zh-CN", "zh-Hans"],
    ["zh-TW", "zh-Hant"],
    ["ja-JP", "ja"],
    ["ko-KR", "ko"],
  ])("renders a %s browser only once %s is loaded", async (language, locale) => {
    const { i18n, rendered } = await startWith(language);
    expect(rendered).toEqual([]);

    await vi.waitFor(() => expect(rendered).toHaveLength(1));
    expect(rendered[0]).toBe(i18n.getResource(locale, "translation", "account.signIn"));
    expect(rendered[0]).not.toBe(i18n.getResource("en", "translation", "account.signIn"));
    expect(document.documentElement.lang).toBe(locale);
  });

  it("renders in English when the language fails to load", async () => {
    vi.doMock(zhHansModule, () => {
      throw new Error("chunk unavailable");
    });
    const { i18n, rendered } = await startWith("zh-CN");

    await vi.waitFor(() => expect(rendered).toEqual([i18n.t("account.signIn", { lng: "en" })]));
    expect(document.documentElement.lang).toBe("en");
  });

  it("renders in English when the language stalls, and once only", async () => {
    let arrive = () => {};
    const stalled = new Promise<void>((resolve) => (arrive = resolve));
    vi.doMock(zhHansModule, async () => {
      await stalled;
      return { zhHansResource: { "zh-Hans": { translation: { account: { signIn: "登录" } } } } };
    });
    vi.useFakeTimers();
    const { i18n, rendered, timeout } = await startWith("zh-CN");

    await vi.advanceTimersByTimeAsync(timeout - 1);
    expect(rendered).toEqual([]);
    await vi.advanceTimersByTimeAsync(1);
    const english = i18n.t("account.signIn", { lng: "en" });
    expect(rendered).toEqual([english]);

    // A late arrival is left to LocaleProvider, which knows the current choice.
    vi.useRealTimers();
    arrive();
    await vi.waitFor(() => expect(i18n.hasResourceBundle("zh-Hans", "translation")).toBe(true));
    expect(i18n.language).toBe("en");
    expect(rendered).toEqual([english]);
  });
});
