import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { describe, expect, it, vi } from "vitest";

import { serviceWorkerBuildId, stampServiceWorker } from "@/pwa/serviceWorkerBuild";

const worker = readFileSync(new URL("../../public/sw.js", import.meta.url), "utf8");
const origin = "https://app.example.test";

type WorkerFetchEvent = {
  request: Request;
  respondWith: ReturnType<typeof vi.fn>;
  waitUntil: ReturnType<typeof vi.fn>;
};

function workerFetch(request: Request) {
  const listeners = new Map<string, (event: WorkerFetchEvent) => void>();
  const response = new Response("Example app asset");
  const network = vi.fn().mockResolvedValue(response);
  const cache = { match: vi.fn().mockResolvedValue(undefined), open: vi.fn() };
  runInNewContext(worker, {
    self: {
      location: { origin },
      addEventListener: (name: string, handler: (event: WorkerFetchEvent) => void) => listeners.set(name, handler),
    },
    URL,
    fetch: network,
    caches: cache,
  });
  const respondWith = vi.fn();
  listeners.get("fetch")!({ request, respondWith, waitUntil: vi.fn() });
  return { respondWith, network, cache, response };
}

describe("service worker request boundary", () => {
  it.each([
    { path: "/api/works", method: "GET" },
    { path: "/_kikoto_offline/RJ00000000/lyrics/01.vtt", method: "GET" },
    { path: "/track.wav", method: "GET", range: "bytes=0-43" },
    { path: "/track.wav", method: "GET", destination: "audio" },
    { path: "/clip.mp4", method: "GET", destination: "video" },
    { path: "/submit", method: "POST" },
    { path: "https://other.example.test/app.js", method: "GET" },
  ])("leaves $method $path $destination $range to the browser", ({ path, method, range, destination }) => {
    const request = new Request(new URL(path, origin), { method, headers: range ? { Range: range } : undefined });
    if (destination) Object.defineProperty(request, "destination", { value: destination });
    const { respondWith, network, cache } = workerFetch(request);
    expect(respondWith).not.toHaveBeenCalled();
    expect(network).not.toHaveBeenCalled();
    expect(cache.match).not.toHaveBeenCalled();
    expect(cache.open).not.toHaveBeenCalled();
  });

  it("still handles a same-origin static GET and returns the network response on a cache miss", async () => {
    const request = new Request(`${origin}/app.js`);
    const { respondWith, network, cache, response } = workerFetch(request);
    expect(respondWith).toHaveBeenCalledTimes(1);
    await expect(respondWith.mock.calls[0][0]).resolves.toBe(response);
    expect(cache.match).toHaveBeenCalledWith(request);
    expect(network).toHaveBeenCalledWith(request);
  });
});

type RuntimeFetchOptions = {
  path: string;
  navigate?: boolean;
  contentType?: string;
  cached?: Record<string, string>;
  offline?: boolean;
  put?: () => Promise<void>;
};

/**
 * Runs one request through the stamped worker against an in-memory cache. The
 * cache opens only once `openCache` is called, so a test can let the page read
 * the whole body before the worker gets to write its copy.
 */
function runtimeFetch({ path, navigate, contentType, cached = {}, offline, put }: RuntimeFetchOptions) {
  const listeners = new Map<string, (event: unknown) => void>();
  const stored = new Map<string, string>(Object.entries(cached));
  const keyOf = (key: Request | string) => new URL(typeof key === "string" ? key : key.url, origin).pathname;
  let openCache = () => {};
  const opened = new Promise<void>((resolve) => (openCache = resolve));
  const open = vi.fn(async (_name: string) => {
    await opened;
    return {
      put: async (key: Request | string, response: Response) => {
        await put?.();
        stored.set(keyOf(key), await response.text());
      },
    };
  });
  const network = vi.fn(async () => {
    if (offline) throw new TypeError("Failed to fetch");
    const response = new Response("Network body", { headers: { "Content-Type": contentType ?? "text/javascript" } });
    Object.defineProperty(response, "type", { value: "basic" });
    return response;
  });
  runInNewContext(stampServiceWorker(worker, "example-build"), {
    self: {
      location: { origin },
      addEventListener: (name: string, handler: (event: unknown) => void) => listeners.set(name, handler),
    },
    URL,
    fetch: network,
    caches: {
      match: async (key: Request | string) => {
        const body = stored.get(keyOf(key));
        return body === undefined ? undefined : new Response(body);
      },
      open,
    },
  });
  const request = new Request(new URL(path, origin));
  if (navigate) Object.defineProperty(request, "mode", { value: "navigate" });
  let response: Promise<Response> = Promise.reject(new Error("The worker did not respond"));
  response.catch(() => undefined);
  const lifetime: Promise<unknown>[] = [];
  listeners.get("fetch")!({
    request,
    respondWith: (answer: Promise<Response>) => (response = answer),
    waitUntil: (work: Promise<unknown>) => lifetime.push(work),
  });
  // Work the worker adds while earlier work is pending also counts.
  const settleLifetime = async () => {
    for (let index = 0; index < lifetime.length; index++) await lifetime[index];
  };
  return { response, lifetime, settleLifetime, openCache, open, stored };
}

describe("service worker runtime cache", () => {
  it.each([
    { branch: "static asset", path: "/assets/index-example.js", key: "/assets/index-example.js" },
    {
      branch: "navigation",
      path: "/library",
      navigate: true,
      contentType: "text/html; charset=utf-8",
      key: "/",
    },
  ])("stores a $branch response the page has already read", async ({ key, ...request }) => {
    const { response, settleLifetime, openCache, open, stored } = runtimeFetch(request);
    await expect(response.then((answer) => answer.text())).resolves.toBe("Network body");
    openCache();
    await settleLifetime();
    expect(open).toHaveBeenCalledWith("kikoto-app-example-build");
    expect([...stored]).toEqual([[key, "Network body"]]);
  });

  it.each([
    { branch: "static asset", path: "/assets/index-example.js" },
    { branch: "navigation", path: "/library", navigate: true, contentType: "text/html" },
  ])("keeps a $branch response intact when the cache write fails", async (request) => {
    const put = vi.fn().mockRejectedValue(new Error("Quota exceeded"));
    const { response, settleLifetime, openCache } = runtimeFetch({ ...request, put });
    openCache();
    await expect(response.then((answer) => answer.text())).resolves.toBe("Network body");
    await expect(settleLifetime()).resolves.toBeUndefined();
    expect(put).toHaveBeenCalledTimes(1);
  });

  it("serves a cached asset and absorbs its failed background refresh", async () => {
    const path = "/assets/index-example.js";
    const { response, lifetime, settleLifetime } = runtimeFetch({
      path,
      cached: { [path]: "Cached body" },
      offline: true,
    });
    await expect(response.then((answer) => answer.text())).resolves.toBe("Cached body");
    expect(lifetime).not.toHaveLength(0);
    await expect(settleLifetime()).resolves.toBeUndefined();
  });

  it("answers an offline navigation with the stored app shell", async () => {
    const { response } = runtimeFetch({
      path: "/library",
      navigate: true,
      cached: { "/": "App shell", "/offline.html": "Offline page" },
      offline: true,
    });
    await expect(response.then((answer) => answer.text())).resolves.toBe("App shell");
  });

  it("does not replace the app shell with a file opened in its own tab", async () => {
    const { response, settleLifetime, openCache, stored } = runtimeFetch({
      path: "/kikoto-icon-192.png",
      navigate: true,
      contentType: "image/png",
      cached: { "/": "App shell" },
    });
    openCache();
    await response;
    await settleLifetime();
    expect(stored.get("/")).toBe("App shell");
  });
});

describe("service worker build cache", () => {
  it("drops the previous build's cache when a new build activates", async () => {
    const buildId = serviceWorkerBuildId("v0.0.0", ["assets/index-example.js"]);
    const listeners = new Map<string, (event: { waitUntil: (work: Promise<unknown>) => void }) => void>();
    const cacheStore = {
      keys: vi.fn().mockResolvedValue(["kikoto-app-v3", `kikoto-app-${buildId}`]),
      delete: vi.fn().mockResolvedValue(true),
    };
    runInNewContext(stampServiceWorker(worker, buildId), {
      self: {
        location: { origin },
        addEventListener: (name: string, handler: (event: { waitUntil: (work: Promise<unknown>) => void }) => void) =>
          listeners.set(name, handler),
        clients: { claim: vi.fn().mockResolvedValue(undefined) },
      },
      caches: cacheStore,
    });
    let activation: Promise<unknown> = Promise.resolve();
    listeners.get("activate")!({ waitUntil: (work) => (activation = work) });
    await activation;
    expect(cacheStore.delete).toHaveBeenCalledTimes(1);
    expect(cacheStore.delete).toHaveBeenCalledWith("kikoto-app-v3");
  });

  it("names a new cache when the emitted assets change", () => {
    const previous = serviceWorkerBuildId("v0.0.0", ["index.html", "assets/index-a.js"]);
    expect(serviceWorkerBuildId("v0.0.0", ["assets/index-a.js", "index.html"])).toBe(previous);
    expect(serviceWorkerBuildId("v0.0.0", ["index.html", "assets/index-b.js"])).not.toBe(previous);
  });

  it("rejects a worker source without exactly one build placeholder", () => {
    expect(() => stampServiceWorker('const CACHE_NAME = "kikoto-app-v3";', "v0.0.0-example")).toThrow();
  });
});
