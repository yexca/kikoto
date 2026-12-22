// The production build stamps a per-build id here, so activation of a new
// build drops the previous build's cached assets.
const CACHE_NAME = "kikoto-app-__KIKOTO_SERVICE_WORKER_BUILD__";
// The server redirects /index.html to /, and a redirected response cannot answer
// a navigation, so the app shell is kept under the address that serves it.
const SHELL_PAGE = "/";
const APP_SHELL = [SHELL_PAGE, "/offline.html", "/manifest.webmanifest", "/kikoto-icon-64.png", "/kikoto-icon-192.png"];

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(CACHE_NAME).then((cache) => cache.addAll(APP_SHELL)));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((key) => key !== CACHE_NAME).map((key) => caches.delete(key))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("message", (event) => {
  if (event.data?.type === "SKIP_WAITING") void self.skipWaiting();
});

// Stores a copy in this build's cache. The copy is taken before returning,
// because the page may read the body while the cache is still opening. A failed
// write only leaves the entry out.
function store(event, key, response) {
  const copy = response.clone();
  event.waitUntil(
    caches
      .open(CACHE_NAME)
      .then((cache) => cache.put(key, copy))
      .catch(() => undefined),
  );
}

// A file opened in its own tab is a navigation too, but only a page can stand
// in for the app shell.
function isAppShell(response) {
  return response.ok && (response.headers.get("content-type") ?? "").startsWith("text/html");
}

self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;
  // The Android shell answers its downloaded files at /_kikoto_offline/ only
  // for requests that reach the web view itself, never from this cache.
  if (
    url.pathname.startsWith("/api/") ||
    url.pathname.startsWith("/_kikoto_offline/") ||
    request.headers.has("range") ||
    request.destination === "audio" ||
    request.destination === "video"
  )
    return;

  if (request.mode === "navigate") {
    event.respondWith(
      fetch(request)
        .then((response) => {
          if (isAppShell(response)) store(event, SHELL_PAGE, response);
          return response;
        })
        .catch(async () => (await caches.match(SHELL_PAGE)) ?? (await caches.match("/offline.html"))),
    );
    return;
  }

  event.respondWith(
    caches.match(request).then((cached) => {
      const network = fetch(request).then((response) => {
        if (response.ok && response.type === "basic") store(event, request, response);
        return response;
      });
      // A cached answer ends the event before the refresh does, and nothing
      // else handles the refresh when the server is unreachable.
      event.waitUntil(network.catch(() => undefined));
      return cached ?? network;
    }),
  );
});
