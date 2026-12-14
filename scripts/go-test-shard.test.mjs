import assert from "node:assert/strict";
import test from "node:test";
import {
  assertListed,
  createReporter,
  expectedTests,
  parseDurations,
  parseShard,
  parseTestList,
  recordOutcome,
  runBatches,
  runPattern,
  selectShard,
  shardSeconds,
  skippedTests,
  unreportedTests,
} from "./go-test-shard.mjs";

const event = (pkg, output, action = "output") =>
  JSON.stringify({ Action: action, Package: pkg, Output: output });

test("only well-formed shard selectors are accepted", () => {
  assert.deepEqual(parseShard("1/1"), { index: 1, total: 1 });
  assert.deepEqual(parseShard("3/4"), { index: 3, total: 4 });
  for (const value of [undefined, "", "0/4", "5/4", "1/0", "1", "a/b", "1/4/2"])
    assert.throws(() => parseShard(value), String(value));
});

test("the listing keeps tests, examples and fuzz targets per package and ignores everything else", () => {
  const tests = parseTestList(
    [
      event("example/a", "TestOne\n"),
      event("example/a", "ExampleTwo\n"),
      event("example/a", "FuzzThree\n"),
      event("example/a", "BenchmarkFour\n"),
      event("example/a", "ok  \texample/a\t0.010s\n"),
      event("example/a", "TestOne\n", "pass"),
      event("example/b", "TestFive\n"),
      event("example/c", "?   \texample/c\t[no test files]\n"),
      "not json",
      "",
    ].join("\n"),
  );
  assert.deepEqual(
    [...tests].map(([pkg, names]) => [pkg, [...names]]),
    [
      ["example/a", ["TestOne", "ExampleTwo", "FuzzThree"]],
      ["example/b", ["TestFive"]],
    ],
  );
});

test("shards partition every listed test and, without recordings, spread each package", () => {
  const tests = new Map([
    ["example/b", new Set(["TestB1", "TestB2", "TestB3", "TestShared"])],
    [
      "example/a",
      new Set(Array.from({ length: 9 }, (_, index) => `TestA${index}`)),
    ],
    ["example/c", new Set(["TestShared", "TestC1"])],
  ]);
  const all = new Set([...tests.values()].flatMap((names) => [...names]));
  const durations = {
    "example/a": { TestA0: 9, TestA3: 0.5 },
    "example/c": { TestShared: 4 },
  };
  for (const recorded of [{}, durations])
    for (const total of [1, 2, 3, 4, 7, 20]) {
      const seen = [];
      for (let index = 1; index <= total; index++) {
        const selection = selectShard(tests, { index, total }, recorded);
        assert.equal(selection.count, all.size);
        seen.push(...selection.names);
        for (const pkg of selection.packages)
          assert.ok(selection.names.some((name) => tests.get(pkg).has(name)));
        for (const [pkg, names] of tests) {
          const selected = selection.names.some((name) => names.has(name));
          assert.equal(selection.packages.includes(pkg), selected);
        }
      }
      assert.equal(seen.length, all.size, `total ${total}`);
      assert.deepEqual(new Set(seen), all, `total ${total}`);
    }
  const shares = [1, 2, 3].map(
    (index) =>
      selectShard(tests, { index, total: 3 }).names.filter((name) =>
        name.startsWith("TestA"),
      ).length,
  );
  assert.deepEqual(shares, [3, 3, 3]);
});

test("recorded durations give a slow test's package room on its own shard", () => {
  const tests = new Map([
    [
      "example/a",
      new Set([
        "TestSlow",
        ...Array.from({ length: 6 }, (_, i) => `TestA${i}`),
      ]),
    ],
    ["example/b", new Set(["TestB1", "TestB2"])],
  ]);
  const durations = {
    "example/a": { TestSlow: 10, TestA0: 1, TestA1: 1, TestA2: 1, TestA3: 1 },
    "example/b": { TestB1: 5, TestB2: 5 },
  };
  const first = selectShard(tests, { index: 1, total: 2 }, durations);
  const second = selectShard(tests, { index: 2, total: 2 }, durations);
  assert.deepEqual(first.names, ["TestSlow"]);
  assert.equal(first.seconds, 10);
  assert.equal(second.names.length, 8);
  assert.equal(second.seconds, 10);
  // TestA4 and TestA5 have no recording and cost their package's median.
  assert.equal(first.unrecorded, 2);
});

test("a shard lasts until its packages, started in import path order on four slots, finish", () => {
  const seconds = (entries) => shardSeconds(new Map(entries));
  assert.equal(seconds([]), 0);
  assert.equal(seconds([["example/a", 30]]), 30);
  // Four packages run at once; the fifth starts when the shortest finishes.
  assert.equal(
    seconds([
      ["example/e", 50],
      ["example/a", 10],
      ["example/b", 40],
      ["example/c", 40],
      ["example/d", 40],
    ]),
    60,
  );
});

test("durations come from passed top-level tests of a run that did not fail", () => {
  const run = (action, pkg, name, elapsed) =>
    JSON.stringify({
      Action: action,
      Package: pkg,
      Test: name,
      Elapsed: elapsed,
    });
  assert.deepEqual(
    parseDurations(
      [
        run("run", "example/b", "TestTwo"),
        run("pass", "example/b", "TestTwo", 2.345),
        run("pass", "example/b", "TestTwo/case", 1.2),
        run("skip", "example/b", "TestSkipped", 0),
        run("pass", "example/a", "TestOne", 0.004),
        JSON.stringify({ Action: "pass", Package: "example/a", Elapsed: 3 }),
        "not json",
      ].join("\n"),
    ),
    { "example/a": { TestOne: 0 }, "example/b": { TestTwo: 2.35 } },
  );
  assert.throws(
    () =>
      parseDurations(
        [
          run("pass", "example/a", "TestOne", 1),
          run("fail", "example/a", "TestTwo", 1),
        ].join("\n"),
      ),
    /failed run/,
  );
});

test("the run prints each passing package's result line and all output of a failing one", () => {
  const event = (action, pkg, test, output) =>
    JSON.stringify({
      Action: action,
      Package: pkg,
      Test: test,
      Output: output,
    });
  const printed = [];
  const report = createReporter((text) => printed.push(text));
  for (const line of [
    event("start", "example/a"),
    event("run", "example/a", "TestOne"),
    event("output", "example/a", "TestOne", "=== RUN   TestOne\n"),
    event("output", "example/b", "TestTwo", "=== RUN   TestTwo\n"),
    event("output", "example/b", "TestTwo", "    two_test.go:9: wrong\n"),
    event("output", "example/a", "TestOne", "--- PASS: TestOne (0.10s)\n"),
    event("pass", "example/a", "TestOne"),
    event("output", "example/a", undefined, "PASS\n"),
    event("output", "example/a", undefined, "ok  \texample/a\t0.20s\n"),
    event("pass", "example/a"),
    event("output", "example/b", "TestTwo", "--- FAIL: TestTwo (0.30s)\n"),
    event("fail", "example/b", "TestTwo"),
    event("output", "example/b", undefined, "FAIL\texample/b\t0.40s\n"),
    event("fail", "example/b"),
    JSON.stringify({
      Action: "build-output",
      ImportPath: "example/c",
      Output: "c.go:1: error\n",
    }),
    "go: not an event",
  ])
    report(line);
  assert.equal(
    printed.join(""),
    [
      "ok  \texample/a\t0.20s\n",
      "=== RUN   TestTwo\n",
      "    two_test.go:9: wrong\n",
      "--- FAIL: TestTwo (0.30s)\n",
      "FAIL\texample/b\t0.40s\n",
      "c.go:1: error\n",
      "go: not an event\n",
    ].join(""),
  );
});

test("the run pattern anchors the names and refuses an oversized argument", () => {
  assert.equal(runPattern(["TestOne", "ExampleTwo"]), "^(TestOne|ExampleTwo)$");
  assert.throws(() =>
    runPattern(Array.from({ length: 10000 }, (_, index) => `TestName${index}`)),
  );
});

test("a slice whose pattern does not fit one argument runs as several go test runs, each package in one", () => {
  const tests = new Map([
    ["example/a", new Set(["TestAlpha", "TestBeta", "TestShared"])],
    ["example/b", new Set(["TestGamma", "TestShared"])],
    ["example/c", new Set(["TestDelta", "TestOther"])],
  ]);
  const selection = {
    names: ["TestAlpha", "TestBeta", "TestShared", "TestGamma", "TestDelta"],
    packages: ["example/a", "example/b", "example/c"],
  };
  assert.deepEqual(runBatches(tests, selection), [
    {
      pattern: "^(TestAlpha|TestBeta|TestShared|TestGamma|TestDelta)$",
      packages: ["example/a", "example/b", "example/c"],
    },
  ]);
  const limit = Buffer.byteLength("^(TestAlpha|TestBeta|TestShared)$");
  const batches = runBatches(tests, selection, limit);
  assert.deepEqual(batches, [
    { pattern: "^(TestAlpha|TestBeta|TestShared)$", packages: ["example/a"] },
    { pattern: "^(TestGamma|TestShared)$", packages: ["example/b"] },
    { pattern: "^(TestDelta)$", packages: ["example/c"] },
  ]);
  for (const batch of batches)
    assert.ok(Buffer.byteLength(batch.pattern) <= limit);
  assert.throws(() => runBatches(tests, selection, 8));
});

test("a listing without any test is refused instead of partitioned into empty shards", () => {
  assert.throws(() => assertListed(parseTestList("")), /no tests/);
  assert.throws(() => assertListed(parseTestList("not json\n\n")), /no tests/);
  assert.throws(
    () => assertListed(new Map([["example/a", new Set()]])),
    /no tests/,
  );
  assert.equal(
    assertListed(
      new Map([
        ["example/a", new Set(["TestShared"])],
        ["example/b", new Set(["TestShared", "TestTwo"])],
      ]),
    ),
    2,
  );
});

test("a selected test that reports no result is found, whichever package declares it", () => {
  const tests = new Map([
    ["example/a", new Set(["TestOne", "TestShared"])],
    ["example/b", new Set(["TestShared", "TestOther"])],
  ]);
  const selection = selectShard(tests, { index: 1, total: 1 });
  const expected = expectedTests(tests, selection);
  assert.deepEqual([...expected].sort(), [
    "example/a TestOne",
    "example/a TestShared",
    "example/b TestOther",
    "example/b TestShared",
  ]);
  const outcomes = new Map();
  const result = (action, pkg, test) =>
    JSON.stringify({ Action: action, Package: pkg, Test: test });
  for (const line of [
    result("pass", "example/a", "TestOne"),
    result("skip", "example/a", "TestShared"),
    result("pass", "example/a", "TestShared/subtest"),
    result("pass", "example/b", "TestShared"),
    result("run", "example/b", "TestOther"),
    JSON.stringify({ Action: "pass", Package: "example/a" }),
    "not json",
  ])
    recordOutcome(outcomes, line);
  assert.deepEqual(unreportedTests(expected, outcomes), [
    "example/b TestOther",
  ]);
  assert.deepEqual(skippedTests(outcomes), ["example/a TestShared"]);
  recordOutcome(outcomes, result("fail", "example/b", "TestOther"));
  assert.deepEqual(unreportedTests(expected, outcomes), []);
});
