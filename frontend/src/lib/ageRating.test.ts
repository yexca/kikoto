import { afterEach, describe, expect, it } from "vitest";

import i18n, { ensureUiLocale, type ResolvedUiLocale } from "@/i18n";

import { ageRatingMatches, ageRatingPresentation, normalizeAgeRating } from "./ageRating";

afterEach(async () => {
  await i18n.changeLanguage("en");
});

describe("age rating presentation", () => {
  it("normalizes known ratings and leaves missing ratings hidden on cards", () => {
    expect(ageRatingPresentation("adult")).toMatchObject({ label: "R18", known: true });
    expect(ageRatingPresentation("R-15")).toMatchObject({ label: "R15", known: true });
    expect(ageRatingPresentation("all ages")).toMatchObject({ label: "All ages", known: true });
    expect(ageRatingPresentation("")).toMatchObject({ known: false });
  });

  it.each([
    ["ja", "全年齢"],
    ["ko", "전체 연령"],
    ["zh-Hans", "全年龄"],
    ["zh-Hant", "全年齡"],
  ] satisfies [ResolvedUiLocale, string][])(
    "names the all-ages rating in %s, as a search value too",
    async (locale, label) => {
      await ensureUiLocale(locale);
      await i18n.changeLanguage(locale);
      expect(ageRatingPresentation("general").label).toBe(label);
      expect(normalizeAgeRating(label)).toBe("general");
    },
  );
});

describe("age rating search", () => {
  it("matches the displayed category across provider aliases", () => {
    for (const value of ["adult", "R18", "r-18", "18"]) {
      expect(ageRatingMatches(value, ageRatingPresentation("adult").label)).toBe(true);
    }
    for (const value of ["general", "all ages", "全年齢", "全年龄", "全年齡"]) {
      expect(normalizeAgeRating(value)).toBe("general");
      expect(ageRatingMatches(value, "all")).toBe(true);
    }
    expect(ageRatingMatches("r15", "R-15")).toBe(true);
    expect(ageRatingMatches("adult", "R15")).toBe(false);
    expect(ageRatingMatches("", "R18")).toBe(false);
  });
});
