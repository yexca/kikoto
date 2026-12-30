import { afterEach, describe, expect, it, vi } from "vitest";

vi.hoisted(() => {
  (globalThis as typeof globalThis & { __APP_VERSION__: string }).__APP_VERSION__ = "test";
});

import i18n, { ensureUiLocale } from "@/i18n";
import type { MediaItem, SourcePresenceItem } from "@/lib/api";
import { formatCount, formatDateTime, languageLabel, languageShortLabel, workHasNoSource } from "./workDetailHelpers";

describe("work without a source", () => {
  const recorded = (type: string, availability: string) =>
    workHasNoSource({ sourcePresence: [{ type, availability } as SourcePresenceItem] });

  it("keeps a known local folder as a source while its files are missing or offline", () => {
    expect(recorded("local", "missing")).toBe(false);
    expect(recorded("local", "offline")).toBe(false);
    const offlineFile = { locations: [{ availability: "offline" }] } as MediaItem;
    expect(workHasNoSource({ sourcePresence: [], mediaItems: [offlineFile] })).toBe(false);
  });

  it("does not take the record of a source that lacks the work for a source", () => {
    expect(workHasNoSource({ sourcePresence: null })).toBe(true);
    expect(recorded("source", "missing")).toBe(true);
    expect(recorded("tracked", "unavailable")).toBe(true);
    expect(recorded("source", "available")).toBe(false);
    expect(recorded("tracked", "available")).toBe(false);
  });
});

describe("work detail times and counts", () => {
  afterEach(async () => {
    await i18n.changeLanguage("en");
  });

  it("follow the UI language and not the browser's", async () => {
    const time = "2026-01-02 12:00:00";
    expect(formatDateTime(time)).toContain("Jan 2, 2026");
    expect(formatCount(12345)).toBe("12,345");
    await ensureUiLocale("ko");
    await i18n.changeLanguage("ko");
    expect(formatDateTime(time)).toContain("2026. 1. 2.");
  });

  it("keep a value that names no time", () => {
    expect(formatDateTime("unknown")).toBe("unknown");
  });
});

describe("work detail language labels", () => {
  afterEach(async () => {
    await i18n.changeLanguage("en");
  });

  it("abbreviates each provider spelling of a language to one code", () => {
    expect(["ja", "ja-JP", "jpn"].map(languageShortLabel)).toEqual(["JA", "JA", "JA"]);
    expect(["zh", "zh-cn", "CHI_HANS"].map(languageShortLabel)).toEqual(["SC", "SC", "SC"]);
    expect(["zh-tw", "chi_hant"].map(languageShortLabel)).toEqual(["TC", "TC"]);
    expect(["en-us", "ko_kr", "spa"].map(languageShortLabel)).toEqual(["EN", "KO", "ES"]);
  });

  it("upper-cases an unlisted language tag and keeps any other spelling whole", () => {
    expect(languageShortLabel("ru-ru")).toBe("RU-RU");
    expect(languageShortLabel("Fan translation")).toBe("Fan translation");
    expect(languageShortLabel("")).toBe("Unknown language");
  });

  it("names languages in the interface language", async () => {
    expect(languageLabel("ja-jp")).toBe("Japanese");
    expect(languageLabel("spa")).toBe("Spanish");

    await ensureUiLocale("zh-Hans");
    await i18n.changeLanguage("zh-Hans");
    expect(languageLabel("ja-jp")).toBe(i18n.t("metadata.japanese"));
    expect(languageLabel("ja-jp")).not.toBe("Japanese");
    expect(languageLabel("spa")).toBe(new Intl.DisplayNames(["zh-Hans"], { type: "language" }).of("es"));
    expect(languageShortLabel("ja-jp")).toBe("JA");
  });
});
