// Keeps untranslated UI copy out of the frontend.
//
// The baseline lists the literal strings that are allowed to stay. It only
// moves down with the code: an entry that no longer matches the source fails
// too, so removed copy cannot come back in the same file unreported.
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const repositoryRoot = path.resolve(
  fileURLToPath(new URL("..", import.meta.url)),
);
const frontendSource = path.join(repositoryRoot, "frontend", "src");
const baselinePath =
  process.argv
    .find((argument) => argument.startsWith("--baseline="))
    ?.slice("--baseline=".length) ??
  path.join(repositoryRoot, "scripts", "ui-copy-baseline.json");
const update = process.argv.includes("--update");

function walk(directory) {
  return fs.readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    const absolute = path.join(directory, entry.name);
    if (entry.isDirectory()) return walk(absolute);
    return /\.(?:ts|tsx)$/u.test(entry.name) &&
      !entry.name.endsWith(".test.ts") &&
      !entry.name.endsWith(".test.tsx")
      ? [absolute]
      : [];
  });
}

function addCandidate(result, file, kind, value) {
  const text = value.replace(/\s+/gu, " ").trim();
  if (text.length < 3 || !/[A-Za-z]/u.test(text)) return;
  if (/^(?:https?|wss?):\/\//iu.test(text)) return;
  if (/(?:Promise|CustomEvent|onOpenChange|setTheme|set[A-Z]\w*\()/u.test(text))
    return;
  if (/\b(?:onOpen|selected|readOnly|busy|disabled)\s*\?/u.test(text)) return;
  if (
    /^(?:h|w|gap|text|bg|border|rounded|flex|grid|inline|absolute|relative|sm|md|lg|xl)-/u.test(
      text,
    )
  )
    return;
  const relative = path.relative(repositoryRoot, file).replaceAll("\\", "/");
  (result[relative] ??= new Set()).add(`${kind}: ${text}`);
}

function candidates(file) {
  const source = fs.readFileSync(file, "utf8");
  const found = {};
  for (const match of source.matchAll(
    /(?<![=])>\s*([A-Za-z][A-Za-z0-9 ,.!?/:()'&+\-]{2,})\s*</gu,
  )) {
    addCandidate(found, file, "text", match[1]);
  }
  for (const match of source.matchAll(
    /\b(aria-label|title|placeholder|alt|label|description)\s*=\s*["']([^"']+)["']/gu,
  )) {
    addCandidate(found, file, match[1], match[2]);
  }
  return found;
}

/** The findings the baseline does not allow, and the baseline entries that no longer occur. */
function compare(actual, baseline) {
  const missingFrom = (entries, other) =>
    Object.entries(entries).flatMap(([file, values]) => {
      const known = new Set(other[file] ?? []);
      return values
        .filter((value) => !known.has(value))
        .map((value) => `${file}: ${value}`);
    });
  return {
    failures: missingFrom(actual, baseline),
    stale: missingFrom(baseline, actual),
  };
}

export { candidates, compare };

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const actual = {};
  for (const file of walk(frontendSource)) {
    const found = candidates(file);
    for (const [relative, values] of Object.entries(found))
      actual[relative] = [...values].sort();
  }

  if (update || !fs.existsSync(baselinePath)) {
    fs.writeFileSync(baselinePath, `${JSON.stringify(actual, null, 2)}\n`);
    console.log(
      `Recorded ${Object.values(actual).flat().length} existing UI copy entries.`,
    );
    process.exit(0);
  }

  const { failures, stale } = compare(
    actual,
    JSON.parse(fs.readFileSync(baselinePath, "utf8")),
  );
  if (failures.length > 0) {
    console.error(
      `Found ${failures.length} new hard-coded UI copy entr${failures.length === 1 ? "y" : "ies"}.`,
    );
    for (const failure of failures) console.error(`- ${failure}`);
    console.error(
      "Translate new user-facing copy or update scripts/ui-copy-baseline.json after review.",
    );
    process.exitCode = 1;
  }
  if (stale.length > 0) {
    console.error(
      `Found ${stale.length} baseline entr${stale.length === 1 ? "y that no longer matches" : "ies that no longer match"} the source.`,
    );
    for (const entry of stale) console.error(`- ${entry}`);
    console.error(
      "Remove each entry from scripts/ui-copy-baseline.json, or run node scripts/check-ui-copy.mjs --update once no new copy is reported, and commit it with the change that removed the copy.",
    );
    process.exitCode = 1;
  }
  if (failures.length === 0 && stale.length === 0) {
    console.log(
      `Checked ${Object.values(actual).flat().length} baseline UI copy entries.`,
    );
  }
}
