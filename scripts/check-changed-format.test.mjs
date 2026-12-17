import assert from "node:assert/strict";
import test from "node:test";

import { chunks, goTargets, prettierTargets } from "./check-changed-format.mjs";

test("checks with Prettier the files the frontend's format:check script covers", () => {
  assert.deepEqual(
    prettierTargets([
      "frontend/src/player/dock/PlayerMenus.tsx",
      "frontend/src/index.css",
      "frontend/tests/e2e/player.spec.ts",
      "frontend/public/sw.js",
      "frontend/vite.config.ts",
      "frontend/eslint.config.mjs",
      "scripts/check-sensitive.mjs",
      "frontend/src/assets/icon.svg",
      "frontend/android/app/build.gradle",
      "frontend/scripts/nested/tool.mjs",
      "frontend/package.json",
      "docs/user/en/playback.md",
      "backend/internal/record/store.go",
    ]),
    [
      "src/player/dock/PlayerMenus.tsx",
      "src/index.css",
      "tests/e2e/player.spec.ts",
      "public/sw.js",
      "vite.config.ts",
      "eslint.config.mjs",
      "../scripts/check-sensitive.mjs",
    ],
  );
});

test("checks with gofmt the Go source of the backend and the scripts", () => {
  assert.deepEqual(
    goTargets([
      "backend/internal/record/store.go",
      "backend/internal/record/store_test.go",
      "scripts/check-go-format.go",
      "frontend/src/main.tsx",
      "docs/notes.go.md",
    ]),
    [
      "internal/record/store.go",
      "internal/record/store_test.go",
      "../scripts/check-go-format.go",
    ],
  );
});

test("splits long file lists into short command lines", () => {
  assert.deepEqual(chunks(["a", "b", "c"], 2), [["a", "b"], ["c"]]);
  assert.deepEqual(chunks([], 2), []);
});
