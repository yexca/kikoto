import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

// The web app and the native shells meet at the app-local Capacitor plugins,
// which no compiler checks across languages. contract/native-plugins.json
// lists each plugin's methods and events per shell; the shells must provide
// exactly those, and the web app may use only those.

const sorted = (values) => [...new Set(values)].sort();
const captures = (source, pattern) =>
  [...source.matchAll(pattern)].map((match) => match[1]);

/** The text from the brace at `open` to the one that closes it. */
function block(source, open) {
  let depth = 0;
  for (let index = open; index < source.length; index += 1) {
    if (source[index] === "{") depth += 1;
    if (source[index] === "}" && (depth -= 1) === 0)
      return source.slice(open + 1, index);
  }
  throw new Error("Unbalanced braces.");
}

/** The plugins the Android shell registers, from its Java sources by file name. */
export function androidPlugins(files) {
  const plugins = {};
  const registered = captures(
    Object.values(files).join("\n"),
    /\bregisterPlugin\((\w+)\.class\)/g,
  );
  for (const [file, source] of Object.entries(files)) {
    const name = /@CapacitorPlugin\(\s*name = "(\w+)"/.exec(source)?.[1];
    if (!name || !registered.includes(file.replace(/\.java$/, ""))) continue;
    plugins[name] = {
      methods: sorted(
        captures(source, /@PluginMethod\b[^;{]*?\bvoid (\w+)\(PluginCall\b/g),
      ),
      events: sorted(captures(source, /\bnotifyListeners\("(\w+)"/g)),
    };
  }
  return plugins;
}

/** The plugins the iOS shell registers, from its Swift sources by file name. */
export function iosPlugins(files) {
  const plugins = {};
  const registered = captures(
    Object.values(files).join("\n"),
    /\bregisterPluginInstance\((\w+)\(\)\)/g,
  );
  for (const [file, source] of Object.entries(files)) {
    const name = /\blet jsName = "(\w+)"/.exec(source)?.[1];
    if (!name || !registered.includes(file.replace(/\.swift$/, ""))) continue;
    plugins[name] = {
      methods: sorted(captures(source, /\bCAPPluginMethod\(name: "(\w+)"/g)),
      events: sorted(captures(source, /\bnotifyListeners\("(\w+)"/g)),
    };
  }
  return plugins;
}

/** The plugins one web module declares through registerPlugin<Type>(name). */
export function webPlugins(source) {
  const plugins = {};
  for (const [, type, literal, constant] of source.matchAll(
    /\bregisterPlugin<(\w+)>\(\s*(?:"(\w+)"|(\w+))\s*\)/g,
  )) {
    const name =
      literal ??
      new RegExp(`\\bconst ${constant} = "(\\w+)"`).exec(source)?.[1];
    const declaration = source.indexOf(`type ${type} = {`);
    if (!name || declaration < 0)
      throw new Error(`Cannot read the plugin type ${type}.`);
    const body = block(source, source.indexOf("{", declaration));
    plugins[name] = {
      methods: sorted(captures(body, /^ {2}(\w+)\(/gm)).filter(
        (method) => method !== "addListener",
      ),
      events: sorted(
        captures(body, /\baddListener\(\s*event(?:Name)?: "(\w+)"/g),
      ),
    };
  }
  return plugins;
}

/** Every disagreement between the contract, the shells, and the web app. */
export function problems({ contract, shells, web }) {
  const found = [];
  for (const [shell, { plugins, source }] of Object.entries(shells)) {
    const declared = Object.keys(contract).filter(
      (name) => contract[name][shell],
    );
    for (const name of sorted([...declared, ...Object.keys(plugins)])) {
      const expected = contract[name]?.[shell];
      const actual = plugins[name];
      if (!expected || !actual) {
        found.push(
          `${name}: ${expected ? "in the contract but not registered" : "registered but not in the contract"} on ${shell}.`,
        );
        continue;
      }
      for (const method of sorted([...expected.methods, ...actual.methods]))
        if (!expected.methods.includes(method))
          found.push(
            `${name}.${method}: missing from the contract for ${shell}.`,
          );
        else if (!actual.methods.includes(method))
          found.push(`${name}.${method}: not provided on ${shell}.`);
      for (const event of actual.events)
        if (!expected.events.includes(event))
          found.push(
            `${name} event ${event}: missing from the contract for ${shell}.`,
          );
      // A plugin may forward an event another class names, so its name only
      // has to appear in the shell.
      for (const event of expected.events)
        if (!source.includes(`"${event}"`))
          found.push(`${name} event ${event}: not sent on ${shell}.`);
    }
  }
  for (const [name, used] of Object.entries(web)) {
    const provided = Object.values(contract[name] ?? {});
    for (const kind of ["methods", "events"])
      for (const member of used[kind])
        if (!provided.some((shell) => shell[kind].includes(member)))
          found.push(
            `${name} ${kind.slice(0, -1)} ${member}: used by the web app but not in the contract.`,
          );
  }
  for (const name of Object.keys(contract))
    if (!web[name])
      found.push(`${name}: in the contract but not used by the web app.`);
  return found;
}

function readSources(directory, extension) {
  const files = {};
  for (const entry of readdirSync(directory, {
    recursive: true,
    withFileTypes: true,
  }))
    if (entry.isFile() && extension.test(entry.name))
      files[join(entry.parentPath, entry.name)] = readFileSync(
        join(entry.parentPath, entry.name),
        "utf8",
      );
  return files;
}

const byName = (files) =>
  Object.fromEntries(
    Object.entries(files).map(([path, source]) => [
      path.split(/[\\/]/).at(-1),
      source,
    ]),
  );

if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(process.argv[1]).href
) {
  const root = fileURLToPath(new URL("..", import.meta.url));
  const android = byName(
    readSources(join(root, "frontend/android/app/src/main/java"), /\.java$/),
  );
  const ios = byName(
    readSources(join(root, "frontend/ios/App/App"), /\.swift$/),
  );
  const web = Object.values(
    readSources(join(root, "frontend/src"), /(?<!\.test)\.tsx?$/),
  ).map(webPlugins);
  const found = problems({
    contract: JSON.parse(
      readFileSync(join(root, "contract/native-plugins.json"), "utf8"),
    ),
    shells: {
      android: {
        plugins: androidPlugins(android),
        source: Object.values(android).join("\n"),
      },
      ios: { plugins: iosPlugins(ios), source: Object.values(ios).join("\n") },
    },
    web: Object.assign({}, ...web),
  });
  if (found.length) {
    console.error(
      `The native plugins disagree with contract/native-plugins.json:\n${found.map((problem) => `- ${problem}`).join("\n")}`,
    );
    process.exit(1);
  }
  console.log("The native plugins match contract/native-plugins.json.");
}
