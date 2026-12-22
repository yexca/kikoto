import { readFileSync } from "node:fs";

import { beforeEach, describe, expect, it, vi } from "vitest";

const platform = vi.hoisted(() => vi.fn(() => "web"));
const plugin = vi.hoisted(() => ({ configure: vi.fn(), clear: vi.fn() }));
const registerPlugin = vi.hoisted(() => vi.fn(() => plugin));

vi.mock("@capacitor/core", () => ({
  Capacitor: { getPlatform: platform, isNativePlatform: () => platform() !== "web" },
  registerPlugin,
}));

import { clearNativeAssetTransport, configureNativeAssetTransport, nativeAssetURL } from "./nativeAssetTransport";

const SERVER = "https://server.example.invalid/kikoto";
const nativeRoutes = JSON.parse(
  readFileSync(new URL("../../../contract/native-routes.json", import.meta.url), "utf8"),
) as { assets: { allowed: string[]; refused: string[] } };

describe("native asset transport bridge", () => {
  beforeEach(() => {
    platform.mockReset();
    platform.mockReturnValue("web");
    plugin.configure.mockReset();
    plugin.clear.mockReset();
  });

  it("does not initialize the plugin in a browser", async () => {
    await configureNativeAssetTransport(SERVER, "synthetic-token");
    await clearNativeAssetTransport();

    expect(registerPlugin).not.toHaveBeenCalled();
  });

  it("forwards Android configuration and credential clearing", async () => {
    platform.mockReturnValue("android");
    plugin.configure.mockResolvedValue(undefined);
    plugin.clear.mockResolvedValue(undefined);

    await configureNativeAssetTransport(SERVER, "synthetic-token");
    await clearNativeAssetTransport();

    expect(registerPlugin).toHaveBeenCalledWith("KikotoAssetTransport");
    expect(plugin.configure).toHaveBeenCalledWith({ serverUrl: SERVER, sessionToken: "synthetic-token" });
    expect(plugin.clear).toHaveBeenCalledOnce();
  });

  it("forwards iOS configuration to the asset scheme handler", async () => {
    platform.mockReturnValue("ios");
    plugin.configure.mockResolvedValue(undefined);

    await configureNativeAssetTransport(SERVER, "synthetic-token");

    expect(plugin.configure).toHaveBeenCalledWith({ serverUrl: SERVER, sessionToken: "synthetic-token" });
  });
});

describe("native asset URLs", () => {
  beforeEach(() => {
    platform.mockReset();
    platform.mockReturnValue("ios");
  });

  it("routes exactly the contract's asset routes through the iOS asset scheme", () => {
    for (const route of nativeRoutes.assets.allowed) {
      expect(nativeAssetURL(`${SERVER}${route}`, SERVER)).toBe(`kikoto-asset://asset${route}`);
    }
    for (const route of nativeRoutes.assets.refused) {
      expect(nativeAssetURL(`${SERVER}${route}`, SERVER)).toBe(`${SERVER}${route}`);
    }
  });

  it("keeps the query of a routed asset", () => {
    expect(nativeAssetURL(`${SERVER}/api/media/7/stream?profile=audio&forceDirect=1`, SERVER)).toBe(
      "kikoto-asset://asset/api/media/7/stream?profile=audio&forceDirect=1",
    );
  });

  it("leaves other origins and look-alike base paths on the network", () => {
    expect(nativeAssetURL("https://other.example.invalid/kikoto/api/media/7/stream", SERVER)).toBe(
      "https://other.example.invalid/kikoto/api/media/7/stream",
    );
    expect(nativeAssetURL(`${SERVER}-other/api/media/7/stream`, SERVER)).toBe(`${SERVER}-other/api/media/7/stream`);
  });

  it("does not rewrite outside the iOS shell", () => {
    platform.mockReturnValue("android");

    expect(nativeAssetURL(`${SERVER}/api/media/7/stream`, SERVER)).toBe(`${SERVER}/api/media/7/stream`);
  });
});
