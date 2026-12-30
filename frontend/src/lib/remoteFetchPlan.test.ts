import { readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

import i18n from "@/i18n";

import type { RemoteWorkSavePlan } from "./api";
import {
  fetchRootConflictText,
  formatRemoteFetchPlanConflict,
  hasRemoteFetchConflicts,
  targetConflictText,
} from "./remoteFetchPlan";

/** The codes a Go file declares as constants with a name that starts so. */
function serverCodes(file: string, prefix: string) {
  const source = readFileSync(new URL(`../../../backend/internal/httpapi/${file}`, import.meta.url), "utf8");
  return [...source.matchAll(new RegExp(`\\b${prefix}\\w+ += "([a-z_]+)"`, "gu"))].map((match) => match[1]);
}

describe("remote Fetch plan conflicts", () => {
  // A code without a text would show the server's English reason.
  it("words each code of the server in the UI language", async () => {
    const targets = serverCodes("fetch_target_conflict.go", "targetConflict");
    const roots = serverCodes("remote_fetch_root.go", "fetchRoot");
    expect(targets).toContain("different_size");
    expect(roots).toContain("not_managed");
    await i18n.changeLanguage("zh-Hans");
    try {
      for (const targetConflictCode of targets) {
        const text = targetConflictText({ targetConflictCode, targetConflictReason: "Example server text" });
        expect(text, targetConflictCode).not.toBe("Example server text");
      }
      for (const code of roots) {
        const review = {
          rootPath: "",
          status: "conflict" as const,
          conflict: true,
          code,
          message: "Example server text",
        };
        expect(fetchRootConflictText(review), code).not.toBe("Example server text");
      }
      expect(
        targetConflictText({
          targetConflictCode: "duplicate_target",
          targetConflictWith: "example/other.mp3",
          targetConflictReason: "Example server text",
        }),
      ).toContain("example/other.mp3");
    } finally {
      await i18n.changeLanguage("en");
    }
  });

  it("keeps the server's text without a code or for a code of a newer server", () => {
    const targetConflictReason = "Example server text";
    expect(targetConflictText({ targetConflictReason })).toBe(targetConflictReason);
    expect(targetConflictText({ targetConflictReason, targetConflictCode: "example_new_code" })).toBe(
      targetConflictReason,
    );
  });

  it("reports a Fetch-root ownership conflict without a synthetic file item", () => {
    const plan: RemoteWorkSavePlan = {
      sourceId: 7,
      primaryCode: "RJ00000000",
      saveRoot: "example_remote_a/RJ/000/RJ00000000",
      fetchRoot: {
        rootPath: "example_remote_a",
        status: "conflict",
        conflict: true,
        message: "This Fetch folder already exists and is not managed by Kikoto.",
      },
      localFiles: [],
      items: [],
      summary: { total: 0, skipExisting: 0, cacheHit: 0, cacheDownload: 0, promote: 0, conflict: 1 },
      preparation: {
        requestedCode: "RJ00000000",
        canonicalCode: "RJ00000000",
        metadataStatus: "complete",
        warnings: [],
        editions: [],
      },
    };

    expect(hasRemoteFetchConflicts(plan)).toBe(true);
    expect(formatRemoteFetchPlanConflict(plan)).toContain("example_remote_a");
    expect(formatRemoteFetchPlanConflict(plan)).toContain("not managed by Kikoto");
  });
});
