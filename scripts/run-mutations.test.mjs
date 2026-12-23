import assert from "node:assert/strict";
import test from "node:test";
import {
  listMutants,
  maskNonCode,
  parseChangedLines,
  spread,
} from "./run-mutations.mjs";

const changes = (source) =>
  listMutants(source).map(({ line, after }) => [line, after]);

test("each comparison, logical operator, and boolean result changes on its own", () => {
  assert.deepEqual(
    changes("if a == b && c < d {\n\treturn true\n}\nreturn false, reason\n"),
    [
      [1, "if a != b && c < d {"],
      [1, "if a == b && c <= d {"],
      [1, "if a == b || c < d {"],
      [2, "return false"],
      [4, "return true, reason"],
    ],
  );
  const [first] = listMutants("x := a == b\ny := a == b\n");
  assert.equal(first.source, "x := a != b\ny := a == b\n");
});

test("comments, strings, SQL, and runes are not mutated", () => {
  const source = [
    "// a == b",
    "/* a && b",
    "return true */",
    "query := `SELECT id",
    "FROM work WHERE a >= b`",
    'text := "say \\" a == b"',
    "quote := '\"' // return false",
    "ok := a > b",
  ].join("\n");
  assert.equal(maskNonCode(source).length, source.length);
  assert.deepEqual(changes(source), [[8, "ok := a >= b"]]);
});

test("nil checks of an error and booleans beside an error are left out", () => {
  assert.deepEqual(
    changes(
      [
        "if err != nil {",
        "\treturn false, err",
        "}",
        "return false, fmt.Errorf(message)",
        "return err == nil && ready",
        "return true, nil",
      ].join("\n"),
    ),
    [
      [5, "return err == nil || ready"],
      [6, "return false, nil"],
    ],
  );
});

test("a diff selects the lines its new side added", () => {
  const changed = parseChangedLines(
    [
      "--- a/backend/a.go",
      "+++ b/backend/a.go",
      "@@ -3 +3,2 @@ func a() {",
      "+one",
      "+two",
      "@@ -9,2 +10,0 @@",
      "-gone",
      "--- a/backend/b.go",
      "+++ /dev/null",
      "@@ -1,4 +0,0 @@",
      "--- /dev/null",
      "+++ b/backend/c.go",
      "@@ -0,0 +1 @@",
    ].join("\n"),
  );
  assert.deepEqual(
    [...changed].map(([file, lines]) => [file, [...lines]]),
    [
      ["backend/a.go", [3, 4]],
      ["backend/c.go", [1]],
    ],
  );
});

test("the first part of the order reaches the whole list", () => {
  const order = spread(Array.from({ length: 100 }, (_, index) => index));
  assert.equal(new Set(order).size, 100);
  const tenths = new Set(order.slice(0, 20).map((n) => Math.floor(n / 10)));
  assert.equal(tenths.size, 10);
});
