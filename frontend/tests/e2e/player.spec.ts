import { expect, test, type Locator, type Page, type Route } from "@playwright/test";
import type { WorkPlaybackCursorResponse, WorkProgressSummary, WorkResumeQueue } from "../../src/lib/api";
import type { PlaybackReport } from "../../src/lib/playbackReportApi";
import { playbackReportResultFixture } from "./fixtures/playback-reports";
import {
  persistedTrack,
  persistedPlayerTracks,
  playerQueueStorageBaseKey,
  playerProgressStorageBaseKey,
  silentWav,
  mockApplication,
  seedPlayer,
  readScopedPlayerState,
  mediaFixture,
  queuedTrackFixture,
  seedPlayerQueue,
  seedPlaybackSourcePreferences,
  work,
} from "./fixtures/player-library";
import { runtimeSettingsFixture } from "./fixtures/api";

function savedCursorFixture(positionSeconds: number): WorkProgressSummary {
  return {
    workId: 1,
    mediaWorkId: 1,
    mediaItemId: 1,
    fileSourceId: 1,
    locationId: 1,
    locationType: "local",
    title: "01.wav",
    positionSeconds,
    durationSeconds: 180,
    lastPlayedAt: "2026-01-01 00:00:00",
    completed: false,
  };
}

function serveSeekableAudio(route: Route, media: Buffer, headers: Record<string, string> = {}) {
  const range = /^bytes=(\d+)-(\d*)$/.exec(route.request().headers().range ?? "");
  const start = range ? Number(range[1]) : 0;
  const end = range?.[2] ? Math.min(Number(range[2]), media.length - 1) : media.length - 1;
  return route.fulfill({
    status: range ? 206 : 200,
    contentType: "audio/wav",
    headers: {
      "Accept-Ranges": "bytes",
      ...headers,
      ...(range ? { "Content-Range": `bytes ${start}-${end}/${media.length}` } : {}),
    },
    body: media.subarray(start, end + 1),
  });
}

// Each locator tap waits for actionability first, which on a slow runner can
// push two taps outside the cover's 360 ms double-tap window. Wait for the
// target once, then tap the same point twice.
async function doubleTap(page: Page, target: Locator) {
  await target.tap({ trial: true });
  const box = await target.boundingBox();
  expect(box).not.toBeNull();
  const x = box!.x + box!.width / 2;
  const y = box!.y + box!.height / 2;
  await page.touchscreen.tap(x, y);
  await page.touchscreen.tap(x, y);
}

function servePreparedAudio(route: Route, media: Buffer) {
  return serveSeekableAudio(route, media, { "X-Kikoto-Playback-Delivery": "transcoded" });
}

for (const mode of ["Order", "Loop", "Repeat one"] as const) {
  test(`single-track queue handles audio ending in ${mode} mode`, async ({ page }) => {
    await mockApplication(page);
    await seedPlayer(page);
    const audio = silentWav(4);
    await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) => serveSeekableAudio(route, audio));
    await page.goto("/");
    await page.getByText("Test track.wav", { exact: true }).click();
    if (mode !== "Order") {
      await page.getByRole("button", { name: "Order. Change playback mode", exact: true }).click();
    }
    if (mode === "Repeat one") {
      await page.getByRole("button", { name: "Loop. Change playback mode", exact: true }).click();
    }
    await expect(page.getByRole("button", { name: `${mode}. Change playback mode`, exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Play", exact: true }).click();
    const element = page.locator("audio");
    await expect(element).toHaveJSProperty("paused", false);

    for (let ending = 0; ending < (mode === "Order" ? 1 : 2); ending += 1) {
      await page.evaluate(
        () =>
          new Promise<void>((resolve) => {
            const audio = document.querySelector("audio")!;
            audio.addEventListener("ended", () => resolve(), { once: true });
            audio.currentTime = audio.duration - 0.05;
          }),
      );
      if (mode === "Order") {
        await expect(element).toHaveJSProperty("paused", true);
        await expect(page.getByRole("button", { name: "Play", exact: true })).toBeVisible();
      } else {
        await expect(element).toHaveJSProperty("paused", false);
        await expect.poll(() => element.evaluate((audio: HTMLAudioElement) => audio.currentTime)).toBeLessThan(1);
        await expect(page.getByRole("button", { name: "Pause", exact: true })).toBeVisible();
      }
    }
  });
}

test("full player collapses from the upper content area and double-tapping its cover opens work detail", async ({
  page,
}) => {
  await mockApplication(page);
  await seedPlayer(page);
  await page.goto("/");

  await page.getByText("Test track.wav", { exact: true }).click();
  let fullPlayer = page.locator('[data-player-surface="full"]');
  await expect(fullPlayer).toBeVisible();
  await expect(fullPlayer.getByText("Test circle", { exact: true })).toBeVisible();
  const fullBox = await fullPlayer.boundingBox();
  expect(fullBox).not.toBeNull();
  await page.mouse.move(fullBox!.x + 18, fullBox!.y + fullBox!.height * 0.42);
  await page.mouse.down();
  await page.mouse.move(fullBox!.x + 18, fullBox!.y + fullBox!.height * 0.42 + 130, { steps: 5 });
  await page.mouse.up();
  await expect(fullPlayer).toBeHidden();

  await page.getByText("Test track.wav", { exact: true }).click();
  fullPlayer = page.locator('[data-player-surface="full"]');
  await expect(fullPlayer).toBeVisible();
  const cover = fullPlayer.getByRole("button", { name: "Open work detail" });
  await doubleTap(page, cover);
  await expect(page).toHaveURL(/\/RJ00000000$/);
  await expect(fullPlayer).toBeHidden();
});

test("double-tapping the cover opens the work in the destination its playback started from", async ({ page }) => {
  await mockApplication(page);
  await seedPlayer(page, { ...persistedTrack, originPage: "circles" });
  await page.goto("/");

  await page.getByText("Test track.wav", { exact: true }).click();
  const fullPlayer = page.locator('[data-player-surface="full"]');
  const cover = fullPlayer.getByRole("button", { name: "Open work detail" });
  await doubleTap(page, cover);

  await expect(page).toHaveURL(/\/RJ00000000$/);
  await expect(page.getByTestId("directory-file-row").first()).toBeVisible();
  const tabs = page.locator("footer");
  await expect(tabs.getByRole("button", { name: "Circles", exact: true })).toHaveAttribute("aria-current", "page");
  await expect(tabs.getByRole("button", { name: "Library", exact: true })).not.toHaveAttribute("aria-current", "page");
});

test("entering a playing work opens the current track folder", async ({ page }) => {
  const playingTrack = {
    ...persistedTrack,
    mediaItemId: 2,
    locationId: 2,
    title: "Playing track",
    folderPath: "Playing",
    streamUrl: "/api/media/2/stream",
    locations: [{ ...persistedTrack.locations[0], locationId: 2, streamUrl: "/api/media/2/stream" }],
  };
  const mediaItems = [
    mediaFixture(1, "Default track", "RJ00000000/Default/Default track.mp3", "audio"),
    mediaFixture(2, "Playing track", "RJ00000000/Playing/Playing track.mp3", "audio"),
  ];
  await page.addInitScript(() => {
    HTMLMediaElement.prototype.play = function play() {
      this.dispatchEvent(new Event("play"));
      return Promise.resolve();
    };
  });
  await mockApplication(page, undefined, false, 1, 0, mediaItems);
  // Directory routing rules can load after the work; their arrival must not discard the playback folder.
  let holdRuntimeSettings = false;
  let releaseRuntimeSettings = () => {};
  const runtimeSettingsReleased = new Promise<void>((resolve) => {
    releaseRuntimeSettings = resolve;
  });
  let heldRuntimeSettingsRequests = 0;
  await page.route("**/api/runtime-settings", async (route) => {
    if (holdRuntimeSettings) {
      heldRuntimeSettingsRequests += 1;
      await runtimeSettingsReleased;
    }
    await route.fulfill({ json: runtimeSettingsFixture() });
  });
  await seedPlayer(page, playingTrack);
  await page.goto("/");

  await page.getByText("Playing track", { exact: true }).click();
  const fullPlayer = page.locator('[data-player-surface="full"]');
  await fullPlayer.getByRole("button", { name: "Play", exact: true }).click();
  await expect(fullPlayer.getByRole("button", { name: "Pause", exact: true })).toBeVisible();
  const cover = fullPlayer.getByRole("button", { name: "Open work detail" });
  holdRuntimeSettings = true;
  await doubleTap(page, cover);

  await expect(page).toHaveURL(/\/RJ00000000$/);
  const breadcrumb = page.getByTestId("directory-breadcrumb-current");
  await expect(breadcrumb).toHaveText("Playing");
  await expect.poll(() => heldRuntimeSettingsRequests).toBeGreaterThan(0);
  const settingsResponse = page.waitForResponse("**/api/runtime-settings");
  releaseRuntimeSettings();
  await settingsResponse;
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  await expect(breadcrumb).toHaveText("Playing");
});

test("mobile full player gives artwork room and does not latch transport feedback", async ({ page }) => {
  await mockApplication(page);
  await seedPlayer(page);
  await page.goto("/");

  await page.getByText("Test track.wav", { exact: true }).click();
  const fullPlayer = page.locator('[data-player-surface="full"]');
  const cover = fullPlayer.getByRole("button", { name: "Open work detail" });
  const forward = fullPlayer.getByRole("button", { name: "Forward 30 seconds" });
  await expect(fullPlayer).toBeVisible();

  const [fullBox, coverBox] = await Promise.all([fullPlayer.boundingBox(), cover.boundingBox()]);
  expect(fullBox).not.toBeNull();
  expect(coverBox).not.toBeNull();
  expect(coverBox!.width).toBeGreaterThan(fullBox!.width * 0.8);

  const readTransportStyle = () =>
    forward.evaluate((element) => {
      const style = getComputedStyle(element);
      return {
        backgroundColor: style.backgroundColor,
        borderColor: style.borderColor,
        color: style.color,
      };
    });
  const restingStyle = await readTransportStyle();
  await forward.tap();
  await expect.poll(readTransportStyle).toEqual(restingStyle);
});

test("current lyric line follows playback and opens the lyrics panel", async ({ page }) => {
  const lyricsTrack = {
    ...persistedTrack,
    lyricsLocationId: 9,
    lyricsTitle: "lyrics.lrc",
    autoLyricsLocationId: 9,
    lyricsChoices: [
      {
        mediaItemId: 9,
        locationId: 9,
        title: "lyrics.lrc",
        path: "Main/lyrics.lrc",
        reason: "same_stem" as const,
      },
      {
        mediaItemId: 10,
        locationId: 10,
        title: "translation.srt",
        path: "Main/translation.srt",
        reason: "shared_folder" as const,
      },
    ],
  };
  await mockApplication(page);
  await seedPlayer(page, lyricsTrack);
  await page.goto("/");
  await page.getByText("Test track.wav", { exact: true }).click();

  const preview = page.getByRole("button", { name: "Open lyrics" });
  await expect(preview).toBeVisible();
  await page.locator("audio").evaluate((audio) => {
    Object.defineProperty(audio, "currentTime", { configurable: true, value: 31 });
    audio.dispatchEvent(new Event("timeupdate"));
  });
  const activeIndex = 6;

  await preview.click();
  await expect(page.locator(`[data-lyric-index="${activeIndex}"]`)).toHaveAttribute("aria-current", "true");
  const fullPlayer = page.locator('[data-player-surface="full"]');
  const playerBefore = await fullPlayer.boundingBox();
  expect(playerBefore).not.toBeNull();
  const lyricsSelect = page.getByRole("combobox", { name: "Lyrics" });
  await expect(lyricsSelect).toHaveText("Auto");
  await lyricsSelect.click();
  await expect(page.locator("body")).not.toHaveAttribute("data-scroll-locked");
  const playerAfter = await fullPlayer.boundingBox();
  expect(playerAfter).not.toBeNull();
  expect(Math.abs(playerAfter!.x - playerBefore!.x)).toBeLessThan(0.5);
  expect(Math.abs(playerAfter!.width - playerBefore!.width)).toBeLessThan(0.5);

  await page.keyboard.press("Escape");
  await expect(page.getByRole("listbox")).toBeHidden();
  await lyricsSelect.click();

  const lyricsOptions = page.getByRole("listbox");
  await expect(lyricsOptions.getByRole("option")).toHaveText(["Auto", "lyrics.lrc", "translation.srt"]);
  await lyricsOptions.getByRole("option", { name: "translation.srt", exact: true }).click();
  await expect(lyricsSelect).toHaveText("translation.srt");
});

test("@desktop player keeps speed and the playback mode under More", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayer(page);
  const mediaRequests: string[] = [];
  page.on("request", (request) => {
    const url = new URL(request.url());
    if (url.pathname.startsWith("/api/media/1/") && request.method() === "GET") mediaRequests.push(request.url());
  });
  const requested = (match: (url: URL) => boolean) =>
    expect.poll(() => mediaRequests.some((requestURL) => match(new URL(requestURL)))).toBe(true);
  await page.goto("/");

  await requested((url) => url.pathname === "/api/media/1/stream");
  await expect(page.getByRole("button", { name: /Playback speed .* times/ })).toHaveCount(0);
  await page.getByRole("button", { name: "More player options" }).click();
  const options = page.getByRole("dialog", { name: "More player options" });
  const speed = options.getByRole("group", { name: "Playback speed" });
  const mode = options.getByRole("group", { name: "Playback mode" });
  const scope = options.getByRole("group", { name: "Applies to" });
  await expect(speed.getByRole("button")).toHaveText(["0.75", "1", "1.25", "1.5", "2"]);
  await expect(speed.getByRole("button", { name: "1", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(mode.getByRole("button")).toHaveText(["Auto", "Compatible", "Direct"]);
  await expect(mode.getByRole("button", { name: "Auto" })).toHaveAttribute("aria-pressed", "true");
  // Automatic mode says how the track plays, and offers no scope.
  await expect(options.getByText("Original file", { exact: true })).toBeVisible();
  await expect(scope).toHaveCount(0);

  await speed.getByRole("button", { name: "1.25", exact: true }).click();
  await expect(speed.getByRole("button", { name: "1.25", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(options.getByText("1.25×", { exact: true })).toBeVisible();
  await expect(page.locator("audio")).toHaveJSProperty("playbackRate", 1.25);

  await mode.getByRole("button", { name: "Compatible" }).click();
  await requested((url) => url.pathname === "/api/media/1/hls/index.m3u8");
  await expect(scope.getByRole("button", { name: "This track" })).toHaveAttribute("aria-pressed", "true");

  await mode.getByRole("button", { name: "Direct" }).click();
  await requested((url) => url.pathname === "/api/media/1/stream" && url.searchParams.get("original") === "1");

  await scope.getByRole("button", { name: "This queue" }).click();
  await expect(scope.getByRole("button", { name: "This queue" })).toHaveAttribute("aria-pressed", "true");
  await mode.getByRole("button", { name: "Compatible" }).click();
  await scope.getByRole("button", { name: "Always" }).click();
  await expect
    .poll(() =>
      page.evaluate(() => {
        const key = `kikoto:player-compatibility:v1:${encodeURIComponent(window.location.origin)}:anonymous`;
        return JSON.parse(localStorage.getItem(key) ?? "null");
      }),
    )
    .toEqual({ version: 2, mode: "compatible", scope: "always" });

  mediaRequests.length = 0;
  await page.reload();
  await requested((url) => url.pathname === "/api/media/1/hls/index.m3u8");
  await page.getByRole("button", { name: "More player options" }).click();
  await expect(mode.getByRole("button", { name: "Compatible" })).toHaveAttribute("aria-pressed", "true");
  await expect(scope.getByRole("button", { name: "Always" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("button", { name: "Volume" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Play", exact: true })).not.toHaveClass(/shadow-primary/);
});

test("@desktop playback speed carries over to the next track", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayerQueue(page, [
    queuedTrackFixture(0, "Test track.wav"),
    queuedTrackFixture(1, "Second queued track.wav"),
  ]);
  await page.goto("/");

  const audio = page.locator("audio");
  await page.getByRole("button", { name: "More player options" }).click();
  const speed = page.getByRole("group", { name: "Playback speed" });
  await speed.getByRole("button", { name: "1.5", exact: true }).click();
  await expect(speed.getByRole("button", { name: "1.5", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.playbackRate)).toBe(1.5);
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: "Next", exact: true }).click();
  await expect
    .poll(() => audio.evaluate((element: HTMLAudioElement) => new URL(element.src).pathname))
    .toBe("/api/media/2/stream");
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.readyState)).toBeGreaterThan(0);
  expect(await audio.evaluate((element: HTMLAudioElement) => element.playbackRate)).toBe(1.5);
  await page.getByRole("button", { name: "More player options" }).click();
  await expect(speed.getByRole("button", { name: "1.5", exact: true })).toHaveAttribute("aria-pressed", "true");
});

test("@desktop player scrolls overflowing metadata and closes queue options outside the menu", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  const longTitle = "A deliberately long track title that cannot fit inside the compact player or queue row";
  const secondTrack = {
    ...persistedTrack,
    queueItemId: "e2e-track-2",
    locationId: 2,
    title: "Second queued track.wav",
  };
  persistedPlayerTracks.set(page, [
    { ...persistedTrack, title: longTitle, workTitle: `${persistedTrack.workTitle} with an extended display name` },
    secondTrack,
  ]);
  await page.addInitScript(
    ({ first, second, baseKey }) => {
      const key = `${baseKey}:${encodeURIComponent(window.location.origin)}:anonymous`;
      localStorage.setItem(
        key,
        JSON.stringify({
          version: 1,
          queue: [first, second],
          currentIndex: 0,
          mode: "order",
          playbackRate: 1,
          sleepTimer: null,
        }),
      );
    },
    {
      first: {
        ...persistedTrack,
        title: longTitle,
        workTitle: `${persistedTrack.workTitle} with an extended display name`,
      },
      second: secondTrack,
      baseKey: playerQueueStorageBaseKey,
    },
  );
  await page.goto("/");

  // Only the line that overflows scrolls; the short artist line stays still.
  const fullLines = page.locator("[data-player-title-block] [data-marquee]");
  await expect(fullLines).toHaveCount(2);
  await expect(fullLines.first()).toHaveAttribute("data-marquee", "auto");
  await expect(fullLines.first()).toContainText(longTitle);
  await expect(fullLines.last()).toHaveAttribute("data-marquee", "static");
  await expect(fullLines.last()).toHaveText("Test circle");
  await expect
    .poll(() =>
      fullLines
        .first()
        .locator("[data-marquee-track]")
        .evaluate((element) => element.getAnimations().length),
    )
    .toBe(1);

  await page.getByRole("button", { name: "Playback queue" }).click();
  const queueMarquee = page
    .getByRole("listitem")
    .filter({ hasText: longTitle })
    .locator('[data-marquee="auto"]', { hasText: longTitle });
  await expect(queueMarquee).toBeVisible();
  await expect(queueMarquee.locator("[data-marquee-copy]")).toHaveCount(2);
  await expect(queueMarquee.locator("[data-marquee-copy]").nth(1)).toHaveAttribute("aria-hidden", "true");
  await expect
    .poll(() => queueMarquee.locator("[data-marquee-track]").evaluate((element) => element.getAnimations().length))
    .toBe(1);
  await page.getByRole("button", { name: `Options for ${longTitle}` }).click();
  await expect(page.getByRole("menuitem", { name: "Move down" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Remove" })).toBeVisible();
  await page.locator("header").click({ position: { x: 10, y: 10 } });
  await expect(page.getByRole("menuitem", { name: "Remove" })).toBeHidden();

  await page.getByRole("button", { name: "Collapse player" }).click();
  const compactLines = page.locator('[data-player-surface="compact"] [data-marquee]');
  await expect(compactLines).toHaveCount(2);
  const compactMarquee = compactLines.first();
  await expect(compactMarquee).toHaveAttribute("data-marquee", "auto");
  await expect(compactMarquee.locator("[data-marquee-copy]")).toHaveCount(2);
  await expect(compactLines.last()).toHaveAttribute("data-marquee", "static");
  await expect(compactLines.last()).toHaveText("Test circle");
  await expect(page.locator('[data-player-surface="compact"]')).not.toContainText(
    "Tagged mobile work with an extended display name",
  );
  const compactTrack = compactMarquee.locator("[data-marquee-track]");
  await expect(compactTrack).toHaveAttribute("data-marquee-pause-ms", "2500");
  await expect.poll(() => compactTrack.evaluate((element) => element.getAnimations().length)).toBe(1);
  const compactKeyframes = await compactTrack.evaluate(
    (element) =>
      (element.getAnimations()[0]?.effect as KeyframeEffect | null)
        ?.getKeyframes()
        .map((frame) => ({ offset: frame.offset, transform: frame.transform })) ?? [],
  );
  expect(compactKeyframes).toHaveLength(3);
  expect(compactKeyframes[0].transform).toBe(compactKeyframes[1].transform);
  expect(compactKeyframes[1].offset).toBeGreaterThan(0);
});

test("@desktop queue row that starts playing scrolls its bolder title by its own width", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  const secondTitle = "Another deliberately long queued track title that the queue row cannot show in full";
  const first = { ...persistedTrack, title: "First queued track.wav" };
  const second = { ...persistedTrack, queueItemId: "e2e-track-2", locationId: 2, title: secondTitle };
  persistedPlayerTracks.set(page, [first, second]);
  await page.addInitScript(
    ({ queue, baseKey }) => {
      const key = `${baseKey}:${encodeURIComponent(window.location.origin)}:anonymous`;
      localStorage.setItem(
        key,
        JSON.stringify({ version: 1, queue, currentIndex: 0, mode: "order", playbackRate: 1, sleepTimer: null }),
      );
    },
    { queue: [first, second], baseKey: playerQueueStorageBaseKey },
  );
  await page.route(/\/api\/media\/\d+\/stream(?:\?.*)?$/, (route) =>
    route.fulfill({ status: 200, contentType: "audio/wav", body: silentWav(100) }),
  );
  await page.goto("/");
  // A platform font may draw both weights at one width; the spacing makes the
  // playing row's title wider than its resting one on every platform.
  await page.addStyleTag({ content: "[data-queue-row] .font-semibold { letter-spacing: 0.1em; }" });

  await page.getByRole("button", { name: "Playback queue" }).click();
  const row = page.getByRole("listitem").filter({ hasText: secondTitle });
  const line = row.locator('[data-marquee="auto"]', { hasText: secondTitle });
  await expect(line).toBeVisible();
  // The row was measured at its resting weight; playing it sets the title bolder.
  await row
    .getByRole("button", { name: new RegExp(secondTitle) })
    .first()
    .click();
  await expect(row.getByRole("button", { name: new RegExp(secondTitle) }).first()).toHaveAttribute(
    "aria-current",
    "true",
  );

  // The scroll ends where the second copy started, so the loop has no seam.
  const scrollEnd = () =>
    line.locator("[data-marquee-track]").evaluate((element) => {
      const frames = (element.getAnimations()[0]?.effect as KeyframeEffect | null)?.getKeyframes() ?? [];
      const transform = String(frames.at(-1)?.transform ?? "");
      return Number(/translateX\(-([\d.]+)px\)/.exec(transform)?.[1] ?? 0);
    });
  const copyStart = () =>
    line.locator("[data-marquee-copy]").evaluateAll((copies) => {
      const [own, repeated] = copies.map((copy) => copy.getBoundingClientRect().left);
      return Math.round(repeated - own);
    });
  await expect.poll(async () => Math.abs((await scrollEnd()) - (await copyStart()))).toBeLessThanOrEqual(1);
});

test("@desktop compact player supports relative drag seeking and global playback shortcuts", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayer(page);
  await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) =>
    route.fulfill({ status: 200, contentType: "audio/wav", body: silentWav(100) }),
  );
  await page.goto("/");
  const audio = page.locator("audio");
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.duration)).toBeGreaterThan(99);
  const seek = page.getByRole("slider", { name: "Seek" });
  await seek.fill("60");
  await expect(seek).toHaveValue("60");
  await audio.evaluate((element: HTMLAudioElement) => {
    Object.defineProperty(element, "currentTime", { configurable: true, writable: true, value: 40 });
    element.dispatchEvent(new Event("timeupdate"));
    element.dispatchEvent(new Event("seeked"));
  });
  await expect(seek).toHaveValue("60");
  await audio.evaluate((element: HTMLAudioElement) => {
    element.currentTime = 60;
    element.dispatchEvent(new Event("seeked"));
  });

  await page.getByRole("button", { name: "Collapse player" }).click();
  await audio.evaluate((element: HTMLAudioElement) => {
    element.currentTime = 40;
    element.dispatchEvent(new Event("timeupdate"));
  });
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.currentTime)).toBeGreaterThan(39);
  const compact = page.locator('[data-player-surface="compact"]');
  const box = await compact.boundingBox();
  expect(box).not.toBeNull();
  await page.mouse.move(box!.x + box!.width * 0.5, box!.y + box!.height * 0.5);
  await page.mouse.down();
  await page.mouse.move(box!.x + box!.width * 0.75, box!.y + box!.height * 0.5, { steps: 4 });
  // The page's loading status is also a polite live region; the scrub readout is the compact player's own.
  const scrubOverlay = compact.locator('[aria-live="polite"]');
  await expect(scrubOverlay).toBeVisible();
  const scrubDeltaText = await scrubOverlay.textContent();
  const scrubDeltaSeconds = Number(/\+([\d.]+)s/.exec(scrubDeltaText ?? "")?.[1] ?? 0);
  expect(scrubDeltaSeconds).toBeGreaterThan(4.5);
  await page.mouse.up();
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.currentTime)).toBeGreaterThan(44.5);
  await expect(page.locator('[data-player-surface="full"]')).toBeHidden();

  await page.keyboard.press("ArrowRight");
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.currentTime)).toBeGreaterThan(53.6);
  await page.keyboard.press("Space");
  await expect(page.getByRole("button", { name: "Pause", exact: true })).toBeVisible();
  expect(await readScopedPlayerState(page, playerProgressStorageBaseKey)).toBeNull();
});

test("@desktop a clicked control gives up the playback shortcuts and a tabbed-to seek bar keeps its arrows", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayer(page);
  const media = silentWav(100);
  await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) => serveSeekableAudio(route, media));
  await page.goto("/");
  const audio = page.locator("audio");
  const position = () => audio.evaluate((element: HTMLAudioElement) => element.currentTime);
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.duration)).toBeGreaterThan(99);
  const focusedOn = () => page.evaluate(() => document.activeElement?.getAttribute("aria-label") ?? "body");

  const back = page.getByRole("button", { name: /^Back \d+ seconds$/ });
  const forward = page.getByRole("button", { name: /^Forward \d+ seconds$/ });
  const stepOf = async (button: Locator) => Number(/\d+/.exec((await button.getAttribute("aria-label")) ?? "")?.[0]);
  const backSeconds = await stepOf(back);
  const forwardSeconds = await stepOf(forward);
  await back.click();
  await page.keyboard.press("Space");
  await expect(page.getByRole("button", { name: "Pause", exact: true })).toBeVisible();
  await expect.poll(focusedOn).toBe("body");
  await page.keyboard.press("Space");
  await expect(page.getByRole("button", { name: "Play", exact: true })).toBeVisible();

  // A clicked seek bar seeks by the forward step, not its own fine step, and lets go of focus.
  const seek = page.getByRole("slider", { name: "Seek" });
  await seek.click();
  const clicked = await position();
  await page.keyboard.press("ArrowRight");
  await expect.poll(position).toBeGreaterThan(clicked + forwardSeconds - 0.5);
  await expect(seek).not.toBeFocused();

  // Reached with the keyboard, the seek bar keeps the arrows and steps by the same amount.
  await seek.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await expect(seek).toBeFocused();
  const tabbed = await position();
  await page.keyboard.press("ArrowLeft");
  await expect.poll(position).toBeLessThan(tabbed - backSeconds + 0.5);
  await expect(seek).toBeFocused();
  await expect(page.getByRole("button", { name: "Play", exact: true })).toBeVisible();
});

test("@desktop mini player delays hiding hover actions", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayer(page);
  await page.clock.install();
  await page.goto("/");

  await page.getByRole("button", { name: "Collapse player" }).click();
  await page.getByRole("button", { name: "Mini player" }).click();
  const mini = page.locator('[data-player-surface="mini"]');
  const compactAction = page.getByRole("button", { name: "Open compact player" });
  await mini.hover();
  await expect.poll(() => compactAction.evaluate((element) => getComputedStyle(element).opacity)).toBe("1");

  // The actions stay for 900 ms after the pointer leaves, measured on the page clock. They keep taking input while
  // they are open; their opacity only starts to fade once they close, so the input state tells the two apart.
  await page.mouse.move(0, 0);
  await page.clock.runFor(350);
  await expect.poll(() => compactAction.evaluate((element) => getComputedStyle(element).pointerEvents)).toBe("auto");
  await page.clock.runFor(700);
  await expect.poll(() => compactAction.evaluate((element) => getComputedStyle(element).pointerEvents)).toBe("none");
  await expect.poll(() => compactAction.evaluate((element) => getComputedStyle(element).opacity)).toBe("0");
});

test("@desktop player restores the user's compact dock preference", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayer(page);
  await page.goto("/");

  await page.getByRole("button", { name: "Collapse player" }).click();
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.playerMode)).toBe("compact");
  await page.reload();
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.playerMode)).toBe("compact");
});

test("@desktop compact player reserves the final directory action area", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const mediaItems = Array.from({ length: 24 }, (_, index) =>
    mediaFixture(index + 1, `track-${index + 1}.mp3`, `RJ00000000/track-${index + 1}.mp3`, "audio"),
  );
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await seedPlayer(page, persistedTrack, 1);
  await page.goto("/RJ00000000");
  await page.getByRole("button", { name: "Collapse player" }).click();
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.playerMode)).toBe("compact");
  await expect(page.getByTestId("directory-file-row")).toHaveCount(mediaItems.length);

  const compact = page.locator('[data-player-surface="compact"]');
  const lastRow = page.getByTestId("directory-file-row").last();
  await expect
    .poll(async () => {
      await page.evaluate(() => window.scrollTo(0, document.scrollingElement?.scrollHeight ?? 0));
      const [compactBox, rowBox] = await Promise.all([compact.boundingBox(), lastRow.boundingBox()]);
      return Boolean(compactBox && rowBox && rowBox.y + rowBox.height < compactBox.y);
    })
    .toBe(true);

  const [compactBox, rowBox, contentPadding, sidebarBox] = await Promise.all([
    compact.boundingBox(),
    lastRow.boundingBox(),
    page.getByRole("main").evaluate((element) => Number.parseFloat(getComputedStyle(element).paddingBottom)),
    page
      .getByRole("complementary")
      .filter({ has: page.getByRole("button", { name: "Collapse sidebar", exact: true }) })
      .boundingBox(),
  ]);
  expect(compactBox).not.toBeNull();
  expect(rowBox).not.toBeNull();
  expect(sidebarBox).not.toBeNull();
  expect(contentPadding).toBeGreaterThanOrEqual(120);
  expect(rowBox!.y + rowBox!.height).toBeLessThan(compactBox!.y);
  expect(Math.abs(sidebarBox!.y)).toBeLessThanOrEqual(1);
  expect(Math.abs(sidebarBox!.height - 800)).toBeLessThanOrEqual(1);
  await expect(lastRow.getByRole("button", { name: /More actions for track-24\.mp3/ })).toBeVisible();
});

async function swipeCompact(page: Page, deltaY: number) {
  const box = await page.locator('[data-player-surface="compact"]').boundingBox();
  expect(box).not.toBeNull();
  const x = box!.x + box!.width * 0.3;
  const y = box!.y + box!.height * 0.5;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x, y + deltaY, { steps: 4 });
  await page.mouse.up();
}

test("compact player swipes up to full and down to mini on phones", async ({ page }) => {
  await mockApplication(page);
  await seedPlayer(page);
  await page.goto("/");
  const playerMode = () => page.evaluate(() => document.documentElement.dataset.playerMode);

  await expect.poll(playerMode).toBe("compact");
  // The phone bar keeps only play and next; swiping down is the way to Mini.
  await expect(page.getByRole("button", { name: "Mini player" })).toHaveCount(0);
  // A short swipe springs back and does not count as a tap on the track title.
  await swipeCompact(page, -12);
  await expect
    .poll(() => page.locator('[data-player-surface="compact"]').evaluate((bar) => getComputedStyle(bar).transform))
    .toBe("none");
  expect(await playerMode()).toBe("compact");

  await swipeCompact(page, -80);
  await expect.poll(playerMode).toBe("full");
  await page.getByRole("button", { name: "Collapse player" }).click();
  await swipeCompact(page, 40);
  await expect.poll(playerMode).toBe("mini");
});

test("mini player opens compact on tap, persists its snapped edge, and compact mode reserves page space", async ({
  page,
}) => {
  await mockApplication(page);
  await seedPlayer(page);
  await page.goto("/");

  const padding = await page
    .getByRole("main")
    .evaluate((element) => Number.parseFloat(getComputedStyle(element).paddingBottom));
  expect(padding).toBeGreaterThanOrEqual(160);
  await swipeCompact(page, 40);
  const mini = page.locator('[data-player-surface="mini"]');
  await expect(mini).toBeVisible();
  await mini.tap({ position: { x: 8, y: 46 } });
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.playerMode)).toBe("compact");
  await swipeCompact(page, 40);
  await expect(mini).toBeVisible();

  const box = await mini.boundingBox();
  expect(box).not.toBeNull();
  await page.mouse.move(box!.x + 8, box!.y + 46);
  await page.mouse.down();
  await page.mouse.move(12, Math.max(20, box!.y - 30), { steps: 5 });
  await page.mouse.up();
  await expect
    .poll(() => page.evaluate(() => JSON.parse(localStorage.getItem("kikoto:player-mini-position:v1") ?? "null")?.side))
    .toBe("left");

  await page.reload();
  await expect.poll(() => page.evaluate(() => document.documentElement.dataset.playerMode)).toBe("mini");
  const restored = await page.locator('[data-player-surface="mini"]').boundingBox();
  expect(restored).not.toBeNull();
  expect(restored!.x).toBeLessThanOrEqual(10);
});

test("audio preparation shows a busy control and can be paused before it completes", async ({ page }) => {
  await mockApplication(page);
  await seedPlayer(page);
  let releasePreparation!: () => void;
  const prepared = new Promise<void>((resolve) => {
    releasePreparation = resolve;
  });
  await page.route("**/api/media/1/stream?*", async (route) => {
    await prepared;
    await route.fulfill({ status: 200, contentType: "audio/wav", body: silentWav() });
  });
  try {
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await page.getByText("Test track.wav", { exact: true }).click();
    await page.getByRole("button", { name: "Play", exact: true }).click();
    const pause = page.getByRole("button", { name: "Pause", exact: true });
    await expect(pause).toHaveAttribute("aria-busy", "true");
    await pause.click();
    await expect(page.getByRole("button", { name: "Play", exact: true })).toHaveAttribute("aria-busy", "false");
    releasePreparation();
    await expect
      .poll(() => page.locator("audio").evaluate((audio: HTMLAudioElement) => audio.readyState))
      .toBeGreaterThanOrEqual(1);
    await expect(page.locator("audio")).toHaveJSProperty("paused", true);
  } finally {
    releasePreparation();
  }
});

test("failed prepared audio retries without repeated compatibility conversion or losing position", async ({ page }) => {
  await mockApplication(page);
  await seedPlayer(page);
  let fail = true;
  const media = silentWav(180);
  const requests: string[] = [];
  await page.route("**/api/media/1/stream?*", async (route) => {
    requests.push(route.request().url());
    if (!fail) {
      await servePreparedAudio(route, media);
      return;
    }
    await route.fulfill({
      status: 503,
      contentType: "application/json",
      headers: { "X-Kikoto-Playback-Delivery": "transcoded" },
      body: '{"code":"media_transcode_unavailable"}',
    });
  });
  await page.goto("/");
  const retry = page.getByRole("button", { name: "Retry", exact: true });
  await expect(retry).toBeVisible();
  await expect(page.getByText(/could not play as it is/)).toHaveCount(0);
  expect(requests.every((url) => !new URL(url).searchParams.has("forceTranscode"))).toBe(true);
  fail = false;
  await retry.click();
  await expect
    .poll(() => page.locator("audio").evaluate((audio: HTMLAudioElement) => audio.currentTime))
    .toBeGreaterThan(0);
  await expect(page.locator("audio")).toHaveJSProperty("error", null);

  await page.locator("audio").evaluate((audio: HTMLAudioElement) => {
    audio.currentTime = 42;
  });
  await expect
    .poll(() => page.locator("audio").evaluate((audio: HTMLAudioElement) => audio.currentTime))
    .toBeGreaterThanOrEqual(42);
  await page.locator("audio").evaluate((audio) => audio.dispatchEvent(new Event("error")));
  await expect(retry).toBeVisible();
  await retry.click();
  await expect
    .poll(() => page.locator("audio").evaluate((audio: HTMLAudioElement) => !audio.paused && audio.currentTime >= 42))
    .toBe(true);
});

test("Retry answers a press during which the page behind it finishes loading", async ({ page }) => {
  await mockApplication(page);
  await seedPlayer(page);
  let fail = true;
  await page.route("**/api/media/1/stream?*", (route) =>
    fail
      ? route.fulfill({ status: 503, headers: { "X-Kikoto-Playback-Delivery": "transcoded" } })
      : servePreparedAudio(route, silentWav(180)),
  );
  // The Library toolbar arrives with its page and takes the place the notice stands in.
  let showPage!: () => void;
  const pageHeld = new Promise<void>((resolve) => {
    showPage = resolve;
  });
  await page.route("**/src/pages/LibraryPage.tsx*", async (route) => {
    await pageHeld;
    await route.continue();
  });
  await page.goto("/");
  const retry = page.getByRole("button", { name: "Retry", exact: true });
  await expect(retry).toBeVisible();
  fail = false;
  await retry.hover();
  await page.mouse.down();
  showPage();
  await expect(page.getByText(work.title, { exact: true })).toBeVisible();
  await page.evaluate(
    () => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(resolve)))),
  );
  await page.mouse.up();
  await expect(retry).toHaveCount(0);
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
});

test("replaying the same audio cancels stale failure diagnostics", async ({ page }) => {
  await mockApplication(page);
  await seedPlayer(page);
  const media = silentWav(180);
  let releaseHead!: () => void;
  const headReleased = new Promise<void>((resolve) => {
    releaseHead = resolve;
  });
  let markHeadStarted!: () => void;
  const headStarted = new Promise<void>((resolve) => {
    markHeadStarted = resolve;
  });
  let headAborted = false;
  page.on("requestfailed", (request) => {
    if (request.method() === "HEAD" && new URL(request.url()).pathname === "/api/media/1/stream") {
      headAborted = true;
    }
  });
  await page.route("**/api/media/1/stream?*", async (route) => {
    if (route.request().method() === "HEAD") {
      markHeadStarted();
      await headReleased;
    }
    await servePreparedAudio(route, media);
  });
  try {
    await page.goto("/");
    await page.getByText("Test track.wav", { exact: true }).click();
    await page.getByRole("button", { name: "Play", exact: true }).click();
    await expect(page.locator("audio")).toHaveJSProperty("paused", false);
    await page.locator("audio").evaluate((audio) => audio.dispatchEvent(new Event("error")));
    await headStarted;
    await page.getByRole("button", { name: "Play", exact: true }).click();
    await expect(page.locator("audio")).toHaveJSProperty("paused", false);
    releaseHead();
    await expect.poll(() => headAborted).toBe(true);
    await expect(page.getByRole("button", { name: "Pause", exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Retry", exact: true })).toHaveCount(0);
    await expect(page.getByText(/could not play as it is/)).toHaveCount(0);
  } finally {
    releaseHead();
  }
});

test("source switching and fallback stay off until the listener enables them", async ({ page }) => {
  await mockApplication(page, undefined, true);
  await seedPlayer(page, {
    ...persistedTrack,
    locations: [
      ...persistedTrack.locations,
      {
        locationId: 2,
        locationType: "remote_stream",
        streamUrl: "/api/media/2/stream",
        sourceId: 2,
        sourceName: "Remote",
        availability: "remote",
      },
    ],
  });
  await page.goto("/");

  // The file fails in automatic mode and plays converted; the conversion fails too.
  await expect(page.getByText("Test track.wav could not play as it is and now plays converted.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Retry", exact: true })).toBeVisible();
  await expect(page.getByText("Playback source failed. Switched to Remote.")).toHaveCount(0);
  await page.getByText("Test track.wav", { exact: true }).click();
  await expect(page.getByTitle("Playback source", { exact: true })).not.toHaveText("Remote");
  await expect(page.getByRole("button", { name: "Choose playback source" })).toHaveCount(0);
});

test("failed automatic playback turns to compatibility before source fallback and the sleep timer survives a reload", async ({
  page,
}) => {
  const mediaRequests: string[] = [];
  page.on("request", (request) => {
    const url = new URL(request.url());
    if (url.pathname.startsWith("/api/media/1/")) mediaRequests.push(request.url());
  });
  await mockApplication(page, undefined, true);
  await seedPlaybackSourcePreferences(page, { sourceSwitching: true, sourceFallback: true });
  await seedPlayer(page, {
    ...persistedTrack,
    locations: [
      ...persistedTrack.locations,
      {
        locationId: 2,
        locationType: "remote_stream",
        streamUrl: "/api/media/2/stream",
        sourceId: 2,
        sourceName: "Remote",
        availability: "remote",
      },
    ],
  });
  await page.goto("/");

  await expect(page.getByText("Test track.wav could not play as it is and now plays converted.")).toBeVisible();
  await expect
    .poll(() => mediaRequests.some((requestURL) => new URL(requestURL).pathname === "/api/media/1/stream"))
    .toBe(true);
  await expect
    .poll(() => mediaRequests.some((requestURL) => new URL(requestURL).pathname === "/api/media/1/hls/index.m3u8"))
    .toBe(true);
  await expect(page.getByText("Playback source failed. Switched to Remote.")).toBeVisible();
  await page.getByText("Test track.wav", { exact: true }).click();
  await expect(page.getByRole("button", { name: "Choose playback source" })).toContainText("Remote");
  await page.getByRole("button", { name: "Sleep timer" }).click();
  await expect(page.getByRole("button", { name: "30 min" })).toBeVisible();
  await expect(page.getByRole("button", { name: "60 min" })).toBeVisible();
  await expect(page.getByRole("switch", { name: "Finish current track" })).toHaveAttribute("data-state", "unchecked");
  const sleepPopover = page.getByRole("dialog", { name: "Sleep timer", exact: true });
  expect((await sleepPopover.boundingBox())!.width).toBeLessThanOrEqual(230);
  const rewindMinutes = page.getByRole("spinbutton", { name: "Minutes to rewind when the sleep timer stops playback" });
  await expect(rewindMinutes).toHaveValue("0");
  await expect(rewindMinutes).toHaveAccessibleDescription("Off");
  await rewindMinutes.fill("10");
  await expect(rewindMinutes).toHaveAccessibleDescription("Rewinds 10 min in the current track");
  await expect.poll(async () => (await readScopedPlayerState(page, "kikoto:player-sleep-rewind:v1"))?.minutes).toBe(10);
  await page.getByRole("button", { name: "Custom" }).click();
  const customMinutes = page.getByRole("spinbutton", { name: "Custom sleep minutes" });
  await expect(customMinutes).toBeVisible();
  await customMinutes.fill("75");
  await page.getByRole("button", { name: "Set", exact: true }).click();
  await expect
    .poll(() =>
      page.evaluate(() => {
        const key = `kikoto:player-queue:v2:${encodeURIComponent(window.location.origin)}:anonymous`;
        const timer = JSON.parse(localStorage.getItem(key) ?? "null")?.sleepTimer;
        return timer ? Math.round((timer.deadline - Date.now()) / 60_000) : 0;
      }),
    )
    .toBe(75);

  await page.getByRole("button", { name: "Sleep timer" }).click();
  await page.getByRole("button", { name: "Open work detail" }).click();
  await expect(page.getByRole("button", { name: "30 min" })).toBeHidden();

  await page.getByRole("button", { name: "Sleep timer" }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("button", { name: "30 min" })).toBeHidden();
  await page.getByRole("button", { name: "Sleep timer" }).click();
  await page.getByRole("switch", { name: "Finish current track" }).check();
  await page.getByRole("button", { name: "30 min" }).click();
  await expect
    .poll(async () => (await readScopedPlayerState(page, playerQueueStorageBaseKey))?.sleepTimer?.mode)
    .toBe("deadline");
  await expect
    .poll(async () => (await readScopedPlayerState(page, playerQueueStorageBaseKey))?.sleepTimer?.finishCurrentTrack)
    .toBe(true);

  const restoredPage = await page.context().newPage();
  await mockApplication(restoredPage);
  persistedPlayerTracks.set(restoredPage, [persistedTrack]);
  await restoredPage.goto("/");
  await expect
    .poll(
      async () =>
        (await readScopedPlayerState(restoredPage, playerQueueStorageBaseKey))?.sleepTimer?.deadline > Date.now(),
    )
    .toBe(true);
  await restoredPage.close();
});

test("player restores only the current server and authenticated owner's queue", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true });
  await page.addInitScript(
    ({ track, baseKey }) => {
      const state = JSON.stringify({
        version: 1,
        queue: [track],
        currentIndex: 0,
        mode: "order",
        playbackRate: 1,
        sleepTimer: null,
      });
      const local = encodeURIComponent(window.location.origin);
      localStorage.setItem(baseKey + ":" + local + ":anonymous", state);
      localStorage.setItem(baseKey + ":" + local + ":user-2", state);
      localStorage.setItem(baseKey + ":" + encodeURIComponent("https://other.example.invalid") + ":user-1", state);
    },
    { track: persistedTrack, baseKey: playerQueueStorageBaseKey },
  );
  await page.goto("/");
  await expect(page.getByRole("button", { name: "Account menu", exact: true })).toBeVisible();
  await expect(page.getByText("Test track.wav", { exact: true })).toHaveCount(0);
  await seedPlayer(page, persistedTrack, 1);
  await page.reload();
  await expect(page.getByText("Test track.wav", { exact: true })).toBeVisible();
});

test("a restored queue resumes its cursor without overwriting it before the listener plays", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true });
  const cursorTrack = {
    ...queuedTrackFixture(0, "Test track.wav"),
    progress: { positionSeconds: 42, durationSeconds: 180, completed: false, lastPlayedAt: "2026-01-01 00:00:00" },
  };
  await seedPlayerQueue(page, [cursorTrack, queuedTrackFixture(1, "Second queued track.wav")], 1);
  const media = silentWav(180);
  await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) => serveSeekableAudio(route, media));
  const saves: { mediaItemId: number; positionSeconds: number }[] = [];
  await page.route("**/api/playback-reports", async (route) => {
    const report = route.request().postDataJSON() as PlaybackReport;
    for (const body of report.progress)
      saves.push({ mediaItemId: body.mediaItemId, positionSeconds: body.positionSeconds });
    await route.fulfill({
      json: playbackReportResultFixture(report),
    });
  });
  await page.goto("/");

  const audio = page.locator("audio");
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => Math.round(element.currentTime))).toBe(42);
  expect(await audio.evaluate((element: HTMLAudioElement) => element.paused)).toBe(true);

  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "hidden" });
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("pagehide"));
    delete (document as { visibilityState?: DocumentVisibilityState }).visibilityState;
  });
  await page.getByText("Test track.wav", { exact: true }).click();
  await page.getByRole("button", { name: "Next", exact: true }).click();

  await expect.poll(() => saves.some((save) => save.mediaItemId === 2)).toBe(true);
  expect(saves.filter((save) => save.mediaItemId === 1)).toEqual([]);
});

/** The queue the server builds for a saved cursor on this track. */
function resumeQueueFixture(track: ReturnType<typeof queuedTrackFixture>, positionSeconds: number): WorkResumeQueue {
  const { queueItemId: _queueItemId, ...savedTrack } = track;
  return {
    mediaWorkId: 1,
    startIndex: 0,
    positionSeconds,
    work: {
      id: 1,
      primaryCode: "RJ00000000",
      title: work.title,
      coverUrl: "",
      circle: work.circle,
      voiceActors: [],
    },
    tracks: [
      {
        ...savedTrack,
        kind: "audio",
        durationSeconds: 180,
        lyricsChoices: [],
        preferredLyricsMediaItemId: null,
        lyricsOffsetMs: 0,
        lyricsPreferencePersistable: true,
      },
    ],
  };
}

test("a work detail pauses and resumes the playing work in place, also after a reload", async ({ page }) => {
  const mediaItems = [1, 2].map((id) => mediaFixture(id, `0${id}.wav`, `RJ00000000/0${id}.wav`, "audio"));
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  const media = silentWav(180);
  await page.route(/\/api\/media\/[12]\/stream(?:\?.*)?$/, (route) => serveSeekableAudio(route, media));
  // The server keeps an older position than the player's, as it does between two reports.
  let saved = false;
  await page.route("**/api/works/1/playback-cursor", (route) =>
    route.fulfill({ json: { cursor: saved ? savedCursorFixture(1) : null } satisfies WorkPlaybackCursorResponse }),
  );
  let resumeRequests = 0;
  await page.route("**/api/works/1/resume-queue", (route) => {
    resumeRequests += 1;
    return route.fulfill({ json: { resume: null } });
  });
  let releaseQueue = () => {};
  const queueHeld = new Promise<void>((resolve) => (releaseQueue = resolve));
  let holdQueue = false;
  await page.route("**/api/playback/queue/resolve", async (route) => {
    if (holdQueue) await queueHeld;
    await route.fallback();
  });
  const audio = page.locator("audio");
  const position = () => audio.evaluate((element: HTMLAudioElement) => element.currentTime);
  const queuedIds = async () =>
    (await readScopedPlayerState(page, playerQueueStorageBaseKey, 1)).queue.map(
      (track: { queueItemId: string }) => track.queueItemId,
    );
  const hero = page.getByTestId("hero-actions");
  const pause = hero.getByRole("button", { name: "Pause this work", exact: true });
  const resume = hero.getByRole("button", { name: "Resume this work", exact: true });
  const play = hero.getByRole("button", { name: "Play this work", exact: true });

  await page.goto("/RJ00000000");
  const width = (await play.boundingBox())!.width;
  await play.click();
  await expect.poll(position).toBeGreaterThan(0);
  expect((await pause.boundingBox())!.width).toBe(width);
  saved = true;
  await audio.evaluate((element: HTMLAudioElement) => (element.currentTime = 12.7));
  await pause.click();
  await expect(audio).toHaveJSProperty("paused", true);
  expect((await resume.boundingBox())!.width).toBe(width);

  const queued = await queuedIds();
  expect(queued).toHaveLength(2);
  const pausedAt = await position();
  expect(pausedAt).toBeGreaterThanOrEqual(12.7);
  await resume.click();
  await expect(audio).toHaveJSProperty("paused", false);
  await expect.poll(position).toBeGreaterThan(pausedAt);
  expect(await queuedIds()).toEqual(queued);

  // A reload restores the queue first and its position with the server's answer.
  mediaItems[0].progress = { positionSeconds: 42, durationSeconds: 180, completed: false, lastPlayedAt: null };
  holdQueue = true;
  await page.reload();
  await expect(play).toHaveAttribute("aria-busy", "true");
  await expect(play).toBeDisabled();
  releaseQueue();
  await resume.click();
  await expect(audio).toHaveJSProperty("paused", false);
  await expect(pause).toBeVisible();
  await expect.poll(position).toBeGreaterThan(42);
  expect(await queuedIds()).toEqual(queued);
  expect(resumeRequests).toBe(0);
});

test("a work detail resumes its saved playback over another work that plays", async ({ page }) => {
  await mockApplication(page, undefined, false, 2, 0, [], undefined, { authenticated: true });
  const other = { ...queuedTrackFixture(1, "Other work.wav"), workId: 2, workCode: "RJ00000001" };
  await seedPlayerQueue(page, [other], 1);
  const media = silentWav(180);
  await page.route(/\/api\/media\/[12]\/stream(?:\?.*)?$/, (route) => serveSeekableAudio(route, media));
  await page.route("**/api/works/1/playback-cursor", (route) =>
    route.fulfill({ json: { cursor: savedCursorFixture(30) } satisfies WorkPlaybackCursorResponse }),
  );
  await page.route("**/api/works/1/resume-queue", (route) =>
    route.fulfill({ json: { resume: resumeQueueFixture(queuedTrackFixture(0, "Saved track.wav"), 30) } }),
  );
  await page.goto("/RJ00000000");
  const audio = page.locator("audio");
  await expect(page.getByText("Other work.wav", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Play", exact: true }).click();
  await expect(audio).toHaveJSProperty("paused", false);

  const hero = page.getByTestId("hero-actions");
  await hero.getByRole("button", { name: "Resume saved playback", exact: true }).click();
  await expect(page.getByText("Saved track.wav", { exact: true })).toBeVisible();
  await expect(hero.getByRole("button", { name: "Pause this work", exact: true })).toBeVisible();
  await expect
    .poll(() => audio.evaluate((element: HTMLAudioElement) => element.currentTime))
    .toBeGreaterThanOrEqual(30);
});

test("a work detail resumes the track another device moved to instead of restarting the restored one", async ({
  page,
}) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true });
  await seedPlayerQueue(page, [queuedTrackFixture(0, "Restored track.wav")], 1);
  const media = silentWav(180);
  await page.route(/\/api\/media\/[12]\/stream(?:\?.*)?$/, (route) => serveSeekableAudio(route, media));
  await page.route("**/api/works/1/playback-cursor", (route) =>
    route.fulfill({
      json: {
        cursor: { ...savedCursorFixture(30), mediaItemId: 2, locationId: 2, title: "Saved track.wav" },
      } satisfies WorkPlaybackCursorResponse,
    }),
  );
  await page.route("**/api/works/1/resume-queue", (route) =>
    route.fulfill({ json: { resume: resumeQueueFixture(queuedTrackFixture(1, "Saved track.wav"), 30) } }),
  );
  await page.goto("/RJ00000000");
  await expect(page.getByText("Restored track.wav", { exact: true })).toBeVisible();

  const hero = page.getByTestId("hero-actions");
  await hero.getByRole("button", { name: "Resume saved playback", exact: true }).click();
  await expect(page.getByText("Saved track.wav", { exact: true })).toBeVisible();
  await expect(hero.getByRole("button", { name: "Pause this work", exact: true })).toBeVisible();
  await expect
    .poll(() => page.locator("audio").evaluate((element: HTMLAudioElement) => element.currentTime))
    .toBeGreaterThanOrEqual(30);
});

test("a work detail offers Play again once the work has played to its end", async ({ page }) => {
  const mediaItems = [mediaFixture(1, "track.wav", "RJ00000000/track.wav", "audio")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  const media = silentWav(1);
  await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) => serveSeekableAudio(route, media));
  await page.goto("/RJ00000000");
  const play = page.getByTestId("hero-actions").getByRole("button", { name: "Play this work", exact: true });
  await play.click();
  await expect(page.locator("audio")).toHaveJSProperty("ended", true);
  await expect(play).toBeEnabled();
});

test("@desktop queue rows reorder by dragging the handle or with the arrow keys", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayerQueue(page, [
    queuedTrackFixture(0, "Test track.wav"),
    queuedTrackFixture(1, "Second queued track.wav"),
    queuedTrackFixture(2, "Third queued track.wav"),
  ]);
  const queuedIds = async () =>
    ((await readScopedPlayerState(page, playerQueueStorageBaseKey))?.queue ?? []).map(
      (track: { queueItemId: string }) => track.queueItemId,
    );
  await page.goto("/");

  await page.getByRole("button", { name: "Playback queue" }).click();
  const queue = page.getByRole("list", { name: "Playback queue" });
  const rows = queue.getByRole("listitem");
  await expect(rows).toHaveCount(3);
  const handle = queue.getByRole("button", { name: "Reorder Test track.wav" });
  // Hovering waits for the panel to finish sliding in, so the drag starts on the handle.
  await handle.hover();
  const [handleBox, rowBox] = await Promise.all([handle.boundingBox(), rows.first().boundingBox()]);
  expect(handleBox).not.toBeNull();
  expect(rowBox).not.toBeNull();
  const startX = handleBox!.x + handleBox!.width / 2;
  const startY = handleBox!.y + handleBox!.height / 2;
  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX, startY + rowBox!.height, { steps: 8 });
  await page.mouse.up();

  await expect(rows.nth(1)).toContainText("Test track.wav");
  await expect.poll(queuedIds).toEqual(["e2e-track-2", "e2e-track-1", "e2e-track-3"]);
  await expect.poll(async () => (await readScopedPlayerState(page, playerQueueStorageBaseKey))?.currentIndex).toBe(1);

  const thirdHandle = queue.getByRole("button", { name: "Reorder Third queued track.wav" });
  await thirdHandle.focus();
  await page.keyboard.press("ArrowUp");
  await expect.poll(queuedIds).toEqual(["e2e-track-2", "e2e-track-3", "e2e-track-1"]);
  await expect(thirdHandle).toBeFocused();
  await expect(page.getByRole("button", { name: "Pause", exact: true })).toHaveCount(0);
});

test("@desktop clearing the queue takes a second press and then removes the player", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await mockApplication(page);
  await seedPlayerQueue(page, [
    queuedTrackFixture(0, "Test track.wav"),
    queuedTrackFixture(1, "Second queued track.wav"),
  ]);
  await page.goto("/");

  const player = page.getByRole("region", { name: "Now playing" });
  const clear = player.getByRole("button", { name: "Clear queue", exact: true });
  const confirm = player.getByRole("button", { name: "Clear queue?", exact: true });
  await clear.click();
  await expect(confirm).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(confirm).toHaveCount(0);

  await clear.click();
  await player.getByText("Test track.wav", { exact: true }).first().click();
  await expect(confirm).toHaveCount(0);

  await page.getByRole("button", { name: "Playback queue" }).click();
  const queue = page.getByRole("list", { name: "Playback queue" });
  await player.getByRole("button", { name: "Clear", exact: true }).click();
  await expect(queue.getByRole("listitem")).toHaveCount(2);
  await confirm.click();

  await expect(player).toHaveCount(0);
  await expect.poll(async () => (await readScopedPlayerState(page, playerQueueStorageBaseKey))?.queue).toEqual([]);
});

test("the next queued track is preloaded while the current track plays", async ({ page }) => {
  await mockApplication(page);
  await seedPlayerQueue(page, [
    queuedTrackFixture(0, "Test track.wav"),
    queuedTrackFixture(1, "Second queued track.wav"),
  ]);
  await page.route(/\/api\/media\/1\/stream(?:\?.*)?$/, (route) =>
    route.fulfill({ status: 200, contentType: "audio/wav", body: silentWav(30) }),
  );
  const nextTrackRequests: string[] = [];
  page.on("request", (request) => {
    if (new URL(request.url()).pathname === "/api/media/2/stream") nextTrackRequests.push(request.url());
  });
  await page.goto("/");

  const audio = page.locator("audio");
  await expect.poll(() => audio.evaluate((element: HTMLAudioElement) => element.duration)).toBeGreaterThan(29);
  expect(nextTrackRequests).toHaveLength(0);

  await page.getByRole("button", { name: "Play", exact: true }).click();
  await expect.poll(() => nextTrackRequests.length).toBeGreaterThan(0);
  expect(new URL(nextTrackRequests[0]).searchParams.get("profile")).toBe("audio");
  await expect(page.getByText("Test track.wav", { exact: true })).toBeVisible();
  expect(await audio.evaluate((element: HTMLAudioElement) => new URL(element.src).pathname)).toBe(
    "/api/media/1/stream",
  );
});
