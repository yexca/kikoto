import { readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

import { appCompatibility, CLIENT_API_LEVEL, githubReleaseURL, MIN_SERVER_API_LEVEL } from "./versioning";

describe("API level compatibility", () => {
  const client = { apiLevel: 4, minServerApiLevel: 2 };

  it("accepts a server of the same level", () => {
    expect(appCompatibility({ apiLevel: 4, minClientApiLevel: 1 }, client)).toBe("compatible");
  });

  it("offers an update while both sides still support each other", () => {
    expect(appCompatibility({ apiLevel: 5, minClientApiLevel: 4 }, client)).toBe("client-update-available");
    expect(appCompatibility({ apiLevel: 2, minClientApiLevel: 1 }, client)).toBe("server-update-available");
  });

  it("requires an update once either side has dropped the other", () => {
    expect(appCompatibility({ apiLevel: 6, minClientApiLevel: 5 }, client)).toBe("client-update-required");
    expect(appCompatibility({ apiLevel: 1, minClientApiLevel: 1 }, client)).toBe("server-update-required");
  });

  it("counts a server that declares no usable level as level 0", () => {
    expect(appCompatibility({}, { apiLevel: 1, minServerApiLevel: 0 })).toBe("server-update-available");
    expect(appCompatibility({}, { apiLevel: 1, minServerApiLevel: 1 })).toBe("server-update-required");
    expect(appCompatibility({ apiLevel: "9" as unknown as number }, client)).toBe("server-update-required");
  });

  it("matches the levels recorded in the shared contract", () => {
    const contract = JSON.parse(readFileSync(new URL("../../../contract/api.json", import.meta.url), "utf8"));
    expect({ apiLevel: CLIENT_API_LEVEL, minServerApiLevel: MIN_SERVER_API_LEVEL }).toEqual({
      apiLevel: contract.apiLevel,
      minServerApiLevel: contract.minServerApiLevel,
    });
  });
});

describe("release links", () => {
  it("builds exact release links and falls back safely for development versions", () => {
    expect(githubReleaseURL("v0.2.0")).toBe("https://github.com/yexca/kikoto/releases/tag/v0.2.0");
    expect(githubReleaseURL("development")).toBe("https://github.com/yexca/kikoto/releases/latest");
  });
});
