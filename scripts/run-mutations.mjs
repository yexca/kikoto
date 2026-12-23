import { spawn, spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { availableParallelism, tmpdir } from "node:os";
import { join, relative, resolve } from "node:path";
import process from "node:process";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";

// Breaks one operator or boolean result at a time in the named backend
// packages, runs each package's own tests against the change, and lists the
// changes that no test noticed. A mutated file reaches the compiler through
// `go test -overlay` from a temporary folder, so the checkout stays as it is.
// It is an opt-in lead for a reader, not a gate: survivors do not fail it.

const repositoryRoot = resolve(fileURLToPath(new URL("..", import.meta.url)));
const backendRoot = join(repositoryRoot, "backend");
const go = process.env.GO || "go";

const swaps = [
  [" == ", " != "],
  [" != ", " == "],
  [" <= ", " < "],
  [" >= ", " > "],
  [" < ", " <= "],
  [" > ", " >= "],
  [" && ", " || "],
  [" || ", " && "],
];

// Replaces comments and literals with filler of the same length, so an offset
// in the result is an offset in the source and SQL or prose is never mutated.
export function maskNonCode(source) {
  return source.replace(
    /\/\/[^\n]*|\/\*[\s\S]*?\*\/|`[^`]*`|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'/g,
    (text) => text.replace(/[^\n]/g, "_"),
  );
}

// Lists every single change to a Go source. It leaves out nil checks of an
// error, which nearly every test notices, and a boolean returned beside an
// error, which callers do not read.
export function listMutants(source) {
  const code = maskNonCode(source);
  const mutants = [];
  const add = (offset, from, to) => {
    const start = source.lastIndexOf("\n", offset) + 1;
    const next = source.indexOf("\n", offset);
    const end = next < 0 ? source.length : next;
    const after = offset + from.length;
    mutants.push({
      line: source.slice(0, offset).split("\n").length,
      before: source.slice(start, end).trim(),
      after: (
        source.slice(start, offset) +
        to +
        source.slice(after, end)
      ).trim(),
      source: source.slice(0, offset) + to + source.slice(after),
    });
  };
  for (const [from, to] of swaps)
    for (
      let offset = code.indexOf(from);
      offset >= 0;
      offset = code.indexOf(from, offset + 1)
    ) {
      const errorCheck =
        /[eE]rr$/.test(code.slice(0, offset)) &&
        /^nil\b/.test(code.slice(offset + from.length));
      if (!errorCheck) add(offset, from, to);
    }
  for (const match of code.matchAll(/\breturn (true|false)\b([^\n]*)/g)) {
    if (/\b(?:err|Err\w*|errors|Errorf)\b/.test(match[2])) continue;
    add(
      match.index + "return ".length,
      match[1],
      match[1] === "true" ? "false" : "true",
    );
  }
  return mutants.sort((a, b) => a.line - b.line);
}

// Reads `git diff -U0` into file -> the line numbers its new side added.
export function parseChangedLines(diff) {
  const changed = new Map();
  let lines = null;
  for (const line of diff.split("\n")) {
    if (line.startsWith("+++ ")) {
      lines = new Set();
      if (line.startsWith("+++ b/")) changed.set(line.slice(6).trim(), lines);
      continue;
    }
    const hunk = /^@@ -\S+ \+(\d+)(?:,(\d+))? @@/.exec(line);
    if (!hunk) continue;
    const start = Number(hunk[1]);
    const count = Number(hunk[2] ?? 1);
    for (let index = 0; index < count; index++) lines.add(start + index);
  }
  return changed;
}

// Orders a list so that any first part of it samples the whole evenly and the
// same way every time; a run that reaches its time limit then still covers
// every file.
export function spread(items) {
  return items
    .map((item, index) => [(index * 0.618033988749895) % 1, item])
    .sort(([a], [b]) => a - b)
    .map(([, item]) => item);
}

function run(command, args, cwd) {
  const result = spawnSync(command, args, {
    cwd,
    encoding: "utf8",
    maxBuffer: 256 * 1024 * 1024,
  });
  if (result.error) throw result.error;
  return result;
}

function output(command, args, cwd) {
  const result = run(command, args, cwd);
  if (result.status !== 0)
    throw new Error(`${command} ${args[0]} failed:\n${result.stderr.trim()}`);
  return result.stdout;
}

// The packages with the files that compile on this host: a file another
// platform builds would report every change to it as unnoticed.
function listPackages(names) {
  const listing = output(
    go,
    [
      "list",
      "-json=Dir,ImportPath,GoFiles,TestGoFiles,XTestGoFiles",
      "--",
      ...names,
    ],
    backendRoot,
  );
  const packages = JSON.parse(
    `[${listing.trim().replace(/^\}\r?\n\{$/gm, "},{")}]`,
  );
  for (const item of packages)
    if (!item.TestGoFiles?.length && !item.XTestGoFiles?.length)
      throw new Error(`${item.ImportPath} has no tests of its own.`);
  return packages;
}

function changedSince(base) {
  const fork = output("git", ["merge-base", base, "HEAD"], repositoryRoot);
  const changed = parseChangedLines(
    output(
      "git",
      [
        "-c",
        "core.quotePath=false",
        "diff",
        "-U0",
        "--no-ext-diff",
        "--no-color",
        "--src-prefix=a/",
        "--dst-prefix=b/",
        fork.trim(),
        "--",
        "backend",
      ],
      repositoryRoot,
    ),
  );
  const untracked = output(
    "git",
    ["ls-files", "-z", "--others", "--exclude-standard", "--", "backend"],
    repositoryRoot,
  );
  for (const file of untracked.split("\0").filter(Boolean))
    changed.set(file, null);
  return changed;
}

// Runs the unchanged tests once. Failing tests would report every change as
// noticed, and a test that skips on this host cannot notice any.
function checkUnchanged(packages) {
  const result = run(
    go,
    [
      "test",
      "-count=1",
      "-vet=off",
      "-json",
      ...packages.map((item) => item.ImportPath),
    ],
    backendRoot,
  );
  const skipped = [];
  const seconds = new Map();
  const failed = [];
  for (const line of result.stdout.split("\n")) {
    if (!line.startsWith("{")) continue;
    const event = JSON.parse(line);
    if (event.Action === "skip" && event.Test) skipped.push(event.Test);
    if (event.Action === "fail") failed.push(event.Test ?? event.Package);
    if (event.Action === "pass" && !event.Test)
      seconds.set(event.Package, event.Elapsed ?? 0);
  }
  if (result.status !== 0)
    throw new Error(
      `The tests fail without any change: ${failed.join(", ") || result.stderr.trim()}`,
    );
  return { skipped, seconds };
}

function testMutant(mutant, folder, index, timeout) {
  const file = join(folder, `${index}.go`);
  const overlay = join(folder, `${index}.json`);
  writeFileSync(file, mutant.source);
  writeFileSync(overlay, JSON.stringify({ Replace: { [mutant.path]: file } }));
  return new Promise((done, fail) => {
    let text = "";
    const child = spawn(
      go,
      [
        "test",
        "-count=1",
        "-vet=off",
        "-p=2",
        `-timeout=${timeout}s`,
        `-overlay=${overlay}`,
        mutant.package,
      ],
      { cwd: backendRoot, env: { ...process.env, GOMAXPROCS: "2" } },
    );
    child.stdout.on("data", (data) => (text += data));
    child.stderr.on("data", (data) => (text += data));
    child.on("error", fail);
    child.on("close", (status) => {
      if (status === 0) done("survived");
      else done(/\[(?:build|setup) failed\]/.test(text) ? "invalid" : "caught");
    });
  });
}

async function main() {
  const { values, positionals } = parseArgs({
    allowPositionals: true,
    options: {
      base: { type: "string" },
      seconds: { type: "string", default: "60" },
    },
  });
  const limit = Number(values.seconds);
  if (!positionals.length || !(limit > 0))
    throw new Error(
      "usage: run-mutations.mjs [--base=<ref>] [--seconds=<limit>] <package>...",
    );

  const packages = listPackages(positionals);
  const changed = values.base ? changedSince(values.base) : null;
  const mutants = packages.flatMap((item) =>
    item.GoFiles.flatMap((name) => {
      const path = join(item.Dir, name);
      const file = relative(repositoryRoot, path).replaceAll("\\", "/");
      if (changed && !changed.has(file)) return [];
      const lines = changed?.get(file);
      return listMutants(readFileSync(path, "utf8"))
        .filter((mutant) => !lines || lines.has(mutant.line))
        .map((mutant) => ({ ...mutant, path, file, package: item.ImportPath }));
    }),
  );
  if (!mutants.length) {
    console.log("There is nothing to change in the selected code.");
    return;
  }

  const { skipped, seconds } = checkUnchanged(packages);
  const folder = mkdtempSync(join(tmpdir(), "kikoto-mutations-"));
  process.once("exit", () => rmSync(folder, { recursive: true, force: true }));
  for (const signal of ["SIGINT", "SIGTERM"])
    process.once(signal, () => process.exit(1));

  const queue = spread(mutants);
  const deadline = Date.now() + limit * 1000;
  const workers = Math.min(6, Math.max(1, availableParallelism() >> 1));
  let next = 0;
  await Promise.all(
    Array.from({ length: workers }, async () => {
      while (next < queue.length && Date.now() < deadline) {
        const index = next++;
        const mutant = queue[index];
        // A change can also make a loop endless; its timeout counts as caught.
        const timeout = Math.ceil(10 + 5 * seconds.get(mutant.package));
        mutant.result = await testMutant(mutant, folder, index, timeout);
      }
    }),
  );

  const count = (list, result) =>
    list.filter((mutant) => mutant.result === result).length;
  for (const item of packages) {
    const own = mutants.filter((mutant) => mutant.package === item.ImportPath);
    const invalid = count(own, "invalid");
    console.log(
      `${item.ImportPath}: ${count(own, "caught")} caught, ${count(own, "survived")} survived` +
        (invalid ? `, ${invalid} did not compile` : ""),
    );
  }
  if (next < queue.length)
    console.log(
      `Stopped after ${limit} seconds: ${queue.length - next} of ${queue.length} changes were not tried.`,
    );
  if (skipped.length)
    console.log(
      `Skipped on this host, so they caught nothing: ${skipped.join(", ")}`,
    );
  for (const mutant of mutants)
    if (mutant.result === "survived")
      console.log(
        `\n${mutant.file}:${mutant.line}\n- ${mutant.before}\n+ ${mutant.after}`,
      );
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
  main().catch((error) => {
    console.error(error.message);
    process.exitCode = 1;
  });
