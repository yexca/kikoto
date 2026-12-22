import assert from "node:assert/strict";
import test from "node:test";

import {
  androidPlugins,
  iosPlugins,
  problems,
  webPlugins,
} from "./check-native-plugins.mjs";

const java = {
  "MainActivity.java": "registerPlugin(SamplePlugin.class);",
  "SamplePlugin.java": `@CapacitorPlugin(name = "Sample", permissions = {})
    @PluginMethod
    public void read(PluginCall call) { notifyListeners("changed", payload); }
    @PluginMethod(returnType = PluginMethod.RETURN_NONE)
    public void write(PluginCall call) {}
    public void helper(PluginCall call) {}`,
  "UnregisteredPlugin.java": '@CapacitorPlugin(name = "Unregistered")',
};
const swift = {
  "Bridge.swift": "bridge?.registerPluginInstance(SamplePlugin())",
  "SamplePlugin.swift": `public let jsName = "Sample"
    CAPPluginMethod(name: "read", returnType: CAPPluginReturnPromise),
    self?.notifyListeners("changed", data: [:])`,
};
const typescript = `type SamplePlugin = {
  read(): Promise<{ value: string }>;
  addListener(
    eventName: "changed",
    listener: (event: { value: string }) => void,
  ): Promise<void>;
};
const pluginName = "Sample";
registerPlugin<SamplePlugin>(pluginName);`;
const contract = {
  Sample: {
    android: { methods: ["read", "write"], events: ["changed"] },
    ios: { methods: ["read"], events: ["changed"] },
  },
};

function check(overrides = {}) {
  return problems({
    contract,
    shells: {
      android: {
        plugins: androidPlugins(java),
        source: Object.values(java).join("\n"),
      },
      ios: {
        plugins: iosPlugins(swift),
        source: Object.values(swift).join("\n"),
      },
    },
    web: webPlugins(typescript),
    ...overrides,
  });
}

test("accepts shells and a web app that match the contract", () => {
  assert.deepEqual(check(), []);
});

test("reports what a shell leaves out and what it adds", () => {
  const changed = structuredClone(contract);
  changed.Sample.android.methods = ["read", "erase"];
  changed.Sample.ios.events = ["changed", "closed"];
  changed.Other = { ios: { methods: [], events: [] } };
  assert.deepEqual(check({ contract: changed }), [
    "Sample.erase: not provided on android.",
    "Sample.write: missing from the contract for android.",
    "Other: in the contract but not registered on ios.",
    "Sample event closed: not sent on ios.",
    "Other: in the contract but not used by the web app.",
  ]);
});

test("reports a member the web app uses that no shell declares", () => {
  const web = webPlugins(
    typescript.replace("read()", "erase()").replace('"changed"', '"moved"'),
  );
  assert.deepEqual(check({ web }), [
    "Sample method erase: used by the web app but not in the contract.",
    "Sample event moved: used by the web app but not in the contract.",
  ]);
});
