import { expect, test } from "@playwright/test";
import {
  work,
  playerQueueStorageBaseKey,
  mockApplication,
  persistedTrack,
  readScopedPlayerState,
  mediaFixture,
  seedPlayer,
  silentWav,
  withLyricsChoices,
} from "./fixtures/player-library";
import type {
  DLTreeWorkListings,
  LocalMediaRefreshResult,
  MaintenanceWorkPage,
  Work,
  WorkTranslation,
} from "../../src/lib/api";
import type { PlaybackReport } from "../../src/lib/playbackReportApi";
import {
  mediaItemFixture,
  mediaLocationFixture,
  rolePermissions,
  workDetailFixture,
  workFixture,
  workTranslationFixture,
  workflowRunDetailFixture,
  workflowRunFixture,
} from "./fixtures/api";
import { playbackReportResultFixture } from "./fixtures/playback-reports";
import {
  closeDetailSources,
  openDetailSources,
  openDirectoryEditions,
  openWorkMetadataEditor,
  showWorkDetailTab,
} from "./fixtures/work-detail";
import { showFullWorkCards } from "./fixtures/library-view";

test("selected metadata title and introduction follow playback without changing directory edition", async ({
  page,
}) => {
  const introductionRequests: string[] = [];
  await page.route("https://media.example.invalid/**", (route) => {
    introductionRequests.push(route.request().url());
    return route.abort();
  });
  await mockApplication(
    page,
    undefined,
    false,
    1,
    0,
    [mediaFixture(1, "track.mp3", "RJ00000000/track.mp3", "audio")],
    undefined,
    {
      authenticated: true,
      detailMetadataPresentation: {
        defaultVariantKey: "chinese",
        variants: [
          {
            key: "original",
            language: "ja-jp",
            title: "Example original",
            description: "Example Japanese introduction",
            tags: [],
            origin: true,
          },
          {
            key: "chinese",
            language: "zh-cn",
            title: "Example Chinese",
            description:
              'Example Chinese introduction: 1 < 2 & A > B\nLiteral &amp; and <script>unsafe()</script><img src="https://media.example.invalid/intro-image.png"><iframe src="https://media.example.invalid/frame"></iframe>',
            tags: [],
            origin: false,
          },
        ],
      },
    },
  );
  await page.goto("/RJ00000000");
  await expect(page.getByRole("heading", { name: "Example Chinese", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Info", exact: true }).click();
  const introduction = page.getByRole("region", { name: "Description", exact: true });
  await expect(introduction).toContainText("Example Chinese introduction");
  await expect(introduction).toContainText("1 < 2 & A > B");
  await expect(introduction).toContainText("Literal &amp; and <script>unsafe()</script>");
  await expect(introduction.getByRole("img")).toHaveCount(0);
  expect(introductionRequests).toEqual([]);
  await page.getByRole("button", { name: "Metadata language", exact: true }).click();
  await page.getByRole("menuitemradio", { name: "Original · Japanese", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Example original", exact: true })).toBeVisible();
  await expect(introduction).toContainText("Example Japanese introduction");
  await page.getByRole("button", { name: "Directory", exact: true }).click();
  await page.getByTestId("directory-file-row").filter({ hasText: "track.mp3" }).click();
  await expect
    .poll(async () => (await readScopedPlayerState(page, playerQueueStorageBaseKey, 1))?.queue?.[0]?.workTitle)
    .toBe("Example original");
});

test("title editor current marker follows the selected metadata language", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: ["library:read", "library:write", "playback:use"],
    detailMetadataPresentation: {
      defaultVariantKey: "chinese",
      variants: [
        { key: "original", language: "ja-jp", title: "Example original", tags: [], origin: true },
        { key: "chinese", language: "zh-cn", title: "Example Chinese", tags: [], origin: false },
      ],
    },
  });
  await page.route("**/api/works/1/cover-candidates", (route) => route.fulfill({ json: { candidates: [] } }));
  await page.goto("/RJ00000000");
  await page.getByRole("button", { name: "Metadata language", exact: true }).click();
  await page.getByRole("menuitemradio", { name: "Original · Japanese", exact: true }).click();
  await openWorkMetadataEditor(page);
  const dialog = page.getByRole("dialog", { name: "Edit metadata", exact: true });
  const japanese = dialog.getByRole("group", { name: "Japanese", exact: true });
  await expect(japanese.getByText("origin", { exact: true })).toBeVisible();
  await expect(japanese.getByText("current", { exact: true })).toBeVisible();
  await expect(
    dialog.getByRole("group", { name: "Simplified Chinese", exact: true }).getByText("current", { exact: true }),
  ).toHaveCount(0);
});

test("a purchase bonus links to its parent work", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    detailPurchaseBonus: {
      status: "linked",
      parentCode: "RJ00000001",
      origin: "detected",
      parentWork: { id: 2, code: "RJ00000001", title: "Example Work 1" },
      updatedAt: "",
    },
  });
  await page.goto("/RJ00000000");
  const parent = page.getByRole("group", { name: "Bonus for", exact: true });
  await parent.getByRole("button", { name: "Example Work 1", exact: true }).click();
  await expect(page).toHaveURL(/\/RJ00000001$/);
});

test("unknown routes and missing work codes render not found states", async ({ page }) => {
  await mockApplication(page);
  await page.goto("/missing-route");
  await expect(page.getByRole("heading", { name: "Page not found" })).toBeVisible();

  // A path under a known page is not found too, and the not-found state is the page's only content.
  await page.goto("/system/missing-tab");
  await expect(page.getByRole("main").getByRole("heading", { level: 2 })).toHaveText(["Page not found"]);

  await page.goto("/RJ00000054");
  await expect(page.getByRole("heading", { name: "Work not found" })).toBeVisible();
  await expect(page.getByText("Loading RJ00000054...")).toHaveCount(0);
});

test("a work address that fails to load ends in a retry or not-found state, never in endless loading", async ({
  page,
}) => {
  await mockApplication(page);
  let summaryStatus = 500;
  await page.route("**/api/works/RJ00000000?*", async (route) => {
    if (summaryStatus === 200) return route.fallback();
    await route.fulfill({
      status: summaryStatus,
      json:
        summaryStatus === 400
          ? { error: "invalid work id", code: "invalid_request", retryable: false }
          : { error: "internal server error", code: "internal_error", retryable: false },
    });
  });

  await page.goto("/RJ00000000");
  await expect(page.getByRole("heading", { name: "RJ00000000 could not be loaded." })).toBeVisible();
  await expect(page.getByText("Loading RJ00000000...")).toHaveCount(0);

  summaryStatus = 200;
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(page.getByRole("button", { name: "Mark: Unmarked" })).toBeVisible();

  // An address the server rejects cannot name a work: it is a miss, not a wait.
  summaryStatus = 400;
  await page.reload();
  await expect(page.getByRole("heading", { name: "Work not found" })).toBeVisible();
  await expect(page.getByText("Loading RJ00000000...")).toHaveCount(0);
});

test("detail quick marks preserve the cached directory tree", async ({ page }) => {
  let mediaRequests = 0;
  const mediaItems = [mediaFixture(1, "track.mp3", "RJ00000000/track.mp3", "audio")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, {
    authenticated: true,
    onMediaRequest: () => {
      mediaRequests += 1;
    },
  });
  await page.goto("/");

  await page.getByText("Tagged mobile work", { exact: true }).click();
  await expect(page.getByText("track.mp3", { exact: true })).toBeVisible();
  await expect.poll(() => mediaRequests).toBe(1);
  await page.getByRole("button", { name: "Mark: Unmarked" }).click();
  await page.getByRole("button", { name: "Want", exact: true }).click();
  await expect(page.getByRole("button", { name: "Mark: Want" })).toBeVisible();
  await expect(page.getByText("track.mp3", { exact: true })).toBeVisible();
  expect(mediaRequests).toBe(1);

  await page.getByRole("main").getByRole("button", { name: "Library", exact: true }).click();
  await page.getByText("Tagged mobile work", { exact: true }).click();
  await expect(page.getByText("track.mp3", { exact: true })).toBeVisible();
  expect(mediaRequests).toBe(1);
});

test("detail rating button shows the rating and its popover rates or clears it", async ({ page }) => {
  const ratings: unknown[] = [];
  page.on("request", (request) => {
    if (request.method() === "PATCH" && new URL(request.url()).pathname === "/api/works/1/user-state") {
      ratings.push((request.postDataJSON() as { userRating?: unknown }).userRating);
    }
  });
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();

  await page.getByRole("button", { name: "Rate this work" }).click();
  await page.getByRole("group", { name: "Your rating" }).getByRole("button", { name: "Rate 4 stars" }).click();
  const rated = page.getByRole("button", { name: "Your rating: 4 of 5" });
  await expect(rated).toHaveText("4");
  await expect(page.getByRole("group", { name: "Your rating" })).toBeHidden();
  const stats = page.getByTestId("dlsite-info").filter({ visible: true });
  await expect(stats.getByLabel("Your rating: 4 of 5")).toHaveText("4");

  await rated.click();
  await expect(page.getByRole("button", { name: "Rate 4 stars" })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Clear your rating" }).click();
  await expect(page.getByRole("button", { name: "Rate this work" })).toBeVisible();
  expect(ratings).toEqual([4, null]);
  await expect(stats.getByLabel(/Your rating: \d of 5/)).toHaveCount(0);
});

test("a library card rates its work and follows a rating set in work detail", async ({ page }) => {
  const ratings: unknown[] = [];
  page.on("request", (request) => {
    if (request.method() === "PATCH" && new URL(request.url()).pathname === "/api/works/1/user-state") {
      ratings.push((request.postDataJSON() as { userRating?: unknown }).userRating);
    }
  });
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true });
  await showFullWorkCards(page);
  await page.goto("/");
  const card = page.getByTestId("work-card").filter({ hasText: "Tagged mobile work" });

  await card.getByRole("button", { name: "Rate this work" }).click();
  await page.getByRole("group", { name: "Your rating" }).getByRole("button", { name: "Rate 2 stars" }).click();
  await expect(card.getByRole("button", { name: "Your rating: 2 of 5" })).toHaveText("2");

  await page.getByText("Tagged mobile work", { exact: true }).click();
  await page.getByRole("button", { name: "Rate this work" }).click();
  await page.getByRole("group", { name: "Your rating" }).getByRole("button", { name: "Rate 5 stars" }).click();
  await expect(page.getByRole("button", { name: "Your rating: 5 of 5" })).toBeVisible();
  await page.getByRole("main").getByRole("button", { name: "Library", exact: true }).click();
  await expect(card.getByRole("button", { name: "Your rating: 5 of 5" })).toHaveText("5");
  expect(ratings).toEqual([2, 5]);
});

test("a phone names the shown source in the detail tab row and lists its sources in a menu", async ({ page }) => {
  const mediaItems = [
    mediaItemFixture({
      id: 1,
      title: "track.mp3",
      locations: [mediaLocationFixture({ id: 1, fileSourceName: "Main local library", path: "RJ00000000/track.mp3" })],
    }),
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();

  // The Directory has no source row of its own; the tab row names the source.
  const directory = page.getByTestId("directory-panel");
  await expect(directory.getByText("track.mp3", { exact: true })).toBeVisible();
  await expect(directory.getByRole("button", { name: /^(Local|Tracked)/ })).toHaveCount(0);
  await page.getByRole("button", { name: "Info", exact: true }).click();
  const sourceButton = page.getByRole("button", { name: "Directory source: Local", exact: true });
  await expect(sourceButton).toBeVisible();

  // From Info, the source opens the Directory with its source menu, which
  // lists the sources by name without visibility choices and leaves out the
  // Tracked placeholder that has nothing to browse.
  const sources = await openDetailSources(page);
  await expect(directory).toBeVisible();
  await expect(sources.getByRole("radio")).toHaveCount(1);
  await expect(sources.locator('button[title="Local: Local files available"]')).toHaveAttribute("aria-checked", "true");
  await expect(sources.getByText("Main local library")).toHaveCount(0);
  await expect(sources.getByRole("radiogroup", { name: "Local visibility" })).toHaveCount(0);
  await closeDetailSources(page);
});

test("@desktop a lone local source is named in the directory header until the viewer always shows its tab", async ({
  page,
}) => {
  const mediaItems = [
    mediaItemFixture({
      id: 1,
      title: "track.mp3",
      locations: [mediaLocationFixture({ id: 1, fileSourceName: "Main local library", path: "RJ00000000/track.mp3" })],
    }),
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();

  const directory = page.getByTestId("directory-panel");
  await expect(directory.getByText("track.mp3", { exact: true })).toBeVisible();
  await expect(directory.getByTitle("Local: Local files available")).toHaveText("Local · Main local library");
  await expect(directory.getByRole("button", { name: /^(Local|Tracked)/ })).toHaveCount(0);

  // The viewer can always show the lone tab, or show the hidden Tracked placeholder.
  await page.getByRole("button", { name: "Source tab visibility", exact: true }).click();
  await page.getByRole("radiogroup", { name: "Local visibility" }).getByRole("radio", { name: "Always show" }).click();
  await expect(directory.locator('button[title="Local: Local files available"]')).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await page
    .getByRole("radiogroup", { name: "Tracked visibility" })
    .getByRole("radio", { name: "Always show" })
    .click();
  await expect(directory.locator('button[title="Tracked: No tracked source linked"]')).toBeVisible();
  await page.reload();
  await expect(directory.locator('button[title="Tracked: No tracked source linked"]')).toBeVisible();
});

test("work detail reserves a structured directory skeleton until media is ready", async ({ page }) => {
  const mediaItems = [mediaFixture(1, "track.mp3", "RJ00000000/track.mp3", "audio")];
  let releaseMedia: () => void = () => undefined;
  const mediaGate = new Promise<void>((resolve) => {
    releaseMedia = resolve;
  });
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, {
    authenticated: true,
    beforeMediaResponse: () => mediaGate,
  });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();

  const skeleton = page.getByTestId("directory-skeleton");
  await expect(skeleton).toBeVisible();
  const skeletonBox = await skeleton.boundingBox();
  expect(skeletonBox).not.toBeNull();
  expect(skeletonBox!.height).toBeGreaterThanOrEqual(352);

  releaseMedia();
  await expect(page.getByText("track.mp3", { exact: true })).toBeVisible();
  await expect(skeleton).toBeHidden();
});

test("directory database contention preserves loaded work details", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true, mediaBusy: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();

  await expect(page.getByRole("button", { name: "Mark: Unmarked" })).toBeVisible();
  await expect(page.getByTestId("directory-load-error")).toContainText("The database is busy");
  await expect(page.getByTestId("directory-skeleton")).toBeHidden();
});

test("directory rows wrap long unbroken file names without horizontal overflow", async ({ page }) => {
  const longTitle = `${"very-long-track-name-".repeat(10)}.mp3`;
  const imageTitle = "cover-image-with-a-complete-name.jpg";
  const mediaItems = [
    mediaFixture(1, longTitle, `RJ00000000/${longTitle}`, "audio"),
    mediaItemFixture({
      id: 2,
      kind: "image",
      title: imageTitle,
      sizeBytes: 2048,
      locations: [
        mediaLocationFixture({
          id: 2,
          path: `RJ00000000/${imageTitle}`,
          downloadUrl: "/api/media/2/download",
          sizeBytes: 2048,
        }),
      ],
    }),
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();

  const fileName = page.getByText(longTitle, { exact: true });
  await expect(fileName).toBeVisible();
  expect(
    await fileName.evaluate((element) => ({
      fits: element.scrollWidth <= element.clientWidth + 1,
      whiteSpace: getComputedStyle(element).whiteSpace,
    })),
  ).toEqual({ fits: true, whiteSpace: "normal" });
  const audioRow = page.getByTestId("directory-file-row").filter({ hasText: longTitle });
  const imageRow = page.getByTestId("directory-file-row").filter({ hasText: imageTitle });
  // A phone shows the duration on the size line, leaving the name the row's width.
  const audioDuration = audioRow.getByText("0:10", { exact: true }).locator("visible=true");
  await expect(audioDuration).toBeVisible();
  await expect(imageRow.getByText("2.0 KB", { exact: true })).toBeVisible();
  const [audioTitleBox, audioMetaBox, audioDurationBox] = await Promise.all([
    fileName.boundingBox(),
    // The size follows the duration's separator on the same line.
    audioRow.getByText("12 B").boundingBox(),
    audioDuration.boundingBox(),
  ]);
  expect(audioTitleBox).not.toBeNull();
  expect(audioMetaBox).not.toBeNull();
  expect(audioDurationBox).not.toBeNull();
  expect(audioMetaBox!.y).toBeGreaterThan(audioTitleBox!.y);
  expect(Math.abs(audioDurationBox!.y - audioMetaBox!.y)).toBeLessThan(4);

  // A phone stops a long name at two lines until the viewer asks for full names.
  const cutShort = () => fileName.evaluate((element) => element.scrollHeight > element.clientHeight + 1);
  expect(await cutShort()).toBe(true);
  // Full names sits at the end of the Info and Directory row.
  const fullNames = page.getByRole("button", { name: "Full names", exact: true });
  await fullNames.click();
  await expect(fullNames).toHaveAttribute("aria-pressed", "true");
  expect(await cutShort()).toBe(false);
  await page.reload();
  await expect(fileName).toBeVisible();
  expect(await cutShort()).toBe(false);
});

test("directory folds matched lyrics into the audio row while preserving text preview", async ({ page }) => {
  const lyricsWork = { ...work, primaryCode: "RJ00000000", title: "Lyrics attachment work" };
  const mediaItems = [
    withLyricsChoices(mediaFixture(1, "01.mp3", "library/RJ00000000/Main/01.mp3", "audio"), [
      { lyricsMediaItemId: 9, locationId: 9, reason: "same_stem" },
    ]),
    mediaFixture(9, "01.lrc", "library/RJ00000000/Main/01.lrc", "text"),
    mediaFixture(10, "notes.txt", "library/RJ00000000/Main/notes.txt", "text"),
  ];
  let preferenceRequest: {
    method: "PUT" | "DELETE";
    audioMediaItemId: number;
    lyricsMediaItemId: number | null;
  } | null = null;
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, {
    work: lyricsWork,
    authenticated: true,
    onLyricsPreference: (method, audioMediaItemId, lyricsMediaItemId) => {
      preferenceRequest = { method, audioMediaItemId, lyricsMediaItemId };
    },
  });
  await page.goto("/");
  await page.getByText(lyricsWork.title, { exact: true }).click();

  await expect(page.getByText("01.lrc", { exact: true })).toHaveCount(0);
  await expect(page.getByText("notes.txt", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Show attached lyrics (1)" })).toBeVisible();

  const audioRow = page.getByTestId("directory-file-row").filter({ hasText: "01.mp3" });
  await expect(audioRow.getByRole("button", { name: "Lyrics for 01.mp3" })).toHaveCount(0);
  await audioRow.getByRole("button", { name: "More actions for 01.mp3" }).click();
  await page.getByRole("menuitem", { name: "Lyrics" }).click();
  const lyricsDialog = page.getByRole("dialog", { name: "Lyrics for 01.mp3" });
  await expect(lyricsDialog.getByRole("radio", { name: /Auto.*Matches 01\.lrc/ })).toBeChecked();
  await lyricsDialog.getByRole("radio", { name: /01\.lrc.*Matching file name/ }).click();
  await expect.poll(() => preferenceRequest).toEqual({ method: "PUT", audioMediaItemId: 1, lyricsMediaItemId: 9 });

  await lyricsDialog.getByRole("button", { name: "Preview" }).click();
  const lyricsViewer = page.getByRole("dialog", { name: "01.lrc" });
  // Timed lyrics open as time-stamped lines, with the file text one toggle away.
  await expect(lyricsViewer.getByText("0:05", { exact: true })).toBeVisible();
  await expect(lyricsViewer.getByText("Second line", { exact: true })).toBeVisible();
  await lyricsViewer.getByRole("button", { name: "Raw text" }).click();
  await expect(lyricsViewer.getByText("[00:05.00]Second line", { exact: false })).toBeVisible();
  await lyricsViewer.getByRole("button", { name: "Close", exact: true }).click();

  await audioRow.click();
  await expect
    .poll(async () => {
      const state = await readScopedPlayerState(page, playerQueueStorageBaseKey, 1);
      return state?.queue?.[0]?.preferredLyricsMediaItemId;
    })
    .toBe(9);

  await audioRow.getByRole("button", { name: "More actions for 01.mp3" }).click();
  await page.getByRole("menuitem", { name: "Lyrics" }).click();
  preferenceRequest = null;
  const queuedLyricsDialog = page.getByRole("dialog", { name: "Lyrics for 01.mp3" });
  await queuedLyricsDialog.getByRole("radio", { name: /Auto.*Matches 01\.lrc/ }).click();
  await expect
    .poll(() => preferenceRequest)
    .toEqual({ method: "DELETE", audioMediaItemId: 1, lyricsMediaItemId: null });
  await expect
    .poll(async () => {
      const state = await readScopedPlayerState(page, playerQueueStorageBaseKey, 1);
      return state?.queue?.[0]?.preferredLyricsMediaItemId;
    })
    .toBeNull();
  await queuedLyricsDialog.getByRole("button", { name: "Show in directory" }).click();
  await expect(page.getByText("01.lrc", { exact: true })).toBeVisible();

  await page.setViewportSize({ width: 800, height: 800 });
  await expect(audioRow.getByRole("button", { name: "Lyrics for 01.mp3" })).toHaveCount(0);
  await audioRow.getByRole("button", { name: "More actions for 01.mp3" }).click();
  await expect(page.getByRole("menuitem", { name: "Lyrics" })).toBeVisible();
  await page.keyboard.press("Escape");

  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(audioRow.getByRole("button", { name: "Lyrics for 01.mp3" })).toBeVisible();

  await page.getByText("notes.txt", { exact: true }).click();
  await expect(page.getByText("Synthetic notes", { exact: true })).toBeVisible();
});

const imageFixture = (id: number, title: string, folder = "Images") =>
  mediaItemFixture({
    id,
    kind: "image",
    title,
    sizeBytes: 2048,
    locations: [mediaLocationFixture({ id, path: `RJ00000000/${folder}/${title}`, sizeBytes: 2048 })],
  });

test("image viewer steps through the folder's images and confirms a cover change", async ({ page }) => {
  const mediaItems = [
    mediaFixture(1, "01.mp3", "RJ00000000/Main/01.mp3", "audio"),
    imageFixture(2, "cover.jpg"),
    imageFixture(3, "variant.png"),
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  const coverOverrides: unknown[] = [];
  await page.route("**/api/works/*/cover-override", (route) => {
    coverOverrides.push(route.request().postDataJSON());
    return route.fulfill({ json: {} });
  });
  await page.goto("/RJ00000000");
  await page.getByRole("button", { name: "Show folders" }).click();
  await page
    .getByRole("dialog", { name: "Folders" })
    .getByRole("button", { name: /^Images/ })
    .click();
  await page.getByTestId("directory-file-row").filter({ hasText: "cover.jpg" }).click();

  const viewer = page.getByRole("dialog", { name: "cover.jpg" });
  await expect(viewer.getByText("1 / 2", { exact: true })).toBeVisible();
  await page.keyboard.press("ArrowRight");
  const nextViewer = page.getByRole("dialog", { name: "variant.png" });
  await expect(nextViewer.getByText("2 / 2", { exact: true })).toBeVisible();
  await nextViewer.getByRole("button", { name: "cover.jpg", exact: true }).click();
  const coverViewer = page.getByRole("dialog", { name: "cover.jpg" });

  // Replacing the cover takes a second click, and stepping away withdraws the first.
  await coverViewer.getByRole("button", { name: "Set cover", exact: true }).click();
  await expect(coverViewer.getByRole("button", { name: "Confirm cover", exact: true })).toBeVisible();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowLeft");
  await coverViewer.getByRole("button", { name: "Set cover", exact: true }).click();
  expect(coverOverrides).toEqual([]);
  await coverViewer.getByRole("button", { name: "Confirm cover", exact: true }).click();
  await expect.poll(() => coverOverrides).toEqual([{ locationId: 2 }]);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("@desktop image viewer zooms to any scale with the wheel and returns to fit", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const mediaItems = [mediaFixture(1, "01.mp3", "RJ00000000/Main/01.mp3", "audio"), imageFixture(2, "scan.png")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  const picture = (width: number, height: number) =>
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"><rect width="100%" height="100%" fill="#888"/></svg>`;
  const requested: string[] = [];
  let busyTiles = 1;
  await page.route("**/api/media/2/thumbnail**", (route) => {
    // The tile's first failure asks whether one can come; it can.
    if (route.request().method() === "HEAD") return route.fulfill({ status: 204 });
    const size = new URL(route.request().url()).searchParams.get("size") ?? "";
    requested.push(size);
    if (size === "tile" && busyTiles-- > 0) {
      return route.fulfill({ status: 503, json: { error: { code: "media_thumbnail_busy", retryable: true } } });
    }
    // A preview the server made has a long side of exactly its 2048-pixel box.
    return route.fulfill({
      contentType: "image/svg+xml",
      body: size === "screen" ? picture(2048, 1536) : picture(480, 360),
    });
  });
  await page.route("**/api/media/2/asset**", (route) => {
    requested.push("full");
    return route.fulfill({ contentType: "image/svg+xml", body: picture(2560, 1920) });
  });
  await page.goto("/RJ00000000");
  await page.getByRole("button", { name: "Show folders" }).click();
  await page
    .getByRole("dialog", { name: "Folders" })
    .getByRole("button", { name: /^Images/ })
    .click();
  // A gallery tile the server is still busy making is asked for again.
  await expect.poll(() => requested.filter((size) => size === "tile").length).toBeGreaterThanOrEqual(2);
  await page.getByTestId("directory-file-row").filter({ hasText: "scan.png" }).click();

  // The viewer opens on the screen-sized preview and reports no size until the full image is shown.
  const viewer = page.getByRole("dialog", { name: "scan.png" });
  const image = viewer.getByRole("img", { name: "scan.png" });
  await expect.poll(() => image.evaluate((element) => (element as HTMLImageElement).naturalWidth)).toBe(2048);
  await expect(viewer.getByText(/×/)).toHaveCount(0);
  expect(requested).not.toContain("full");
  // Layout width ignores the dialog's opening zoom transform.
  const layoutWidth = () => image.evaluate((element) => element.clientWidth);
  const fitted = await layoutWidth();
  expect(fitted).toBeLessThan(2048);

  // Each wheel step zooms a little further, past the fitted size but not straight to actual size,
  // and the full image takes the preview's place at the same size.
  const box = (await image.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.wheel(0, -100);
  await expect(viewer.getByRole("button", { name: "Fit to window" })).toBeVisible();
  await expect(viewer.getByText(/2560 × 1920/)).toBeVisible();
  await expect.poll(layoutWidth).toBeGreaterThan(fitted);
  const stepped = await layoutWidth();
  // One step is about a fifth larger; the larger full image did not make it jump.
  expect(stepped).toBeLessThan(fitted * 1.4);
  await page.mouse.wheel(0, -100);
  await expect.poll(layoutWidth).toBeGreaterThan(stepped);

  await page.keyboard.press("0");
  await expect(viewer.getByRole("button", { name: "Actual size" })).toBeVisible();
  await expect.poll(layoutWidth).toBe(fitted);
});

test("@desktop a gallery tile the server can never make is not asked for again", async ({ page }) => {
  await page.clock.install();
  const mediaItems = [mediaFixture(1, "01.mp3", "RJ00000000/Main/01.mp3", "audio"), imageFixture(2, "page.png")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  const requests: string[] = [];
  // The file named as an image is not one, so no thumbnail of it will ever come.
  await page.route("**/api/media/2/thumbnail**", (route) => {
    requests.push(route.request().method());
    return route.fulfill({ status: 404, json: { error: { code: "media_thumbnail_unavailable", retryable: false } } });
  });
  await page.goto("/RJ00000000");
  await page.getByRole("button", { name: "Show folders" }).click();
  await page
    .getByRole("dialog", { name: "Folders" })
    .getByRole("button", { name: /^Images/ })
    .click();

  // The first failure asks the server once, and the answer ends the retries.
  await expect.poll(() => requests).toEqual(["GET", "HEAD"]);
  await page.clock.runFor(30_000);
  expect(requests).toEqual(["GET", "HEAD"]);
});

test("@desktop image viewer treats a screen preview the server sent whole as the image", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const mediaItems = [mediaFixture(1, "01.mp3", "RJ00000000/Main/01.mp3", "audio"), imageFixture(2, "small.png")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  let fullRequests = 0;
  // The image already fits the screen box, so the server answers the preview with the image itself.
  await page.route("**/api/media/2/thumbnail**", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="900"><rect width="100%" height="100%" fill="#888"/></svg>',
    }),
  );
  await page.route("**/api/media/2/asset**", (route) => {
    fullRequests++;
    return route.fulfill({ status: 500 });
  });
  await page.goto("/RJ00000000");
  await page.getByRole("button", { name: "Show folders" }).click();
  await page
    .getByRole("dialog", { name: "Folders" })
    .getByRole("button", { name: /^Images/ })
    .click();
  await page.getByTestId("directory-file-row").filter({ hasText: "small.png" }).click();

  // Its size shows at once, and zooming in loads nothing more.
  const viewer = page.getByRole("dialog", { name: "small.png" });
  await expect(viewer.getByText(/1200 × 900/)).toBeVisible();
  await page.keyboard.press("+");
  await expect(viewer.getByRole("button", { name: "Fit to window" })).toBeVisible();
  await page.keyboard.press("+");
  await expect(viewer.getByText(/1200 × 900/)).toBeVisible();
  expect(fullRequests).toBe(0);
});

test("image viewer pinches to any scale on phones", async ({ page }) => {
  const mediaItems = [mediaFixture(1, "01.mp3", "RJ00000000/Main/01.mp3", "audio"), imageFixture(2, "scan.png")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await page.route("**/api/media/2/asset**", (route) =>
    route.fulfill({
      contentType: "image/svg+xml",
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="1600" height="1200"><rect width="100%" height="100%" fill="#888"/></svg>',
    }),
  );
  await page.goto("/RJ00000000");
  await page.getByRole("button", { name: "Show folders" }).click();
  await page
    .getByRole("dialog", { name: "Folders" })
    .getByRole("button", { name: /^Images/ })
    .click();
  await page.getByTestId("directory-file-row").filter({ hasText: "scan.png" }).click();

  const viewer = page.getByRole("dialog", { name: "scan.png" });
  const image = viewer.getByRole("img", { name: "scan.png" });
  await expect(viewer.getByText(/1600 × 1200/)).toBeVisible();
  const layoutWidth = () => image.evaluate((element) => element.clientWidth);
  const fitted = await layoutWidth();

  // Two fingers spreading apart from the middle of the image zoom it in step with the gesture.
  const box = (await image.boundingBox())!;
  const x = box.x + box.width / 2;
  const y = box.y + box.height / 2;
  const touch = await page.context().newCDPSession(page);
  const fingers = (spread: number) => [
    { x: x - spread, y, id: 1 },
    { x: x + spread, y, id: 2 },
  ];
  await touch.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: fingers(20) });
  for (const spread of [30, 40, 50, 60]) {
    await touch.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: fingers(spread) });
  }
  await touch.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });

  await expect(viewer.getByRole("button", { name: "Fit to window" })).toBeVisible();
  await expect.poll(layoutWidth).toBeGreaterThan(fitted * 2.5);
  await expect.poll(layoutWidth).toBeLessThan(fitted * 3.5);
});

test("@desktop file viewer opens above the floating full player", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const mediaItems = [mediaFixture(1, "track.mp3", "RJ00000000/track.mp3", "audio"), imageFixture(2, "cover.jpg", "")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await seedPlayer(page, persistedTrack, 1);
  await page.goto("/RJ00000000");

  const fullPlayer = page.locator('[data-player-surface="full"]');
  await expect(fullPlayer).toBeVisible();
  await page.getByTestId("directory-file-row").filter({ hasText: "cover.jpg" }).click();
  await expect(page.getByRole("dialog", { name: "cover.jpg" })).toBeVisible();
  const box = await fullPlayer.boundingBox();
  expect(box).not.toBeNull();
  const viewerOnTop = await page.evaluate(
    ({ x, y }) => Boolean(document.elementFromPoint(x, y)?.closest("[role='dialog']")),
    { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 },
  );
  expect(viewerOnTop).toBe(true);
});

test("mobile directory breadcrumbs collapse long ancestors without losing navigation", async ({ page }) => {
  const first = "First folder with a deliberately long descriptive name";
  const second = "Second folder with another deliberately long descriptive name";
  const current = "Current folder with an especially long descriptive suffix CHI_HANS";
  const mediaItems = [
    mediaFixture(1, "root-note.txt", `RJ00000000/root-note.txt`, "file"),
    mediaFixture(2, "first-note.txt", `RJ00000000/${first}/first-note.txt`, "file"),
    mediaFixture(3, "second-note.txt", `RJ00000000/${first}/${second}/second-note.txt`, "file"),
    mediaFixture(4, "track.mp3", `RJ00000000/${first}/${second}/${current}/track.mp3`, "audio"),
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();
  await page.getByRole("button", { name: "root", exact: true }).click();
  await page.getByText(first, { exact: true }).click();
  await page.getByText(second, { exact: true }).click();
  await page.getByText(current, { exact: true }).click();

  const breadcrumb = page.getByTestId("directory-breadcrumb");
  const currentSegment = page.getByTestId("directory-breadcrumb-current");
  await expect(currentSegment).toHaveAttribute("title", current);
  await expect(currentSegment).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("button", { name: "Show 2 parent folders" })).toBeVisible();
  expect((await breadcrumb.boundingBox())!.height).toBeLessThanOrEqual(44);
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth + 1),
  ).toBe(true);

  await page.getByRole("button", { name: "Show 2 parent folders" }).click();
  const parentMenu = page.getByRole("menu", { name: "Parent folder" });
  await expect(parentMenu.getByRole("menuitem", { name: first, exact: true })).toBeVisible();
  await parentMenu.getByRole("menuitem", { name: second, exact: true }).click();
  await expect(page.getByTestId("directory-breadcrumb-current")).toHaveAttribute("title", second);
});

const folderNavigatorMedia = () => [
  mediaFixture(1, "01.mp3", "RJ00000000/Main/With SE/01.mp3", "audio"),
  mediaFixture(2, "02.mp3", "RJ00000000/Main/With SE/02.mp3", "audio"),
  mediaFixture(3, "01.mp3", "RJ00000000/Main/Without SE/01.mp3", "audio"),
  mediaFixture(4, "bonus.mp3", "RJ00000000/Bonus/bonus.mp3", "audio"),
  mediaFixture(5, "notes.txt", "RJ00000000/notes.txt", "text"),
];

test("mobile folder sheet switches folders and returns to the recommended folder", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, folderNavigatorMedia(), undefined, { authenticated: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();

  const currentFolder = page.getByTestId("directory-breadcrumb-current");
  await expect(currentFolder).toHaveText("With SE");
  await expect(page.getByTestId("directory-panel").getByText("Recommended", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Show folders" }).click();
  const sheet = page.getByRole("dialog", { name: "Folders" });
  await expect(sheet.getByRole("button", { name: /^With SE/ })).toHaveAttribute("aria-current", "location");
  await sheet.getByRole("button", { name: /^Bonus/ }).click();
  await expect(sheet).toBeHidden();
  await expect(currentFolder).toHaveText("Bonus");
  await expect(page.getByText("bonus.mp3", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Go to recommended folder" }).click();
  await expect(currentFolder).toHaveText("With SE");
});

test("@desktop folder rail navigates the work and marks the resume track", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const mediaItems = folderNavigatorMedia();
  mediaItems[1] = {
    ...mediaItems[1],
    progress: { positionSeconds: 6, durationSeconds: 10, completed: false, lastPlayedAt: "2026-01-01 00:00:00" },
  };
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await page.goto("/RJ00000000");

  const rail = page.getByRole("navigation", { name: "Folders" });
  await expect(rail.getByRole("button", { name: /^With SE/ })).toHaveAttribute("aria-current", "location");
  const resumeRow = page.getByTestId("directory-file-row").filter({ hasText: "02.mp3" });
  await expect(resumeRow.getByText("0:04 left", { exact: true })).toBeVisible();

  await rail.getByRole("button", { name: "Collapse Main" }).click();
  await expect(rail.getByRole("button", { name: /^With SE/ })).toHaveCount(0);

  await rail.getByRole("button", { name: "Work root", exact: true }).click();
  await expect(page.getByText("notes.txt", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Play Bonus", exact: true }).click();
  await expect
    .poll(async () => {
      const state = await readScopedPlayerState(page, playerQueueStorageBaseKey, 1);
      return state?.queue?.map((track: { mediaItemId: number }) => track.mediaItemId);
    })
    .toEqual([4]);
});

test("@desktop the folder rail hides behind the folder picker and the choice persists", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockApplication(page, undefined, false, 1, 0, folderNavigatorMedia(), undefined, { authenticated: true });
  await page.goto("/RJ00000000");

  const rail = page.getByRole("navigation", { name: "Folders" });
  await expect(rail).toBeVisible();
  await page.getByRole("button", { name: "Hide folder panel" }).click();
  await expect(rail).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Show folders" })).toBeVisible();

  await page.reload();
  await expect(page.getByRole("button", { name: "Show folder panel" })).toBeVisible();
  await expect(rail).toHaveCount(0);
  await page.getByRole("button", { name: "Show folder panel" }).click();
  await expect(rail.getByRole("button", { name: /^With SE/ })).toHaveAttribute("aria-current", "location");
});

test("work detail summarizes DLsite stats in the hero and groups active source information", async ({ page }) => {
  const mediaItems = [
    mediaItemFixture({
      id: 1,
      title: "track.mp3",
      trackNo: 1,
      durationSeconds: 90,
      sizeBytes: 2048,
      locations: [
        mediaLocationFixture({
          id: 1,
          fileSourceName: "Main local library",
          path: "RJ00000000/track.mp3",
          streamUrl: "/api/media/1/stream",
          sizeBytes: 2048,
          durationSeconds: 90,
        }),
      ],
    }),
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, { authenticated: true });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();
  await page.getByRole("button", { name: "Info", exact: true }).click();

  const dlsiteInfo = page.getByTestId("dlsite-info");
  await expect(dlsiteInfo.getByText("Rate", { exact: true })).toBeVisible();
  await expect(dlsiteInfo.getByText("Age rating", { exact: true })).toBeVisible();
  await expect(dlsiteInfo.getByText("Sales", { exact: true })).toBeVisible();
  await expect(dlsiteInfo.getByText("Released", { exact: true })).toBeVisible();
  await expect(dlsiteInfo.getByText("Duration", { exact: true })).toBeVisible();
  // Mobile keeps every hero stat on one row.
  const statTops = await dlsiteInfo
    .locator("dt")
    .evaluateAll((labels) => labels.map((label) => Math.round(label.getBoundingClientRect().top)));
  expect(new Set(statTops).size).toBe(1);
  // The stat row scrolls sideways only, so a vertical swipe across it scrolls the page.
  await expect(dlsiteInfo).toHaveCSS("overflow-y", "hidden");
  const sourceInfo = page.getByTestId("active-source-info");
  // The card names the source and its file figures; the Hero carries the duration and the
  // source tabs an available source's status.
  await expect(sourceInfo).toHaveText("Main local libraryPlayable1Files1Size2.0 KB");
  const sourceMetrics = sourceInfo.locator("dl");
  expect((await sourceMetrics.boundingBox())!.height).toBeLessThanOrEqual(18);
});

test("a DLTree listing is one Source info line until Check sources finds the work gone", async ({ page }) => {
  const listed = (sourceId: number, displayName: string): DLTreeWorkListings["sources"][number] => ({
    sourceId,
    displayName,
    listed: true,
    listing: {
      sourceId,
      displayName,
      code: work.primaryCode,
      title: "Example Listed Title",
      circle: "Example Circle",
      sizeBytes: 2048,
      syncedAt: "2026-01-01T00:00:00Z",
    },
    lastSuccessAt: "2026-01-01T00:00:00Z",
    lastStatus: "ok",
  });
  const unlisted = (sourceId: number, displayName: string) => ({
    ...listed(sourceId, displayName),
    listed: false,
    listing: null,
  });
  const requests: string[] = [];
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: rolePermissions.contributor,
    work: {
      ...work,
      availability: [],
      // What a check leaves behind for a remote source that does not have the work.
      sourcePresence: [
        {
          type: "source",
          availability: "missing",
          fileSourceId: 7,
          fileSourceCode: "example_remote_a",
          fileSourceName: "Example Remote A",
        },
      ],
    },
  });
  await page.route("**/api/works/*/dltree-listings", (route) => {
    const method = route.request().method();
    requests.push(method);
    return route.fulfill({
      json: {
        workCode: work.primaryCode,
        sources:
          method === "POST"
            ? [unlisted(8, "Example List A"), unlisted(9, "Example List B")]
            : [listed(8, "Example List A"), unlisted(9, "Example List B")],
      } satisfies DLTreeWorkListings,
    });
  });
  await page.goto(`/${work.primaryCode}`);

  // Without any file source, the Directory names the list as the one lead to the work.
  const directory = page.getByTestId("directory-panel");
  await expect(page.getByText("No files linked to this work", { exact: true })).toBeVisible();
  await expect(directory.getByText("No source linked", { exact: true })).toBeVisible();
  await expect(directory.getByText("Listed in Example List A", { exact: true })).toBeVisible();

  await showWorkDetailTab(page, "Info");
  const sourceInfo = page.getByRole("complementary", { name: "Source info", exact: true });
  await sourceInfo.getByRole("button", { name: "Listed in Example List A", exact: true }).click();
  const details = page.getByRole("dialog", { name: "DLTree listings", exact: true });
  await expect(details.getByText("Example Listed Title", { exact: true })).toBeVisible();
  await expect(details.getByRole("listitem").filter({ hasText: "Example List B" })).toContainText("Not listed");
  await page.keyboard.press("Escape");
  await expect(details).toHaveCount(0);
  expect(requests).not.toContain("POST");

  await showWorkDetailTab(page, "Directory");
  const sources = await openDetailSources(page);
  await sources.getByRole("button", { name: /^Check sources/ }).click();
  await expect(directory.getByText(/^Listed in/)).toHaveCount(0);
  expect(requests.filter((method) => method === "POST")).toHaveLength(1);
  await showWorkDetailTab(page, "Info");
  await expect(sourceInfo).toBeVisible();
  await expect(sourceInfo.getByRole("button", { name: /isted/ })).toHaveCount(0);
});

test("the shown source's state follows a language change on the page", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: false,
    permissions: ["library:read"],
    work: { ...work, availability: [], sourcePresence: [] },
  });
  await page.goto(`/${work.primaryCode}`);
  await showWorkDetailTab(page, "Info");
  const sourceInfo = page.getByTestId("active-source-info");
  await expect(sourceInfo).toContainText("Remote sources need checking");

  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  const account = page.getByRole("dialog", { name: "Account", exact: true });
  await account.getByRole("button", { name: /^Language/ }).click();
  await account.getByRole("combobox", { name: "UI language" }).click();
  await page.getByRole("option", { name: "简体中文", exact: true }).click();
  await expect(sourceInfo).toContainText("远程来源需要检查");
});

test("work detail prompts for missing metadata and refreshes after sync completes", async ({ page }) => {
  const metadataSyncControl = {
    runId: 77,
    status: "queued" as const,
    detailReady: false,
    postRequests: 0,
    statusRequests: 0,
    detailRequests: 0,
  };
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: ["library:read", "playback:use", "metadata:sync"],
    detailMetadataSync: { status: "not_synced", checkedAt: "" },
    metadataSyncControl,
  });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await page.getByRole("button", { name: "Info", exact: true }).click();

  await expect(page.getByTestId("metadata-sync-notice")).toContainText("Metadata has not been synced yet.");
  const syncButton = page.getByRole("button", { name: "Metadata refresh", exact: true });
  await expect(syncButton).toBeVisible();
  const initialDetailRequests = metadataSyncControl.detailRequests;
  const syncRequest = page.waitForRequest(
    (request) => request.method() === "POST" && request.url().endsWith("/api/works/1/metadata-sync"),
  );
  await syncButton.click();
  await syncRequest;
  await expect.poll(() => metadataSyncControl.postRequests).toBe(1);

  await expect.poll(() => metadataSyncControl.statusRequests).toBeGreaterThan(0);
  await expect.poll(() => metadataSyncControl.detailRequests).toBeGreaterThan(initialDetailRequests);
  await expect(page.getByTestId("metadata-sync-notice")).toHaveCount(0);
  // A work with one metadata language and one edition shows no language or edition chip.
  await expect(page.getByRole("button", { name: "Metadata language", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: /Directory edition/ })).toHaveCount(0);
});

test("work detail names the remote source that filled a work DLsite does not have", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: ["library:read", "playback:use", "metadata:sync"],
    detailMetadataSync: {
      status: "remote_fallback",
      checkedAt: "",
      source: "Example Remote A",
      fields: [
        { field: "title", source: "Example Remote A" },
        { field: "tags", source: "Example Remote A" },
      ],
    },
  });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await page.getByRole("button", { name: "Info", exact: true }).click();
  const notice = page.getByTestId("metadata-sync-notice");
  await expect(notice).toContainText("Filled from a remote source");
  await expect(notice).toContainText("DLsite has no record of this work. Its metadata comes from Example Remote A.");
  await expect(notice).toContainText("From Example Remote A: title, tags");
  await expect(notice).not.toContainText("Metadata unavailable");
});

test("local work detail lists Origin first and expands from local to all editions", async ({ page }) => {
  const detailTranslations: WorkTranslation[] = [
    {
      workId: 1,
      primaryCode: "RJ00000000",
      title: "Origin",
      metadataLanguage: "JPN",
      editionLabel: "Japanese",
      origin: true,
      official: false,
      translationKind: "origin",
      current: true,
      hasMedia: true,
      mediaState: "indexed_available",
      localAvailable: true,
    },
    {
      workId: 2,
      primaryCode: "RJ00000001",
      title: "English local",
      metadataLanguage: "ENG",
      editionLabel: "English",
      origin: false,
      official: true,
      translationKind: "official",
      current: false,
      hasMedia: false,
      mediaState: "present_unindexed",
      localAvailable: true,
    },
    {
      workId: 3,
      primaryCode: "RJ00000002",
      title: "Chinese remote",
      metadataLanguage: "CHI_HANS",
      editionLabel: "Simplified Chinese",
      origin: false,
      official: true,
      translationKind: "official",
      current: false,
      hasMedia: true,
      mediaState: "indexed_available",
      localAvailable: false,
    },
    {
      workId: null,
      primaryCode: "RJ00000003",
      title: "Korean metadata",
      metadataLanguage: "KO_KR",
      editionLabel: "Korean",
      origin: false,
      official: false,
      translationKind: "unknown",
      current: false,
      hasMedia: false,
      mediaState: "metadata_only",
      localAvailable: false,
    },
  ];
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    // The metadata editor entry shows only to an account that edits metadata.
    authenticated: true,
    permissions: ["library:read", "playback:use", "library:write"],
    detailTranslations,
    detailMetadataPresentation: {
      defaultVariantKey: "english-metadata",
      variants: [
        { key: "english-metadata", language: "en-us", title: "English title", tags: [], origin: false },
        { key: "origin-metadata", language: "ja-jp", title: "Origin title", tags: [], origin: true },
      ],
    },
  });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();

  const metadataTrigger = page.getByRole("button", { name: "Metadata language", exact: true });
  // A phone title row shows the language code and keeps the full name for assistive technology.
  await expect(metadataTrigger).toHaveText("EN");
  await expect(metadataTrigger).toHaveAccessibleDescription("English");
  await metadataTrigger.click();
  const metadataLanguages = page
    .getByRole("dialog", { name: "Metadata language", exact: true })
    .getByRole("menu", { name: "Metadata language", exact: true });
  await expect(metadataLanguages.getByRole("menuitemradio").first()).toHaveText("Original · Japanese");
  await expect(metadataLanguages.getByRole("menuitemradio", { name: "English", exact: true })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await page.keyboard.press("Escape");

  // A phone names the shown edition's language beside the source in the Directory row.
  const sourceTrigger = page.getByRole("button", {
    name: /^Directory source: .+, Directory edition: Origin · Japanese$/,
  });
  await expect(sourceTrigger).toContainText("JA");
  await sourceTrigger.click();
  await page.getByRole("button", { name: /^Directory edition/ }).click();
  const versionMenu = page.getByRole("dialog", { name: "Directory edition", exact: true });
  await expect(versionMenu.getByRole("group", { name: "Japanese versions" })).toBeVisible();
  await expect(versionMenu.getByRole("group", { name: "English versions" })).toBeVisible();
  await expect(versionMenu.getByRole("group", { name: "Simplified Chinese versions" })).toHaveCount(0);
  await expect(versionMenu.getByRole("group", { name: "Korean versions" })).toHaveCount(0);
  await versionMenu.getByRole("button", { name: "Show all 2 editions", exact: true }).click();
  await expect(versionMenu.getByRole("group", { name: "Simplified Chinese versions" })).toBeVisible();
  await expect(versionMenu.getByRole("group", { name: "Korean versions" })).toBeVisible();

  await expect(
    versionMenu
      .getByRole("menu", { name: "Simplified Chinese DLsite codes", exact: true })
      .getByRole("menuitemradio", { name: /RJ00000002 Official Remote only/ }),
  ).toBeDisabled();
  await page.keyboard.press("Escape");

  await page.route("**/api/works/1/cover-candidates", (route) => route.fulfill({ json: { candidates: [] } }));
  await openWorkMetadataEditor(page);
  const editor = page.getByRole("dialog", { name: "Edit metadata", exact: true });
  await editor.getByRole("tab", { name: /^Links/ }).click();
  const family = editor.getByRole("list", { name: "Editions in this family", exact: true }).getByRole("listitem");
  await expect(family).toHaveCount(4);
  await expect(family.first()).toContainText("RJ00000000");
  await expect(family.first()).toContainText("Current");
  await expect(family.filter({ hasText: "RJ00000003" })).toContainText("Metadata only");
});

test("local work detail stays loading while an automatically selected local edition is opening", async ({ page }) => {
  let releaseEdition: () => void = () => undefined;
  let reportEditionRequest: () => void = () => undefined;
  const editionGate = new Promise<void>((resolve) => {
    releaseEdition = resolve;
  });
  const editionRequested = new Promise<void>((resolve) => {
    reportEditionRequest = resolve;
  });
  const detailTranslations: WorkTranslation[] = [
    {
      workId: 1,
      primaryCode: "RJ00000000",
      title: "Origin",
      metadataLanguage: "JPN",
      editionLabel: "Japanese",
      origin: true,
      official: false,
      translationKind: "origin",
      current: true,
      hasMedia: false,
      mediaState: "metadata_only",
      localAvailable: false,
    },
    {
      workId: 2,
      primaryCode: "RJ00000001",
      title: "English local",
      metadataLanguage: "ENG",
      editionLabel: "English",
      origin: false,
      official: true,
      translationKind: "official",
      current: false,
      hasMedia: false,
      mediaState: "present_unindexed",
      localAvailable: true,
    },
  ];
  await mockApplication(
    page,
    undefined,
    false,
    1,
    0,
    [mediaFixture(201, "translated.mp3", "RJ00000001/translated.mp3", "audio")],
    undefined,
    {
      detailTranslations,
      beforeWorkDetailResponse: async (workId) => {
        if (workId !== 2) return;
        reportEditionRequest();
        await editionGate;
      },
    },
  );
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await editionRequested;

  await expect(page.getByTestId("directory-skeleton")).toBeVisible();
  await expect(page.getByText("No local files detected.", { exact: true })).toHaveCount(0);

  releaseEdition();
  await expect(page.getByText("translated.mp3", { exact: true })).toBeVisible();
});

for (const update of ["progress save", "directory refresh", "cancelled directory recovery"] as const) {
  test(`a pending directory edition handles a ${update} while playback continues`, async ({ page }) => {
    const detailTranslations = [
      workTranslationFixture({
        workId: 1,
        primaryCode: "RJ00000000",
        title: "Example original",
        metadataLanguage: "JPN",
        editionLabel: "Japanese",
        origin: true,
        official: false,
        current: true,
        hasMedia: true,
        mediaState: "indexed_available",
        localAvailable: true,
      }),
      workTranslationFixture({
        workId: 2,
        primaryCode: "RJ00000001",
        title: "Example edition",
        metadataLanguage: "ENG",
        editionLabel: "English",
        origin: false,
        current: false,
        official: true,
        translationKind: "official",
        hasMedia: false,
        mediaState: "present_unindexed",
        localAvailable: true,
      }),
    ];
    await mockApplication(
      page,
      undefined,
      false,
      1,
      0,
      [mediaFixture(1, "original.mp3", "RJ00000000/original.mp3", "audio")],
      undefined,
      { authenticated: true, detailTranslations },
    );
    await seedPlayer(page, persistedTrack, 1);
    const wav = silentWav(180);
    await page.route("**/api/media/1/stream*", (route) => {
      const range = /^bytes=(\d+)-(\d*)$/.exec(route.request().headers().range ?? "");
      const start = range ? Number(range[1]) : 0;
      const end = range?.[2] ? Math.min(Number(range[2]), wav.length - 1) : wav.length - 1;
      return route.fulfill({
        status: range ? 206 : 200,
        contentType: "audio/wav",
        headers: {
          "Accept-Ranges": "bytes",
          ...(range ? { "Content-Range": `bytes ${start}-${end}/${wav.length}` } : {}),
        },
        body: wav.subarray(start, end + 1),
      });
    });
    let saves = 0;
    await page.route("**/api/playback-reports", (route) => {
      const report = route.request().postDataJSON() as PlaybackReport;
      saves += report.progress.filter((body) => body.mediaItemId === 1).length;
      return route.fulfill({ json: playbackReportResultFixture(report) });
    });
    let releaseEdition!: () => void;
    const editionGate = new Promise<void>((resolve) => {
      releaseEdition = resolve;
    });
    let editionRequests = 0;
    await page.route(/\/api\/works\/2$/, async (route) => {
      editionRequests += 1;
      await editionGate;
      await route.fulfill({
        json: workDetailFixture(workFixture({ id: 2, primaryCode: "RJ00000001", title: "Example edition" }), {
          translations: detailTranslations,
          mediaItems: [mediaFixture(201, "translated.mp3", "RJ00000001/translated.mp3", "audio")],
        }),
      });
    });
    let releaseRefresh!: () => void;
    const refreshGate = new Promise<void>((resolve) => {
      releaseRefresh = resolve;
    });
    let refreshRequests = 0;
    await page.route("**/api/works/2/local-files/refresh", async (route) => {
      refreshRequests += 1;
      await refreshGate;
      await route.fulfill({
        json: { workId: 2, fileSourceId: 1, status: "succeeded", indexedFiles: 1 } satisfies LocalMediaRefreshResult,
      });
    });
    let refreshing: Promise<unknown> | undefined;
    try {
      await page.goto("/");
      await page.getByText("Test track.wav", { exact: true }).click();
      await page.getByRole("button", { name: "Play", exact: true }).click();
      await expect(page.locator("audio")).toHaveJSProperty("paused", false);
      await page.getByRole("button", { name: "Collapse player", exact: true }).click();
      await page.getByText(work.title, { exact: true }).click();
      await expect(page.getByText("original.mp3", { exact: true })).toBeVisible();
      await openDirectoryEditions(page);
      await page.getByRole("menuitemradio", { name: /RJ00000001/ }).click();
      await expect.poll(() => editionRequests).toBe(1);
      await expect(page.getByTestId("directory-skeleton")).toBeVisible();

      if (update === "progress save") {
        const before = saves;
        await page.getByText("Test track.wav", { exact: true }).click();
        await page.getByRole("slider", { name: "Seek", exact: true }).fill("5");
        await expect
          .poll(() => page.locator("audio").evaluate((audio: HTMLAudioElement) => audio.currentTime))
          .toBeGreaterThan(4);
        await page.getByRole("button", { name: "Collapse player", exact: true }).click();
        await page.evaluate(() => window.dispatchEvent(new Event("pagehide")));
        await expect.poll(() => saves).toBeGreaterThan(before);
      } else {
        // Another active caller refreshes the same directory through the real
        // API transport while this page's shared edition read is pending.
        refreshing = page.evaluate(async () => {
          const apiModule = "/src/lib/api.ts";
          const { api } = await import(apiModule);
          await api.refreshWorkLocalFiles(2);
        });
        await expect.poll(() => refreshRequests).toBe(1);
        if (update === "cancelled directory recovery") {
          await openDirectoryEditions(page);
          await page.getByRole("menuitemradio", { name: /RJ00000000/ }).click();
          await expect(page.getByText("original.mp3", { exact: true })).toBeVisible();
        }
      }
      await expect(page.getByRole("heading", { name: work.title, exact: true })).toBeVisible();
      await expect(page.getByTestId("directory-load-error")).toHaveCount(0);
      expect(editionRequests).toBe(1);
      releaseEdition();
      releaseRefresh();
      await refreshing;
      if (update === "cancelled directory recovery") {
        await expect(page.getByText("original.mp3", { exact: true })).toBeVisible();
        await expect(page.getByText("translated.mp3", { exact: true })).toHaveCount(0);
      } else {
        await expect(page.getByText("translated.mp3", { exact: true })).toBeVisible();
      }
      expect(editionRequests).toBe(update === "directory refresh" ? 2 : 1);
      await expect(page.getByTestId("directory-load-error")).toHaveCount(0);
      await expect(page.locator("audio")).toHaveJSProperty("paused", false);
    } finally {
      releaseEdition();
      releaseRefresh();
      await refreshing;
    }
  });
}

test("mobile work detail keeps the work code in the header and leads the tag row with personal tags", async ({
  page,
}) => {
  const detailWork: Work = {
    ...work,
    dlsiteUrl: "https://example.invalid/work/RJ00000000",
    tags: ["Example tag"],
    userTags: [{ id: 1, name: "Personal tag", color: "" }],
    voiceActors: ["Example Voice"],
    voiceCredits: [{ personId: 7, routeKey: "00000001", displayName: "Example Voice" }],
  };
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: {
        writeText: (value: string) => {
          localStorage.setItem("kikoto:e2e-copied-work-code", value);
          return Promise.resolve();
        },
      },
    });
  });
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true, work: detailWork });
  await page.goto("/");
  await page.getByText(detailWork.title, { exact: true }).click();

  const workCodeActions = page.getByRole("group", { name: "Work code actions" });
  const copyWorkCode = workCodeActions.getByRole("button", { name: `Copy work code ${detailWork.primaryCode}` });
  await expect(copyWorkCode).toBeVisible();
  await expect(
    workCodeActions.getByRole("link", { name: `Open DLsite for ${detailWork.primaryCode}` }),
  ).toHaveAttribute("href", detailWork.dlsiteUrl);
  await expect(page.getByTestId("hero-actions").getByRole("link", { name: /Open DLsite/ })).toHaveCount(0);

  await copyWorkCode.click();
  await expect(page.getByText(`Copied ${detailWork.primaryCode}.`, { exact: true })).toBeVisible();
  await expect
    .poll(() => page.evaluate(() => localStorage.getItem("kikoto:e2e-copied-work-code")))
    .toBe(detailWork.primaryCode);

  const detail = page.getByRole("main");
  await expect(detail.getByRole("button", { name: "Example Voice", exact: true })).toBeVisible();
  // The phone header carries the work code, so it sits above the title.
  const [workCodeBox, titleBox] = await Promise.all([
    workCodeActions.boundingBox(),
    detail.getByRole("heading", { name: detailWork.title }).boundingBox(),
  ]);
  expect(workCodeBox!.y + workCodeBox!.height).toBeLessThanOrEqual(titleBox!.y);
  // One hero tag row leads with personal tags and ends with the tag editor.
  const providerTag = detail
    .getByRole("list", { name: "Tags", exact: true })
    .getByRole("button", { name: "Example tag" });
  const personalTag = detail.getByRole("list", { name: "My tags", exact: true }).getByText("Personal tag");
  const editTags = detail.getByRole("button", { name: "Edit tags", exact: true });
  await expect(providerTag).toBeVisible();
  await expect(personalTag).toBeVisible();
  await expect(editTags).toBeVisible();
  const [providerTagBox, personalTagBox, editTagsBox, statsBox] = await Promise.all([
    providerTag.boundingBox(),
    personalTag.boundingBox(),
    editTags.boundingBox(),
    detail.getByTestId("dlsite-info").boundingBox(),
  ]);
  expect(providerTagBox).not.toBeNull();
  expect(personalTagBox).not.toBeNull();
  expect(editTagsBox).not.toBeNull();
  expect(statsBox).not.toBeNull();
  expect(personalTagBox!.x).toBeLessThan(providerTagBox!.x);
  expect(editTagsBox!.x).toBeGreaterThan(providerTagBox!.x);
  expect(
    Math.abs(personalTagBox!.y + personalTagBox!.height / 2 - (editTagsBox!.y + editTagsBox!.height / 2)),
  ).toBeLessThan(4);
  expect(statsBox!.y).toBeGreaterThan(personalTagBox!.y);

  await page.getByRole("button", { name: "Info", exact: true }).click();
  await expect(detail.getByTestId("active-source-info")).toBeVisible();
});

test("mobile work detail folds a long title, marks a work without tags, and hides work details", async ({ page }) => {
  const longTitle = Array.from({ length: 12 }, (_, index) => `Example long title part ${index + 1}`).join(" ");
  const detailWork: Work = {
    ...work,
    title: longTitle,
    tags: [],
    voiceActors: ["Example Voice"],
    voiceCredits: [{ personId: 7, routeKey: "00000001", displayName: "Example Voice" }],
  };
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true, work: detailWork });
  await page.goto(`/${detailWork.primaryCode}`);

  const detail = page.getByRole("main");
  await expect(detail.getByText("No tags", { exact: true })).toBeVisible();
  const title = detail.getByRole("heading", { name: longTitle });
  const expandTitle = detail.getByRole("button", { name: "Show full title" });
  await expect(expandTitle).toHaveAttribute("aria-expanded", "false");
  const foldedHeight = (await title.boundingBox())!.height;
  await expandTitle.click();
  await expect(detail.getByRole("button", { name: "Collapse title" })).toHaveAttribute("aria-expanded", "true");
  expect((await title.boundingBox())!.height).toBeGreaterThan(foldedHeight);

  // Hiding the details keeps the title on one line beside the toggle.
  const voice = detail.getByRole("button", { name: "Example Voice", exact: true });
  await detail.getByRole("button", { name: "Hide work details" }).click();
  await expect(title).toBeVisible();
  expect((await title.boundingBox())!.height).toBeLessThan(foldedHeight);
  await expect(voice).toHaveCount(0);
  await expect(detail.getByTestId("dlsite-info")).toHaveCount(0);
  await expect(detail.getByTestId("hero-actions")).toBeVisible();

  // The choice holds for the next detail page this viewer opens.
  await page.reload();
  const showDetails = detail.getByRole("button", { name: "Show work details" });
  await expect(showDetails).toHaveAttribute("aria-expanded", "false");
  await expect(voice).toHaveCount(0);
  await showDetails.click();
  await expect(title).toBeVisible();
  await expect(voice).toBeVisible();
});

test("work detail copies the work code over plain HTTP without the Clipboard API", async ({ page }) => {
  // A LAN address over HTTP is not a secure context, so browsers expose no navigator.clipboard.
  await page.addInitScript(() => {
    Object.defineProperty(window, "isSecureContext", { configurable: true, value: false });
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined });
    document.execCommand = (command: string) => {
      const selected = document.activeElement;
      if (command !== "copy" || !(selected instanceof HTMLTextAreaElement)) return false;
      localStorage.setItem("kikoto:e2e-copied-work-code", selected.value);
      return true;
    };
  });
  await mockApplication(page, undefined, false, 1, 0, [], undefined, { authenticated: true, work });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();

  await page
    .getByRole("group", { name: "Work code actions" })
    .getByRole("button", { name: `Copy work code ${work.primaryCode}` })
    .click();
  await expect(page.getByText(`Copied ${work.primaryCode}.`, { exact: true })).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem("kikoto:e2e-copied-work-code"))).toBe(work.primaryCode);
});

test("work detail personal tags open a personal tag library search", async ({ page }) => {
  const requests: string[] = [];
  const detailWork: Work = { ...work, userTags: [{ id: 1, name: "Personal tag", color: "" }] };
  await mockApplication(page, (url) => requests.push(url.searchParams.get("q") ?? ""), false, 1, 0, [], undefined, {
    authenticated: true,
    work: detailWork,
  });
  await page.goto("/");
  await page.getByText(detailWork.title, { exact: true }).click();

  await page
    .getByRole("main")
    .getByRole("list", { name: "My tags", exact: true })
    .getByRole("button", { name: "Personal tag", exact: true })
    .click();

  await expect(page).toHaveURL(/\/\?q=mytag%3A%22Personal\+tag%22$/);
  await expect.poll(() => requests).toContain("$mytag:Personal tag$");
});

test("metadata refresh failures open the canonical run-scoped recovery list", async ({ page }) => {
  const control = {
    runId: 77,
    status: "failed" as const,
    detailReady: false,
    postRequests: 0,
    detailRequests: 0,
    statusRequests: 0,
  };
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    authenticated: true,
    permissions: ["library:read", "metadata:sync", "workflows:run"],
    detailMetadataSync: { status: "not_synced", checkedAt: "" },
    metadataSyncControl: control,
  });
  await page.route("**/api/workflow-runs/77", (route) =>
    route.fulfill({
      json: workflowRunDetailFixture(
        workflowRunFixture({
          id: 77,
          workflowCode: "metadata_family_sync",
          displayName: "Refresh metadata",
          status: "failed",
        }),
        { metadataIssues: { encountered: 1, pending: 1 } },
      ),
    }),
  );
  await page.route("**/api/maintenance/works?*", (route) =>
    route.fulfill({ json: { works: [], page: 1, pageSize: 25, total: 0 } satisfies MaintenanceWorkPage }),
  );
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await page.getByRole("button", { name: "Info", exact: true }).click();
  await page.getByRole("button", { name: "Metadata refresh", exact: true }).click();
  await page.getByRole("button", { name: "Open metadata issues", exact: true }).click();
  await expect(page).toHaveURL(/\/metadata\?reason=metadata&metadataRun=77$/);
  await expect(page.getByRole("heading", { name: "Metadata", exact: true })).toBeVisible();
});
