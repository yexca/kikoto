import { describe, expect, it } from "vitest";

import type { DLTreeWorkItem } from "@/lib/api";

import { listedSearch, listedStateFromSearch, listingOnlyCodes, withAllFilters } from "./listedModel";

describe("Listed view address", () => {
  it("opens on unowned works with every default left out of the address", () => {
    const state = listedStateFromSearch("?view=listed");
    expect(state).toMatchObject({
      section: null,
      ownership: "unowned",
      browse: "works",
      worksOrder: "code",
      desc: true,
    });
    expect(listedSearch("?view=listed", state)).toBe("?view=listed");
  });

  it("keeps filters across a reload and leaves keys it does not own", () => {
    const search =
      "?view=listed&panel=x&section=all&source=3&browse=works&q=rain&ownership=all&tag=ASMR&tag=-Horror&order=added&desc=false&page=2";
    const state = listedStateFromSearch(search);
    expect(state).toMatchObject({
      section: "all",
      source: 3,
      q: "rain",
      ownership: "all",
      tags: ["ASMR", "-Horror"],
      worksOrder: "added",
      desc: false,
      page: 2,
    });
    expect(listedStateFromSearch(listedSearch(search, state))).toEqual(state);
    expect(new URLSearchParams(listedSearch(search, state)).get("panel")).toBe("x");
  });

  it("reads a circle order only when browsing circles", () => {
    expect(listedStateFromSearch("?browse=circles&order=added").circlesOrder).toBe("unowned");
    expect(listedStateFromSearch("?browse=circles&order=name").circlesOrder).toBe("name");
    expect(listedStateFromSearch("?order=name").worksOrder).toBe("code");
  });

  it("returns to All's first page when a filter changes", () => {
    const state = listedStateFromSearch("?view=listed&newPage=3&page=4");
    expect(withAllFilters(state, { ownership: "remote" })).toMatchObject({
      ownership: "remote",
      page: 1,
      newPage: 3,
      section: "all",
    });
  });
});

describe("listingOnlyCodes", () => {
  const item = (code: string, described: "card" | "listing", work: boolean): DLTreeWorkItem =>
    ({ code, work: work ? { id: 1 } : null, fallback: { described } }) as unknown as DLTreeWorkItem;

  it("names only the cards still waiting on a fill", () => {
    expect(
      listingOnlyCodes([
        item("RJ00000001", "listing", false),
        item("RJ00000002", "card", false),
        item("RJ00000003", "listing", true),
      ]),
    ).toEqual(["RJ00000001"]);
  });
});
