// Checks the formatting of the files a commit would change, in seconds, so a
// formatting slip is caught before the commit rather than by make ci-style.
//
// The changed files are those that differ from HEAD, staged or not, and the
// untracked files Git does not ignore. Prettier checks the ones the frontend's
// format:check script covers, and scripts/check-go-format.go the backend and
// script Go source make backend-format covers. It installs nothing: Prettier
// comes from frontend/node_modules.
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const repositoryRoot = path.resolve(
  fileURLToPath(new URL("..", import.meta.url)),
);

/**
 * The frontend-relative paths among `files` (repository-relative, forward
 * slashes) that the frontend's format:check script checks.
 */
export function prettierTargets(files) {
  const targets = [];
  for (const file of files) {
    if (/^scripts\/.+\.mjs$/u.test(file)) {
      targets.push(`../${file}`);
      continue;
    }
    if (!file.startsWith("frontend/")) continue;
    const inFrontend = file.slice("frontend/".length);
    if (
      /^src\/.+\.(?:ts|tsx|css)$/u.test(inFrontend) ||
      /^tests\/.+\.ts$/u.test(inFrontend) ||
      /^public\/.+\.js$/u.test(inFrontend) ||
      /^[^/]+\.(?:ts|mjs|cjs)$/u.test(inFrontend)
    ) {
      targets.push(inFrontend);
    }
  }
  return targets;
}

/**
 * The backend-relative paths among `files` that make backend-format checks:
 * Go source under backend/ and scripts/.
 */
export function goTargets(files) {
  return files
    .filter((file) => /^(?:backend|scripts)\/.+\.go$/u.test(file))
    .map((file) =>
      file.startsWith("backend/")
        ? file.slice("backend/".length)
        : `../${file}`,
    );
}

function runGit(argumentsList) {
  const result = spawnSync("git", argumentsList, {
    cwd: repositoryRoot,
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
  if (result.error)
    throw new Error(`could not run git: ${result.error.message}`);
  if (result.status !== 0) {
    throw new Error(
      `git ${argumentsList.join(" ")} failed: ${result.stderr.trim()}`,
    );
  }
  return result.stdout.split("\0").filter(Boolean);
}

/** The repository-relative files that differ from HEAD or are new, and still exist. */
export function changedFiles() {
  const changed = new Set([
    ...runGit(["diff", "--name-only", "--no-renames", "-z", "HEAD"]),
    ...runGit(["ls-files", "--others", "--exclude-standard", "-z"]),
  ]);
  return [...changed]
    .filter((file) => fs.existsSync(path.join(repositoryRoot, file)))
    .sort();
}

/** Splits `items` into lists of at most `size`, to keep command lines short. */
export function chunks(items, size = 100) {
  const result = [];
  for (let index = 0; index < items.length; index += size) {
    result.push(items.slice(index, index + size));
  }
  return result;
}

function run(command, argumentsList, cwd, input) {
  const result = spawnSync(command, argumentsList, {
    cwd,
    input,
    stdio: [input === undefined ? "inherit" : "pipe", "inherit", "inherit"],
  });
  if (result.error)
    throw new Error(`could not run ${command}: ${result.error.message}`);
  return result.status === 0;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const files = changedFiles();
  const prettier = prettierTargets(files);
  const go = goTargets(files);
  let passed = true;

  if (prettier.length > 0) {
    const frontend = path.join(repositoryRoot, "frontend");
    const binary = path.join(
      frontend,
      "node_modules",
      "prettier",
      "bin",
      "prettier.cjs",
    );
    if (!fs.existsSync(binary)) {
      console.error(
        "Prettier is not installed in frontend/node_modules. Run any frontend make target, or npm ci in frontend, first.",
      );
      process.exit(1);
    }
    for (const list of chunks(prettier)) {
      passed =
        run(
          process.execPath,
          [binary, "--check", "--end-of-line", "auto", ...list],
          frontend,
        ) && passed;
    }
  }

  if (go.length > 0) {
    const goCommand = process.env.GO || "go";
    const backend = path.join(repositoryRoot, "backend");
    // The paths go on standard input: go run would compile any argument
    // that ends in .go.
    passed =
      run(
        goCommand,
        ["run", "../scripts/check-go-format.go", "-"],
        backend,
        go.join("\n"),
      ) && passed;
  }

  if (!passed) {
    console.error(
      "Changed files are not formatted. Run Prettier with --write in frontend, or gofmt -w, on the files above.",
    );
    process.exit(1);
  }
  console.log(
    `Checked the formatting of ${prettier.length + go.length} changed file${prettier.length + go.length === 1 ? "" : "s"}.`,
  );
}
