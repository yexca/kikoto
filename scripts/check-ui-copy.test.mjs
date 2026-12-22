import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { candidates, compare } from "./check-ui-copy.mjs";

test("does not treat TypeScript arrow functions and generics as UI copy", (t) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "kikoto-ui-copy-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const file = path.join(root, "fixture.tsx");
  fs.writeFileSync(
    file,
    [
      "const latest = runs.reduce<Run | null>((current, run) => run, null);",
      "const label = <span>Recent runs</span>;",
    ].join("\n"),
  );

  assert.deepEqual(
    Object.values(candidates(file)).map((values) => [...values]),
    [["text: Recent runs"]],
  );
});

test("reports new copy, and baseline entries that no longer occur", () => {
  const actual = { "src/kept.tsx": ["text: Kept", "text: Added"] };
  const baseline = {
    "src/kept.tsx": ["text: Kept", "text: Removed"],
    "src/gone.tsx": ["title: Gone"],
  };

  assert.deepEqual(compare(actual, baseline), {
    failures: ["src/kept.tsx: text: Added"],
    stale: ["src/kept.tsx: text: Removed", "src/gone.tsx: title: Gone"],
  });
});

test("fails on a stale entry until --update drops it", (t) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "kikoto-ui-copy-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const baseline = path.join(root, "ui-copy-baseline.json");
  const run = (...args) =>
    spawnSync(process.execPath, [
      fileURLToPath(new URL("./check-ui-copy.mjs", import.meta.url)),
      `--baseline=${baseline}`,
      ...args,
    ]);

  assert.equal(run("--update").status, 0);
  const recorded = JSON.parse(fs.readFileSync(baseline, "utf8"));
  fs.writeFileSync(
    baseline,
    JSON.stringify({
      ...recorded,
      "frontend/src/gone.tsx": ["text: Gone copy"],
    }),
  );

  const stale = run();
  assert.equal(stale.status, 1);
  assert.match(String(stale.stderr), /gone\.tsx: text: Gone copy/u);
  assert.match(String(stale.stderr), /--update/u);

  assert.equal(run("--update").status, 0);
  assert.equal(run().status, 0);
});
