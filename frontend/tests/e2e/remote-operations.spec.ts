import { expect, test } from "@playwright/test";
import { syntheticWorkCode } from "../../src/test-support/workCode";
import type {
  LibrarySource,
  MediaItem,
  OpenListCards,
  OpenListIndexDirListing,
  OpenListIndexState,
  OpenListIndexSummary,
  RemoteWork,
  RemoteWorkSaveResult,
  SourceAvailabilityResponse,
  SourcePresenceItem,
  Work,
  WorkFolderLocation,
} from "../../src/lib/api";
import {
  librarySourceFixture,
  remoteWorkDetailFixture,
  remoteWorkFixture,
  remoteWorksResponseFixture,
  rolePermissions,
  type ApiErrorBody,
} from "./fixtures/api";
import {
  work,
  type RemoteTrackControl,
  mediaFixture,
  mockApplication,
  mockRemoteSource,
  selectLibrarySource,
  silentWav,
} from "./fixtures/player-library";
import {
  closeDetailSources,
  openDetailSources,
  openDirectoryEditions,
  openSourceActions,
  runSourceAction,
  selectDetailSource,
  showWorkDetailTab,
  sourceActionList,
} from "./fixtures/work-detail";
import { chooseLibrarySort, openLibraryView, showFullWorkCards } from "./fixtures/library-view";

test("remote source reuses the library grid, source sorting, localized tags, and bottom pagination", async ({
  page,
}) => {
  const requests: URL[] = [];
  await mockRemoteSource(page, (url) => requests.push(url));
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "退廃/背徳/インモラル", exact: true })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Pages", exact: true })).toBeVisible();
  const displayOptions = await openLibraryView(page);
  await expect(displayOptions.getByRole("radiogroup", { name: "Items per page" })).toBeVisible();
  await expect(displayOptions.getByRole("radiogroup", { name: "Items per page" }).getByRole("radio")).toHaveText([
    "24",
    "48",
    "96",
  ]);
  await displayOptions.getByRole("radio", { name: "48 per page" }).click();
  await expect.poll(() => requests.some((url) => url.searchParams.get("pageSize") === "48")).toBe(true);
  // The source's 30 works span two pages again at 24 per page.
  await displayOptions.getByRole("radio", { name: "24 per page" }).click();
  await expect.poll(() => requests.at(-1)?.searchParams.get("pageSize")).toBe("24");
  // Selecting works for bulk actions starts from the panel and closes it.
  await displayOptions.getByRole("button", { name: "Select works", exact: true }).click();
  await expect(displayOptions).toBeHidden();
  await expect(page.getByLabel("Select work").first()).toBeVisible();

  await chooseLibrarySort(page, "Code");
  await expect.poll(() => requests.some((url) => url.searchParams.get("sort") === "code")).toBe(true);
  await chooseLibrarySort(page, "Sales");
  await expect.poll(() => requests.some((url) => url.searchParams.get("sort") === "sales")).toBe(true);
  // A remote source cannot filter by the viewer's quick marks.
  await expect(page.getByRole("button", { name: /^Mark filter/ })).toHaveCount(0);

  await expect.poll(() => new URL(page.url()).searchParams.get("view")).toBeNull();
  await expect(page.getByTestId("work-card").first()).toBeVisible();

  await page.getByTitle("Next page").last().click();
  await expect(page.getByText("Remote page two work", { exact: true })).toBeVisible();
  await expect.poll(() => requests.some((url) => url.searchParams.get("page") === "2")).toBe(true);
});

test("remote source reloads after switching through the local library", async ({ page }) => {
  const requests: URL[] = [];
  await mockRemoteSource(page, (url) => requests.push(url));
  await page.goto("/");

  await selectLibrarySource(page, "Example Remote");
  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
  const initialRequestCount = requests.length;

  await selectLibrarySource(page, "Local");
  await expect(page.getByText("Tagged mobile work", { exact: true })).toBeVisible();

  await selectLibrarySource(page, "Example Remote");
  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
  await expect.poll(() => requests.length).toBeGreaterThan(initialRequestCount);
});

test("the phone source menu lists a disabled source and renders its failure inside the works area", async ({
  page,
}) => {
  await mockRemoteSource(page, () => undefined, { remoteStatus: "disabled" });
  await page.goto("/");
  await page.getByRole("button", { name: "Source: Local", exact: true }).click();
  const remoteItem = page
    .getByRole("menu", { name: "Source" })
    .getByRole("menuitemradio", { name: "Example Remote", exact: true });
  await expect(remoteItem).toHaveAccessibleDescription("Disabled");
  await remoteItem.click();
  await expect(page.getByRole("button", { name: "Source: Example Remote", exact: true })).toBeVisible();

  await expect(page.getByText("Remote source is disabled", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Try again", exact: true })).toHaveCount(0);
  await expect(page.getByText("Remote Japanese work", { exact: true })).toHaveCount(0);
});

test("@desktop a disabled source stays out of the wide source tabs until source visibility shows it", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockRemoteSource(page, () => undefined, { remoteStatus: "disabled" });
  await page.goto("/");
  const remoteTab = page.getByRole("button", { name: "Example Remote", exact: true });
  await expect(page.getByRole("button", { name: "Local", exact: true })).toBeVisible();
  await expect(remoteTab).toHaveCount(0);
  // The visibility entry leads the source tabs.
  await page
    .getByRole("group", { name: "Source", exact: true })
    .getByRole("button", { name: "Source visibility" })
    .click();
  await page
    .getByRole("radiogroup", { name: "Example Remote visibility" })
    .getByRole("radio", { name: "Always show" })
    .click();
  await page.keyboard.press("Escape");
  await remoteTab.click();
  await expect(page.getByText("Remote source is disabled", { exact: true })).toBeVisible();
});

test("remote source unavailable failure lets a reader retry without diagnostic details", async ({ page }) => {
  const requests: URL[] = [];
  await mockRemoteSource(page, (url) => requests.push(url), {
    remoteStatus: "unavailable",
  });
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  await expect(page.getByText("Remote source is unavailable", { exact: true })).toBeVisible();
  await expect(page.getByRole("main").getByRole("link", { name: /^https?:\/\// })).toHaveCount(0);
  const initialRequests = requests.length;
  await page.getByRole("button", { name: "Try again", exact: true }).click();
  await expect.poll(() => requests.length).toBeGreaterThan(initialRequests);
});

test("remote source administrators can open the sanitized diagnostic URL", async ({ page }) => {
  await mockRemoteSource(page, () => undefined, {
    permissions: ["library:read", "playback:use", "sources:write"],
    remoteStatus: "unavailable",
    remoteErrorURL: "https://source.example.invalid/api",
  });
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  await expect(page.getByRole("link", { name: "https://source.example.invalid/api", exact: true })).toHaveAttribute(
    "href",
    "https://source.example.invalid/api",
  );
});

test("remote source keeps alias matches returned by the backend", async ({ page }) => {
  const aliasWorkCode = syntheticWorkCode("RJ", 54);
  const requests: URL[] = [];
  await mockRemoteSource(page, (url) => requests.push(url));
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  await page.getByRole("button", { name: "Search", exact: true }).click();
  const search = page.getByRole("searchbox", { name: "Search library" });
  await search.fill(aliasWorkCode);
  await expect.poll(() => requests.some((url) => url.searchParams.get("q") === aliasWorkCode)).toBe(true);
  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
});

test("remote source remembers sorting after transient browse state is cleared", async ({ page }) => {
  const requests: URL[] = [];
  await mockRemoteSource(page, (url) => requests.push(url));
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await chooseLibrarySort(page, "Code");
  await expect.poll(() => requests.some((url) => url.searchParams.get("sort") === "code")).toBe(true);

  requests.length = 0;
  await page.evaluate(() => {
    window.sessionStorage.clear();
    window.history.replaceState({}, "");
  });
  await page.reload();
  await expect(page.getByRole("button", { name: "Source: Example Remote", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Sort: Code", exact: true })).toBeVisible();
  await expect.poll(() => requests.some((url) => url.searchParams.get("sort") === "code")).toBe(true);
});

test("remote card Fork queues in place and reports a terminal failure without navigation", async ({ page }) => {
  const trackControl: RemoteTrackControl = {
    status: "queued",
    trackRequests: [],
    statusRequests: 0,
    untracked: false,
    untrackRequests: [],
  };
  await mockRemoteSource(page, () => undefined, { trackControl });
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
  const sourceURL = page.url();

  await page.getByTitle("Fork").click();

  await expect.poll(() => trackControl.trackRequests).toHaveLength(1);
  expect(page.url()).toBe(sourceURL);
  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
  await expect(page.getByText("Track workflow #91 failed for RJ00000051.", { exact: true })).toHaveCount(0);

  await expect.poll(() => trackControl.statusRequests).toBeGreaterThan(0);
  trackControl.status = "failed";
  await expect(page.getByText("Track workflow #91 failed for RJ00000051.", { exact: true })).toBeVisible();
  expect(page.url()).toBe(sourceURL);
});

test("a User keeps remote actions visible and learns about the missing permission before any request", async ({
  page,
}) => {
  const writes: string[] = [];
  await mockRemoteSource(page, () => undefined, { role: "user" });
  await page.route(
    /\/api\/(remote-sources\/1\/works\/[^/]+\/(track|sync|cache|fetch-plan)|workflow-runs\/remote-bulk)$/,
    async (route) => {
      writes.push(new URL(route.request().url()).pathname);
      await route.fulfill({
        status: 403,
        json: { code: "permission_denied", error: "permission denied", retryable: false },
      });
    },
  );
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
  const denied = page.getByText("Your account does not have permission to use this feature.");

  await page.getByTitle("Fork").first().click();
  await expect(denied.first()).toBeVisible();

  // Marking a remote work that is not in the Library would add it there, so
  // the mark menu stays closed.
  await page.getByTitle("Mark: Unmarked").first().click();
  await expect(page.getByRole("button", { name: "Listening", exact: true })).toHaveCount(0);

  await page.getByTitle("Fetch").first().click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(writes).toEqual([]);
});

test("mobile Fetch keeps files on one page and opens editions and the save location in sheets", async ({ page }) => {
  await mockRemoteSource(page, () => undefined);
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByTitle("Fetch").click();
  const dialog = page.getByRole("dialog", { name: "Fetch selection", exact: true });
  await expect(dialog.getByRole("button", { name: "Fetch 1 file", exact: true })).toBeEnabled();

  await dialog.getByRole("button", { name: /2 editions/ }).click();
  const editions = page.getByRole("dialog", { name: "Edition", exact: true });
  await expect(editions.getByText("Origin", { exact: true })).toBeVisible();
  await expect(editions.getByText("Community", { exact: true })).toBeVisible();
  await expect(editions.getByLabel("Select RJ00000051")).toBeChecked();
  await page.keyboard.press("Escape");
  await expect(editions).toHaveCount(0);
  await expect(dialog).toBeVisible();

  await dialog.getByLabel("Include MP3").click();
  await expect(dialog.getByText("0 of 1 selected")).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Choose files to fetch", exact: true })).toBeDisabled();
  await dialog.getByLabel("Select all files").click();
  await expect(dialog.getByLabel("Include MP3")).toBeChecked();
  await expect(dialog.getByRole("button", { name: "Fetch 1 file", exact: true })).toBeEnabled();

  await dialog.getByRole("button", { name: /^Publish target/ }).click();
  const destination = page.getByRole("dialog", { name: "After Fetch", exact: true });
  await expect(destination.getByLabel("Publish target")).toBeVisible();
  await expect(destination.getByText("Add", { exact: true })).toBeVisible();
  await destination.getByRole("button", { name: "Close", exact: true }).click();
  await expect(destination).toHaveCount(0);

  await dialog.getByRole("button", { name: /^Also copy local files/ }).click();
  await expect(dialog.getByText(/^Selected local files are copied into the published folder/)).toBeVisible();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(dialog.getByRole("button", { name: "Remote files", exact: true })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Local files", exact: true })).toBeVisible();
  await expect(dialog.getByRole("region", { name: "After Fetch", exact: true })).toBeVisible();
});

test("mobile Fetch keeps the selection editable while its plan is checked", async ({ page }) => {
  await mockRemoteSource(page, () => undefined);
  let held = false;
  await page.route("**/api/remote-sources/1/works/RJ00000051/fetch-plan", async (route) => {
    // The plan with the local file never answers, so only the later selection can be ready.
    const { localPaths = [] } = route.request().postDataJSON() as { localPaths?: string[] };
    if (localPaths.length > 0) held = true;
    else await route.fallback();
  });
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByTitle("Fetch").click();
  const dialog = page.getByRole("dialog", { name: "Fetch selection", exact: true });
  await dialog.getByRole("button", { name: /^Also copy local files/ }).click();
  await dialog.getByRole("checkbox", { name: "Select local.txt", exact: true }).click();
  await expect.poll(() => held).toBe(true);
  await expect(dialog.getByRole("button", { name: "Checking files", exact: true })).toBeDisabled();
  await dialog.getByRole("checkbox", { name: "Select local.txt", exact: true }).click();
  await expect(dialog.getByRole("button", { name: "Fetch 1 file", exact: true })).toBeEnabled();
});

test("Fetch says which other edition of the work the library already has", async ({ page }) => {
  await mockRemoteSource(page, () => undefined, { originInLibrary: true });
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByTitle("Fetch").click();
  const notice = page.getByRole("region", { name: "Already in your library: Japanese", exact: true });
  await expect(notice).toBeInViewport({ ratio: 1 });
  await expect(notice).toContainText("Existing/RJ00000050");
  await expect(notice).toContainText("The existing folder does not change.");
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(notice).toBeInViewport({ ratio: 1 });
});

test("mobile Fetch preserves reviewed choices after an unconfirmed submission and retries the same request", async ({
  page,
}) => {
  const submissions: Record<string, unknown>[] = [];
  await mockRemoteSource(page, () => undefined, { conflict: true });
  await page.route("**/api/remote-sources/1/works/RJ00000051/fetch", async (route) => {
    expect(route.request().method()).toBe("POST");
    submissions.push(route.request().postDataJSON());
    if (submissions.length === 1) {
      await route.fulfill({
        status: 503,
        json: { error: "Submission unavailable", code: "unavailable", retryable: true } satisfies ApiErrorBody,
      });
      return;
    }
    await route.fulfill({
      status: 202,
      json: {
        runId: 92,
        jobId: 93,
        workId: 11,
        primaryCode: "RJ00000051",
        status: "queued",
        saveRoot: "example_remote/RJ/000/RJ00000051",
        savedFiles: 0,
        skippedFiles: 0,
        cachedFiles: 0,
        promotedFiles: 0,
        plan: { total: 1, skipExisting: 0, cacheHit: 0, cacheDownload: 1, promote: 1, conflict: 0 },
        requestId: String(submissions[submissions.length - 1].requestId ?? ""),
        deduplicated: false,
      } satisfies RemoteWorkSaveResult,
    });
  });
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByTitle("Fetch").click();
  await expect(page.getByRole("button", { name: "Resolve 1 conflict first", exact: true })).toBeVisible();
  const conflict = page.getByRole("radiogroup", { name: "Conflict action: track.mp3", exact: true });
  await expect(page.getByText("A file of a different size is already at this path.", { exact: true })).toBeVisible();
  const destination = page.getByRole("dialog", { name: "After Fetch", exact: true });
  const openDestination = () => page.getByRole("button", { name: /^Publish target/ }).click();
  await openDestination();
  await destination.getByLabel("Remote source").selectOption("2");
  await page.keyboard.press("Escape");
  await expect(destination).toHaveCount(0);
  await conflict.getByRole("radio", { name: "Keep both", exact: true }).check();
  const publish = page.getByRole("button", { name: "Fetch 1 file", exact: true });
  await publish.click();
  await expect(
    page.getByText(
      "Fetch submission could not be confirmed. It may still be running; check Workflows or retry this selection.",
      { exact: true },
    ),
  ).toBeVisible();
  expect(submissions).toHaveLength(1);
  expect(submissions[0]).toMatchObject({
    paths: ["track.mp3"],
    localPaths: [],
    targetRoot: "example_remote/RJ/000/RJ00000051",
    decisions: [{ itemKey: "remote:track.mp3", sourceId: 2, resolution: "keep_both" }],
  });
  expect(submissions[0].requestId).toEqual(expect.any(String));
  expect((submissions[0].requestId as string).trim()).not.toBe("");
  await expect(conflict.getByRole("radio", { name: "Keep both", exact: true })).toBeChecked();
  await openDestination();
  await expect(destination.getByText("track (mirror).mp3", { exact: true })).toBeVisible();
  await expect(destination.getByLabel("Remote source")).toHaveValue("2");
  await page.keyboard.press("Escape");
  await expect(destination).toHaveCount(0);

  await publish.click();
  await expect(page.getByText("Fetch queued for RJ00000051 as workflow run #92.", { exact: true })).toBeVisible();
  expect(submissions).toHaveLength(2);
  expect(submissions[1]).toEqual(submissions[0]);
  await expect(publish).toHaveCount(0);
});

test("mobile Fetch reviews an unclaimed destination folder before publishing", async ({ page }) => {
  await mockRemoteSource(page, () => undefined, { fetchRootConflict: true });
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByTitle("Fetch").click();

  const warning = page.getByRole("alert");
  await expect(warning).toContainText("Fetch folder requires review");
  await expect(warning).toContainText("example_remote");
  await expect(warning).toContainText("Do not use it for manually managed works");
  await expect(page.getByRole("button", { name: "Fetch folder requires review", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Fetch \d/ })).toHaveCount(0);
});

const localPresence: SourcePresenceItem = {
  type: "local",
  availability: "available",
  fileSourceId: 1,
  fileSourceCode: "local",
  fileSourceName: "Local",
  sourceUrl: work.primaryCode,
};

function localRootFolder(id: number): WorkFolderLocation {
  return {
    id,
    workId: work.id,
    fileSourceId: 1,
    rootPath: work.primaryCode,
    role: "external",
    state: "active",
    availability: "available",
    primary: true,
  };
}

test("local Delete selects by location, summarizes the selection, and requires two confirmations", async ({ page }) => {
  const cleanupBodies: Record<string, unknown>[] = [];
  let mediaRequests = 0;
  const mediaItems: MediaItem[] = [
    {
      id: 1,
      parentId: null,
      kind: "audio",
      title: "track.mp3",
      discNo: null,
      trackNo: 1,
      durationSeconds: 10,
      sizeBytes: 12,
      fingerprint: "test-track",
      progress: null,
      locations: [
        {
          id: 1,
          fileSourceId: 1,
          fileSourceCode: "local",
          fileSourceName: "Local",
          locationType: "local",
          path: "RJ00000000/track.mp3",
          streamUrl: "/api/media/1/stream",
          downloadUrl: "",
          remoteHash: "",
          sizeBytes: 12,
          durationSeconds: 10,
          availability: "available",
          lastCheckedAt: null,
        },
        {
          id: 2,
          fileSourceId: 1,
          fileSourceCode: "local",
          fileSourceName: "Local",
          locationType: "cache",
          path: "local/RJ00000000/track.mp3",
          streamUrl: "/api/media/2/stream",
          downloadUrl: "",
          remoteHash: "",
          sizeBytes: 12,
          durationSeconds: 10,
          availability: "available",
          lastCheckedAt: null,
        },
      ],
    },
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, (body) => cleanupBodies.push(body), {
    // A manager of local files gets the deletion list when the work has no folder for the workspace.
    authenticated: true,
    permissions: ["library:read", "playback:use", "downloads:manage"],
    work: { ...work, sourcePresence: [localPresence] },
    onMediaRequest: () => {
      mediaRequests += 1;
    },
  });
  await page.goto("/");
  await page.getByText("Tagged mobile work", { exact: true }).click();
  await runSourceAction(page, "Manage files");

  const localCopy = page.getByRole("button", { name: "Local copy of track.mp3", exact: true });
  await expect(localCopy).toBeVisible();
  await expect(page.getByRole("button", { name: "Review file deletion" })).toBeDisabled();
  // Selections by location, format, and identical content wait behind Quick select.
  await expect(page.getByLabel("Include Cache", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Quick select" }).click();
  await page.getByLabel("Include Cache", { exact: true }).click();
  await expect(page.getByRole("button", { name: "Cache copy of track.mp3", exact: true })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(page.getByText(/^1 selected \/ 2 deletable/)).toBeVisible();
  await localCopy.click();
  await expect(page.getByText(/^2 selected \/ 2 deletable/)).toBeVisible();

  await page.getByRole("button", { name: "Review file deletion" }).click();
  const confirmation = page.getByRole("dialog", { name: "Delete 2 files?" });
  const deleteFiles = confirmation.getByRole("button", { name: "Delete files", exact: true });
  // Accepting that the files are gone turns on the deletion.
  await expect(deleteFiles).toBeDisabled();
  await confirmation.getByRole("checkbox", { name: "I understand this cannot be undone" }).click();
  const mediaRequestsBeforeDelete = mediaRequests;
  await deleteFiles.click();
  await expect.poll(() => cleanupBodies).toHaveLength(1);
  // A finished deletion reloads the detail's files in place.
  await expect.poll(() => mediaRequests).toBeGreaterThan(mediaRequestsBeforeDelete);
  await expect(page.getByRole("heading", { name: work.title, exact: true })).toBeVisible();
  expect(cleanupBodies[0]).toEqual({
    mode: "files_only",
    targets: [
      { kind: "cache", locationId: 2 },
      { kind: "local", locationId: 1 },
    ],
  });
});

test("@desktop work detail leads with Play and lists the local files entries in Source info", async ({ page }) => {
  const mediaItems = [mediaFixture(1, "track.mp3", `${work.primaryCode}/track.mp3`, "audio")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, {
    authenticated: true,
    permissions: rolePermissions.admin,
    work: { ...work, sourcePresence: [localPresence] },
    detailLocalFolders: [localRootFolder(103)],
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();

  // One primary action leads the Hero, with Metadata beside the personal actions.
  const heroActions = page.getByTestId("hero-actions");
  await expect(heroActions.getByRole("button", { name: "Edit metadata", exact: true })).toBeVisible();
  await expect(heroActions.getByRole("button", { name: "Manage files", exact: true })).toHaveCount(0);
  const actions = sourceActionList(page);
  for (const name of ["Manage files", "Manage lyrics", "Edit display names", "Translate with AI"]) {
    await expect(actions.getByRole("button", { name, exact: true })).toBeVisible();
  }
  await heroActions.getByRole("button", { name: "Play this work", exact: true }).click();
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
});

test("a listener sees no management entry on a work detail", async ({ page }) => {
  const mediaItems = [mediaFixture(1, "track.mp3", `${work.primaryCode}/track.mp3`, "audio")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, undefined, {
    authenticated: true,
    permissions: rolePermissions.user,
    work: { ...work, sourcePresence: [localPresence] },
    detailLocalFolders: [localRootFolder(103)],
  });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();

  const heroActions = page.getByTestId("hero-actions");
  await expect(heroActions.getByRole("button", { name: "Play this work", exact: true })).toBeVisible();
  await expect(heroActions.getByRole("button", { name: "Edit metadata", exact: true })).toHaveCount(0);
  await showWorkDetailTab(page, "Info");
  await expect(sourceActionList(page)).toHaveCount(0);
});

test("a work with nothing to play says why in place of Play", async ({ page }) => {
  await mockApplication(page, undefined, false, 1, 0, [
    mediaFixture(1, "notes.txt", `${work.primaryCode}/notes.txt`, "text"),
  ]);
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();

  const heroActions = page.getByTestId("hero-actions");
  await expect(heroActions.getByRole("status")).toHaveText("No audio or video to play");
  await expect(heroActions.getByRole("button", { name: "Play this work", exact: true })).toHaveCount(0);
});

test("@desktop Manage files lists the work's other places and applies the reviewed folder", async ({ page }) => {
  const applied: Record<string, unknown>[] = [];
  const refreshes: unknown[] = [];
  const localFile = (id: number, name: string): MediaItem => ({
    id,
    parentId: null,
    kind: "audio",
    title: name,
    discNo: null,
    trackNo: id,
    durationSeconds: 10,
    sizeBytes: 12,
    fingerprint: `test-${id}`,
    progress: null,
    locations: [
      {
        id,
        fileSourceId: 1,
        fileSourceCode: "local",
        fileSourceName: "Local",
        locationType: "local",
        path: `${work.primaryCode}/${name}`,
        streamUrl: `/api/media/${id}/stream`,
        downloadUrl: "",
        remoteHash: "",
        sizeBytes: 12,
        durationSeconds: 10,
        availability: "available",
        lastCheckedAt: null,
      },
    ],
  });
  await mockApplication(
    page,
    undefined,
    false,
    1,
    0,
    [localFile(1, "track.mp3"), localFile(3, "extra.mp3")],
    undefined,
    {
      work: { ...work, sourcePresence: [localPresence] },
      detailLocalFolders: [localRootFolder(104)],
      authenticated: true,
      permissions: rolePermissions.admin,
      onLocalRefresh: (body) => refreshes.push(body),
    },
  );
  await page.route(`**/api/works/${work.id}/folder-edit/sources`, (route) =>
    route.fulfill({
      json: {
        workId: work.id,
        primaryCode: work.primaryCode,
        warnings: [],
        editions: [
          {
            workId: work.id,
            primaryCode: work.primaryCode,
            title: work.title,
            metadataLanguage: "JPN",
            editionLabel: "",
            translationKind: "origin",
            classificationSource: "",
            makerId: "",
            originMakerId: "",
            origin: true,
            localRoots: [localRootFolder(104)],
            sources: [
              {
                sourceId: 1,
                sourceCode: "example_remote_a",
                displayName: "Example Remote A",
                status: "available",
                remoteId: "",
                primaryCode: work.primaryCode,
                title: work.title,
                coverUrl: "",
                workId: work.id,
                hasRemote: true,
                hasTracked: false,
                hasCache: false,
                hasLocal: true,
                error: "",
                elapsedMs: 0,
              },
            ],
          },
        ],
      },
    }),
  );
  await page.route(`**/api/works/${work.id}/folder-edit`, async (route) => {
    applied.push(route.request().postDataJSON() as Record<string, unknown>);
    await route.fulfill({
      status: 202,
      json: { runId: 41, jobId: 42, workId: work.id, primaryCode: work.primaryCode, status: "queued" },
    });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await runSourceAction(page, "Manage files");

  const editor = page.getByRole("dialog", { name: "Manage files" });
  await expect(
    editor
      .getByRole("complementary", { name: "Other places", exact: true })
      .getByRole("button", { name: /Example Remote A/ }),
  ).toBeVisible();
  const folder = editor.getByRole("region", { name: "This folder", exact: true });
  await expect(folder.getByText("track.mp3", { exact: true })).toBeVisible();
  await expect(folder.getByText("extra.mp3", { exact: true })).toBeVisible();
  // The wide workspace marks only the files the edit changes.
  await expect(folder.getByText("Keep", { exact: true })).toHaveCount(0);
  await expect(editor.getByRole("button", { name: "Apply changes" })).toBeDisabled();
  // The deletions take a column only once the edit deletes something.
  await expect(editor.getByRole("region", { name: "To be deleted", exact: true })).toHaveCount(0);

  // Refresh reads the edited folder from disk again.
  const refresh = editor.getByRole("button", { name: "Refresh", exact: true });
  await refresh.click();
  await expect.poll(() => refreshes).toEqual([{ fileSourceId: 1, folderId: 104 }]);
  await expect(refresh).toBeEnabled();

  // Deleting a file of the edited folder moves it to To be deleted.
  await folder.getByRole("button", { name: "Actions for extra.mp3", exact: true }).click();
  await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
  const pending = editor.getByRole("region", { name: "To be deleted", exact: true });
  await expect(pending.getByText(/^1 file · /)).toBeVisible();
  // A pending change keeps the folder as it was listed until it is applied or undone.
  await expect(refresh).toBeDisabled();
  await expect(pending.getByRole("button", { name: "Keep extra.mp3", exact: true })).toBeVisible();
  await editor.getByRole("button", { name: "Apply changes" }).click();
  const confirmation = page.getByRole("dialog", { name: "Delete 1 file?" });
  await confirmation.getByRole("checkbox", { name: "I understand this cannot be undone" }).click();
  await confirmation.getByRole("button", { name: "Delete files", exact: true }).click();

  await expect.poll(() => applied).toHaveLength(1);
  expect(applied[0]).toEqual({
    folderId: 104,
    additions: [],
    removeLocationIds: [3],
    decisions: [],
    requestId: expect.stringMatching(/^edit:/),
  });
  await expect(editor).toBeHidden();
  await expect(page.getByText("Files updated in workflow #41.", { exact: true })).toBeVisible();
});

test("@desktop Manage lyrics resolves a lyrics conflict in place of deleting the file first", async ({ page }) => {
  const plans: Record<string, unknown>[] = [];
  const applied: Record<string, unknown>[] = [];
  const localFile = (id: number, kind: string, name: string): MediaItem => ({
    id,
    parentId: null,
    kind,
    title: name,
    discNo: null,
    trackNo: kind === "audio" ? id : null,
    durationSeconds: kind === "audio" ? 10 : null,
    sizeBytes: 12,
    fingerprint: `test-${id}`,
    progress: null,
    locations: [
      {
        id,
        fileSourceId: 1,
        fileSourceCode: "local",
        fileSourceName: "Local",
        locationType: "local",
        path: `${work.primaryCode}/${name}`,
        streamUrl: kind === "audio" ? `/api/media/${id}/stream` : "",
        downloadUrl: "",
        remoteHash: "",
        sizeBytes: 12,
        durationSeconds: kind === "audio" ? 10 : null,
        availability: "available",
        lastCheckedAt: null,
      },
    ],
  });
  await mockApplication(
    page,
    undefined,
    false,
    1,
    0,
    [
      localFile(1, "audio", "track.mp3"),
      localFile(2, "text", "track.mp3.vtt"),
      localFile(3, "text", "lyrics_kikoto/ja/track.mp3.vtt"),
    ],
    undefined,
    {
      work: { ...work, sourcePresence: [localPresence] },
      detailLocalFolders: [localRootFolder(104)],
      authenticated: true,
      permissions: rolePermissions.admin,
    },
  );
  await page.route(`**/api/works/${work.id}/folder-edit/sources`, (route) =>
    route.fulfill({
      json: {
        workId: work.id,
        primaryCode: work.primaryCode,
        warnings: [],
        editions: [
          {
            workId: work.id,
            primaryCode: work.primaryCode,
            title: work.title,
            metadataLanguage: "JPN",
            editionLabel: "",
            origin: true,
            localRoots: [localRootFolder(104)],
            sources: [],
          },
        ],
      },
    }),
  );
  await page.route(`**/api/works/${work.id}/lyrics-edit/plan`, async (route) => {
    const request = route.request().postDataJSON() as { decisions: { resolution: string }[] };
    plans.push(request);
    const replace = request.decisions.some((decision) => decision.resolution === "replace");
    const target = `${work.primaryCode}/lyrics_kikoto/ja/track.mp3.vtt`;
    await route.fulfill({
      json: {
        workId: work.id,
        folderId: 104,
        saveRoot: work.primaryCode,
        removals: [],
        summary: {
          add: replace ? 1 : 0,
          move: replace ? 1 : 0,
          copy: 0,
          download: 0,
          skip: 0,
          conflict: replace ? 0 : 1,
          remove: 0,
        },
        items: [
          {
            itemKey: "folder:track.mp3.vtt",
            path: "track.mp3.vtt",
            kind: "text",
            sizeBytes: 12,
            sourceKind: "folder",
            action: replace ? "move_local" : "conflict",
            status: replace ? "replace_target" : "target_conflict",
            sourcePath: "",
            localSourcePath: `${work.primaryCode}/track.mp3.vtt`,
            cachePath: "",
            targetPath: target,
            mediaItemId: 0,
            localPaths: [],
            targetExists: true,
            targetConflict: !replace,
            targetConflictReason: replace ? "" : "a different file with this name is already there",
            targetConflictCode: replace ? undefined : "different_file",
            targetSizeBytes: 12,
            originalTargetPath: target,
            resolution: replace ? "replace" : "auto",
            remoteSourceId: 0,
            remoteSourceCode: "",
            remoteSourceName: "",
            remotePath: "",
            sourceOptions: [],
            language: "ja-jp",
          },
        ],
      },
    });
  });
  await page.route(`**/api/works/${work.id}/lyrics-edit`, async (route) => {
    applied.push(route.request().postDataJSON() as Record<string, unknown>);
    await route.fulfill({
      json: {
        workId: work.id,
        saveRoot: work.primaryCode,
        moved: 1,
        copied: 0,
        downloaded: 0,
        removed: 0,
        skipped: 0,
        assigned: 1,
      },
    });
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await runSourceAction(page, "Manage files");

  // The workspace marks Kikoto's lyrics folder and sends the folder's other lyrics to Manage lyrics.
  const folder = page.getByRole("dialog", { name: "Manage files" }).getByRole("region", { name: "This folder" });
  await expect(folder.getByText("Lyrics managed by Kikoto", { exact: true })).toBeVisible();
  await expect(folder.getByText("1 lyrics file Kikoto does not manage", { exact: true })).toBeVisible();
  await folder.getByRole("button", { name: "Open in Manage lyrics", exact: true }).click();
  const lyrics = page.getByRole("dialog", { name: "Manage lyrics" });
  await expect(lyrics.getByRole("tab", { name: /Lyrics files/ })).toHaveAttribute("aria-selected", "true");
  await expect(lyrics.getByRole("button", { name: /Other lyrics in this folder/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await lyrics.getByRole("checkbox", { name: "Select track.mp3.vtt", exact: true }).click();

  // The work's own files are copied by default; this edit moves them instead.
  const folderMode = lyrics.getByRole("combobox", { name: "The work's own files" });
  await expect(folderMode).toContainText("Copy into lyrics_kikoto");
  await folderMode.click();
  await page.getByRole("option", { name: "Move into lyrics_kikoto" }).click();

  // The language is the manager's statement, so nothing is previewed before it is chosen.
  const apply = lyrics.getByRole("button", { name: "Apply changes" });
  await expect(lyrics.getByText("Choose the language of the selected lyrics")).toBeVisible();
  await expect(apply).toBeDisabled();
  expect(plans).toHaveLength(0);
  await lyrics.getByRole("combobox", { name: "Language of these lyrics" }).click();
  await page.getByRole("option", { name: "Japanese" }).click();

  // The file the managed lyrics already hold is a conflict to decide here, not a file to delete first.
  await expect(lyrics.getByText("Conflicts to resolve: 1")).toBeVisible();
  expect(plans[0]).toEqual({
    folderId: 104,
    additions: [{ kind: "folder", path: "track.mp3.vtt", language: "ja-jp" }],
    removeLocationIds: [],
    decisions: [],
    assignments: [],
    assign: true,
    folderMode: "move",
  });
  await expect(apply).toBeDisabled();
  await lyrics
    .getByRole("region", { name: "Managed lyrics" })
    .getByRole("combobox")
    .selectOption({ label: "Replace the file in the folder" });
  await expect(lyrics.getByText("Ready: add 1, remove 0")).toBeVisible();
  await apply.click();

  await expect.poll(() => applied).toHaveLength(1);
  expect(applied[0]).toEqual({
    folderId: 104,
    additions: [{ kind: "folder", path: "track.mp3.vtt", language: "ja-jp" }],
    removeLocationIds: [],
    decisions: [
      {
        itemKey: "folder:track.mp3.vtt",
        sourceId: 0,
        resolution: "replace",
        targetPath: "lyrics_kikoto/ja/track.mp3.vtt",
      },
    ],
    assignments: [],
    assign: true,
    folderMode: "move",
  });
  await expect(
    page.getByText("Lyrics updated: 1 added, 0 deleted. Tracks assigned: 1.", { exact: true }),
  ).toBeVisible();
});

test("Manage files deletes a whole folder and keeps the work", async ({ page }) => {
  const cleanupBodies: Record<string, unknown>[] = [];
  const mediaItems = [mediaFixture(1, "track.mp3", `${work.primaryCode}/track.mp3`, "audio")];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, (body) => cleanupBodies.push(body), {
    authenticated: true,
    // Without sources:write the viewer cannot forget the work, so there is nothing to choose.
    permissions: ["library:read", "playback:use", "downloads:manage"],
    work: { ...work, sourcePresence: [localPresence] },
    detailLocalFolders: [localRootFolder(102)],
  });

  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await runSourceAction(page, "Manage files");
  await page
    .getByRole("dialog", { name: "Manage files" })
    .getByRole("button", { name: "More folder actions", exact: true })
    .click();
  await page.getByRole("menuitem", { name: "Delete folder", exact: true }).click();

  const confirmation = page.getByRole("dialog", { name: "Delete this folder?" });
  await expect(confirmation.getByText(/The work keeps its metadata/)).toBeVisible();
  await expect(confirmation.getByRole("radio")).toHaveCount(0);
  await confirmation.getByRole("checkbox", { name: "I understand this cannot be undone" }).click();
  await confirmation.getByRole("button", { name: "Delete folder", exact: true }).click();

  await expect.poll(() => cleanupBodies).toHaveLength(1);
  expect(cleanupBodies[0]).toEqual({
    mode: "files_only",
    targets: [
      { kind: "local", locationId: 1 },
      { kind: "local_root", locationId: 1, folderId: 102, expectedPath: work.primaryCode },
    ],
  });
  await expect(page.getByRole("heading", { name: work.title, exact: true })).toBeVisible();
});

test("Manage files forgets a work with its whole folder", async ({ page }) => {
  const cleanupBodies: Record<string, unknown>[] = [];
  const mediaItems: MediaItem[] = [
    {
      id: 1,
      parentId: null,
      kind: "audio",
      title: "track.mp3",
      discNo: null,
      trackNo: 1,
      durationSeconds: 10,
      sizeBytes: 12,
      fingerprint: "forget-work-track",
      progress: null,
      locations: [
        {
          id: 1,
          fileSourceId: 1,
          fileSourceCode: "local",
          fileSourceName: "Local",
          locationType: "local",
          path: `${work.primaryCode}/track.mp3`,
          streamUrl: "/api/media/1/stream",
          downloadUrl: "",
          remoteHash: "",
          sizeBytes: 12,
          durationSeconds: 10,
          availability: "available",
          lastCheckedAt: null,
        },
      ],
    },
  ];
  await mockApplication(page, undefined, false, 1, 0, mediaItems, (body) => cleanupBodies.push(body), {
    authenticated: true,
    permissions: ["library:read", "playback:use", "downloads:manage", "sources:write"],
    work: { ...work, sourcePresence: [localPresence] },
    detailLocalFolders: [localRootFolder(102)],
    cleanupRunSummary: { mode: "files_and_forget_work", work_forgotten: true, forgotten_family_count: 1 },
  });

  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await runSourceAction(page, "Manage files");

  // On a phone the deletions have a view once there are any, and the folder's actions wait in one menu.
  const editor = page.getByRole("dialog", { name: "Manage files" });
  const deletions = editor.getByRole("button", { name: /^To delete/ });
  const folderActions = editor.getByRole("button", { name: "More folder actions", exact: true });
  const keepTrack = editor.getByRole("checkbox", { name: /track\.mp3/ });
  await expect(keepTrack).toBeChecked();
  await expect(deletions).toHaveCount(0);
  await keepTrack.click();
  await expect(deletions).toBeVisible();
  await folderActions.click();
  await expect(page.getByRole("menuitem", { name: /^Refresh/ })).toBeDisabled();
  await page.keyboard.press("Escape");
  await editor.getByRole("button", { name: "Undo all changes", exact: true }).click();
  await expect(deletions).toHaveCount(0);

  // Deleting the folder keeps the work unless forgetting it is chosen.
  await folderActions.click();
  await page.getByRole("menuitem", { name: "Delete folder", exact: true }).click();
  const confirmation = page.getByRole("dialog", { name: "Delete this folder?" });
  const accept = confirmation.getByRole("checkbox", { name: "I understand this cannot be undone" });
  await expect(confirmation.getByRole("radio", { name: /^Keep the work's metadata/ })).toBeChecked();
  await accept.click();
  // What was accepted for the files does not carry over to the work.
  await confirmation.getByRole("radio", { name: /^Forget the work's metadata/ }).check();
  await expect(accept).not.toBeChecked();
  await expect(confirmation.getByRole("button", { name: "Delete and forget", exact: true })).toBeDisabled();
  await accept.click();
  await confirmation.getByRole("button", { name: "Delete and forget", exact: true }).click();

  await expect.poll(() => cleanupBodies).toHaveLength(1);
  // A forgotten work has no detail left, so the page returns to where it was opened from.
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByTestId("detail-hero")).toHaveCount(0);
  expect(cleanupBodies[0]).toEqual({
    mode: "files_and_forget_work",
    targets: [
      { kind: "local", locationId: 1 },
      { kind: "local_root", locationId: 1, folderId: 102, expectedPath: work.primaryCode },
    ],
  });
});

test("work detail preserves Local and Tracked entry intent while keeping every remote source tab", async ({ page }) => {
  let sourceChecks = 0;
  const cleanupBodies: Record<string, unknown>[] = [];
  const trackedPresences: SourcePresenceItem[] = [
    {
      type: "tracked",
      availability: "available",
      fileSourceId: 7,
      fileSourceCode: "remote_a",
      fileSourceName: "Remote A",
      remoteCode: work.primaryCode,
    },
    {
      type: "tracked",
      availability: "available",
      fileSourceId: 8,
      fileSourceCode: "remote_b",
      fileSourceName: "Remote B",
      remoteCode: work.primaryCode,
    },
  ];
  const trackedWork: Work = { ...work, availability: ["local", "tracked"], sourcePresence: trackedPresences };
  const mediaItems: MediaItem[] = [
    {
      id: 1,
      parentId: null,
      kind: "audio",
      title: "track.mp3",
      discNo: null,
      trackNo: 1,
      durationSeconds: 10,
      sizeBytes: 12,
      fingerprint: "source-tab-track",
      progress: null,
      locations: [
        {
          id: 1,
          fileSourceId: 9,
          fileSourceCode: "local",
          fileSourceName: "Local",
          locationType: "local",
          path: `${work.primaryCode}/track.mp3`,
          streamUrl: "/api/media/1/stream",
          downloadUrl: "",
          remoteHash: "",
          sizeBytes: 12,
          durationSeconds: 10,
          availability: "available",
          lastCheckedAt: null,
        },
        {
          id: 2,
          fileSourceId: 7,
          fileSourceCode: "remote_a",
          fileSourceName: "Remote A",
          locationType: "cache",
          path: `remote_a/${work.primaryCode}/track.mp3`,
          streamUrl: "/api/media/2/stream",
          downloadUrl: "",
          remoteHash: "hash",
          sizeBytes: 12,
          durationSeconds: 10,
          availability: "available",
          lastCheckedAt: null,
        },
        {
          id: 3,
          fileSourceId: 7,
          fileSourceCode: "remote_a",
          fileSourceName: "Remote A",
          locationType: "remote_stream",
          path: "track.mp3",
          streamUrl: "/remote/track.mp3",
          downloadUrl: "/remote/track.mp3",
          remoteHash: "hash",
          sizeBytes: 12,
          durationSeconds: 10,
          availability: "available",
          lastCheckedAt: null,
        },
      ],
    },
  ];
  const availability: SourceAvailabilityResponse = {
    workCode: work.primaryCode,
    checkedAt: "2026-07-13T00:00:00Z",
    sources: [
      {
        sourceId: 7,
        sourceCode: "remote_a",
        displayName: "Remote A",
        status: "available",
        remoteId: "1",
        primaryCode: work.primaryCode,
        title: work.title,
        coverUrl: "",
        workId: 1,
        hasRemote: true,
        hasTracked: true,
        hasCache: false,
        hasLocal: true,
        error: "",
        elapsedMs: 1,
      },
      {
        sourceId: 8,
        sourceCode: "remote_b",
        displayName: "Remote B",
        status: "not_found",
        remoteId: "",
        primaryCode: work.primaryCode,
        title: "",
        coverUrl: "",
        workId: 1,
        hasRemote: false,
        hasTracked: true,
        hasCache: false,
        hasLocal: true,
        error: "",
        elapsedMs: 1,
      },
    ],
  };
  await mockApplication(page, undefined, false, 1, 0, mediaItems, (body) => cleanupBodies.push(body), {
    // Each source action shows only to an account allowed to run it: Untrack and
    // Check sources need remote:track, Fetch remote:fetch and metadata:sync, and
    // Manage files and Manage cache downloads:manage.
    authenticated: true,
    permissions: rolePermissions.admin,
    work: trackedWork,
    librarySources: [
      {
        id: 7,
        code: "remote_a",
        displayName: "Remote A",
        sourceType: "kikoeru_compatible",
        enabled: true,
      },
      {
        id: 8,
        code: "remote_b",
        displayName: "Remote B",
        sourceType: "kikoeru_compatible",
        enabled: true,
      },
    ] satisfies LibrarySource[],
    sourceAvailability: availability,
    remoteDetail: remoteWorkDetailFixture({
      sourceId: 7,
      sourceCode: "remote_a",
      sourceName: "Remote A",
      remoteId: "1",
      primaryCode: work.primaryCode,
      remoteCode: work.primaryCode,
      title: work.title,
      circle: work.circle,
      rating: 4.5,
      sales: 10,
      releaseDate: work.releaseDate ?? "",
      durationSeconds: 10,
      importStatus: "tracked",
      workId: 1,
    }),
    onSourceCheck: () => {
      sourceChecks += 1;
    },
  });

  await page.goto("/");
  await page.getByText(work.title, { exact: true }).click();
  await expect(page).toHaveURL(/view=local/);
  // The two tracked file sources are listed under one Tracked group.
  let sources = await openDetailSources(page);
  const trackedSources = () => sources.getByRole("group", { name: "Tracked sources", exact: true });
  await expect(sources.locator('button[title="Local: Local files available"]')).toHaveAttribute("aria-checked", "true");
  await expect(trackedSources().getByRole("radio")).toHaveCount(2);
  await expect(sources.locator('button[title="Remote A: Available"]')).toBeVisible();
  await expect(sources.locator('button[title="Remote B: Not found"]')).toBeVisible();
  await closeDetailSources(page);
  // The Hero holds no source actions; the local source lists Manage files in Source info.
  await expect(page.getByTestId("hero-actions").getByRole("button", { name: /Source actions for/ })).toHaveCount(0);
  let actions = await openSourceActions(page);
  await expect(actions.scope.getByRole(actions.role, { name: "Manage files", exact: true })).toBeVisible();

  await selectDetailSource(page, "Remote A: Available");
  actions = await openSourceActions(page);
  await expect(actions.scope.getByRole(actions.role, { name: /^Track/ })).toBeDisabled();
  await expect(actions.scope.getByRole(actions.role, { name: /^Untrack/ })).toBeVisible();
  await expect(actions.scope.getByRole(actions.role, { name: "Fetch", exact: true })).toBeVisible();
  await expect(actions.scope.getByRole(actions.role, { name: "Manage files", exact: true })).toHaveCount(0);
  sources = await openDetailSources(page);
  await trackedSources()
    .getByRole("radio", { name: /Remote A/ })
    .click();
  await expect(page.getByText("Browsing the tracked directory forked from Remote A.", { exact: true })).toBeVisible();
  sources = await openDetailSources(page);
  await trackedSources()
    .getByRole("radio", { name: /Remote B/ })
    .click();
  await expect(sources).toHaveCount(0);
  await expect(page).toHaveURL(/view=tracked&trackedSource=8/);
  await expect(
    page.getByText("Remote B is tracked, but its directory has not been forked.", { exact: true }),
  ).toBeVisible();
  sources = await openDetailSources(page);
  await expect(trackedSources().getByRole("radio", { name: /Remote B/ })).toHaveAttribute("aria-checked", "true");
  await trackedSources()
    .getByRole("radio", { name: /Remote A/ })
    .click();
  await expect(page).toHaveURL(/view=tracked&trackedSource=7/);
  actions = await openSourceActions(page);
  await expect(actions.scope.getByText("Switch fork", { exact: true })).toBeVisible();
  await expect(actions.scope.getByRole(actions.role, { name: /^Untrack/ })).toBeVisible();
  await expect(actions.scope.getByRole(actions.role, { name: /Manage cache/ })).toBeVisible();
  sources = await openDetailSources(page);
  await sources.getByRole("button", { name: /^Check sources/ }).click();
  await expect.poll(() => sourceChecks).toBe(1);

  await page.getByRole("main").getByRole("button", { name: "Library", exact: true }).click();
  await selectLibrarySource(page, "Tracked");
  await page.getByText(work.title, { exact: true }).click();
  await expect(page).toHaveURL(/view=tracked/);
  sources = await openDetailSources(page);
  await expect(trackedSources().getByRole("radio", { checked: true })).toHaveCount(1);
  await expect(sources.locator('button[title="Remote A: Available"]')).toBeVisible();
  await closeDetailSources(page);
  await runSourceAction(page, /Manage cache/);
  await page.getByRole("checkbox", { name: "Select all", exact: true }).click();
  await expect(page.getByText(/^1 selected \/ 1 deletable/)).toBeVisible();
  await page.getByRole("button", { name: "Review file deletion" }).click();
  await page.getByRole("checkbox", { name: "I understand this cannot be undone" }).click();
  await page.getByRole("button", { name: "Delete files", exact: true }).click();
  await expect.poll(() => cleanupBodies).toHaveLength(1);
  expect(cleanupBodies[0]).toEqual({ mode: "files_only", targets: [{ kind: "cache", locationId: 2 }] });
});

test("tracked library cards confirm Untrack in an anchored popover", async ({ page }) => {
  const untrackRequests: Array<{ workId: number; sourceId: number }> = [];
  await mockApplication(page, undefined, false, 1, 0, [], undefined, {
    // Untrack and Check sources need a signed-in account with remote:track.
    authenticated: true,
    permissions: rolePermissions.contributor,
    work: {
      ...work,
      availability: ["tracked", "remote"],
      sourcePresence: [
        {
          type: "tracked",
          availability: "available",
          workId: 12,
          fileSourceId: 7,
          fileSourceCode: "remote_a",
          fileSourceName: "Remote A",
          remoteCode: work.primaryCode,
        },
      ],
    },
    onUntrack: (workId, sourceId) => untrackRequests.push({ workId, sourceId }),
  });
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Tracked");

  const untrackTrigger = page.getByRole("button", { name: "Untrack", exact: true });
  await untrackTrigger.click();
  await expect(page.getByText("Untrack source?", { exact: true })).toBeVisible();
  expect(untrackRequests).toHaveLength(0);

  await page.getByRole("button", { name: "Untrack Remote A", exact: true }).click();
  await expect.poll(() => untrackRequests).toEqual([{ workId: 12, sourceId: 7 }]);
  await expect(page.getByText(`Untracked ${work.primaryCode} from Remote A.`, { exact: true })).toBeVisible();
});

test("anonymous Fetch opens login before loading remote detail or a fetch plan", async ({ page }) => {
  const preparationRequests: string[] = [];
  page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    if (/\/api\/remote-sources\/1\/works\/[^/]+/.test(path)) preparationRequests.push(path);
  });
  await mockRemoteSource(page, () => undefined, { authenticated: false });
  await showFullWorkCards(page);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await expect(page.getByText("Remote Japanese work", { exact: true })).toBeVisible();
  await page.getByTitle("Fetch").click();

  await expect(page.getByRole("heading", { name: "Sign in to Kikoto" })).toBeVisible();
  expect(preparationRequests).toEqual([]);
});

test("remote-only work uses the shared mobile detail shell without becoming persisted", async ({ page }) => {
  const trackRequests: string[] = [];
  page.on("request", (request) => {
    if (request.method() === "POST" && new URL(request.url()).pathname.endsWith("/track"))
      trackRequests.push(request.url());
  });
  await mockRemoteSource(page, () => undefined);
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByText("Remote Japanese work", { exact: true }).click();

  await expect.poll(() => new URL(page.url()).searchParams.get("source")).toBe("1");
  expect(new URL(page.url()).searchParams.get("view")).toBeNull();
  await expect(page.getByRole("button", { name: "Info", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Directory", exact: true })).toBeVisible();
  await expect(
    page.getByText("Previewing remote files from Example Remote; temporary playback does not save progress.", {
      exact: true,
    }),
  ).toBeVisible();
  const versionMenu = await openDirectoryEditions(page);
  const versionMenuBox = await versionMenu.boundingBox();
  const viewport = page.viewportSize();
  expect(versionMenuBox).not.toBeNull();
  expect(viewport).not.toBeNull();
  expect(versionMenuBox!.x).toBeGreaterThanOrEqual(0);
  expect(versionMenuBox!.x + versionMenuBox!.width).toBeLessThanOrEqual(viewport!.width);
  await expect(versionMenu.getByRole("group", { name: "Japanese versions" })).toBeVisible();
  const englishCodes = versionMenu.getByRole("menu", { name: "English DLsite codes", exact: true });
  await englishCodes.getByRole("menuitemradio", { name: "RJ00000053 Official Available", exact: true }).click();
  await page.getByRole("button", { name: "Directory", exact: true }).click();
  await expect(page.getByText("english.mp3", { exact: true })).toBeVisible();
  expect(trackRequests).toEqual([]);
});

test("a remote-only work pauses and resumes from its detail in any edition the source has", async ({ page }) => {
  await mockRemoteSource(page, () => undefined);
  await page.route("**/api/remote-sources/1/works/*/media?*", (route) =>
    route.fulfill({ status: 200, contentType: "audio/wav", body: silentWav(60) }),
  );
  await page.goto("/RJ00000051?source=1");
  const hero = page.getByTestId("hero-actions");
  const audio = page.locator("audio");
  const position = () => audio.evaluate((element: HTMLAudioElement) => element.currentTime);
  const versionMenu = await openDirectoryEditions(page);
  await versionMenu
    .getByRole("menu", { name: "English DLsite codes", exact: true })
    .getByRole("menuitemradio", { name: "RJ00000053 Official Available", exact: true })
    .click();
  await page.getByRole("button", { name: "Directory", exact: true }).click();
  await expect(page.getByText("english.mp3", { exact: true })).toBeVisible();

  await hero.getByRole("button", { name: "Play this work", exact: true }).click();
  await expect.poll(position).toBeGreaterThan(0);
  await hero.getByRole("button", { name: "Pause this work", exact: true }).click();
  await expect(audio).toHaveJSProperty("paused", true);
  const pausedAt = await position();
  await hero.getByRole("button", { name: "Resume this work", exact: true }).click();
  await expect.poll(position).toBeGreaterThan(pausedAt);
});

test("remote detail Track completes in place and makes the forked Tracked source available", async ({ page }) => {
  const trackControl: RemoteTrackControl = {
    status: "queued",
    trackRequests: [],
    statusRequests: 0,
    untracked: false,
    untrackRequests: [],
  };
  await mockRemoteSource(page, () => undefined, { trackControl });
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByText("Remote Japanese work", { exact: true }).click();
  await expect(page).toHaveURL(/\/RJ00000051\?source=1/);
  const detailURL = page.url();
  // Nothing is tracked yet, so there is no Tracked source to browse.
  const expectTrackedSource = async (title: string | null) => {
    const sources = await openDetailSources(page);
    await expect(sources.locator('button[title="Example Remote: Available"]')).toBeVisible();
    const tracked = sources.locator('button[title^="Tracked:"]');
    if (title) await expect(tracked).toHaveAttribute("title", title);
    else await expect(tracked).toHaveCount(0);
    await closeDetailSources(page);
  };
  await expectTrackedSource(null);

  await runSourceAction(page, "Track");

  await expect.poll(() => trackControl.trackRequests).toHaveLength(1);
  await expect(page.getByText("Track workflow #91 queued.", { exact: true })).toBeVisible();
  expect(page.url()).toBe(detailURL);
  await expectTrackedSource(null);

  trackControl.status = "succeeded";
  await expect(page.getByText("Track workflow #91 completed for RJ00000051.", { exact: true })).toBeVisible();
  expect(page.url()).toBe(detailURL);
  await expectTrackedSource("Tracked: Forked directory available");
  let actions = await openSourceActions(page);
  await expect(actions.scope.getByRole(actions.role, { name: /^Track/ })).toBeDisabled();
  await actions.scope.getByRole(actions.role, { name: /^Untrack/ }).click();
  await expect(actions.scope.getByRole(actions.role, { name: /^Confirm untrack/ })).toBeVisible();
  expect(trackControl.untrackRequests).toHaveLength(0);
  await actions.scope.getByRole(actions.role, { name: /^Confirm untrack/ }).click();
  await expect.poll(() => trackControl.untrackRequests).toHaveLength(1);
  await expect(page.getByText("Untracked RJ00000051 from Example Remote.", { exact: true })).toBeVisible();
  await expectTrackedSource(null);
  actions = await openSourceActions(page);
  await expect(actions.scope.getByRole(actions.role, { name: /^Track/ })).toBeEnabled();
  await expect(actions.scope.getByRole(actions.role, { name: /^Untrack/ })).toHaveCount(0);
});

test("persisted remote result opens the canonical detail with its remote source selected", async ({ page }) => {
  const trackRequests: string[] = [];
  page.on("request", (request) => {
    if (request.method() === "POST" && new URL(request.url()).pathname.endsWith("/track"))
      trackRequests.push(request.url());
  });
  await mockRemoteSource(page, () => undefined, { persisted: true });
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");
  await page.getByText("Remote Japanese work", { exact: true }).click();

  await expect(page).toHaveURL(new RegExp(`/${work.primaryCode}\\?`));
  await expect.poll(() => new URL(page.url()).searchParams.get("view")).toBe("remote");
  expect(new URL(page.url()).searchParams.get("source")).toBe("1");
  expect(new URL(page.url()).searchParams.get("remoteCode")).toBe("RJ00000051");
  const sources = await openDetailSources(page);
  await expect(sources.locator('button[title="Example Remote: Available"]')).toHaveAttribute("aria-checked", "true");
  await closeDetailSources(page);
  await expect(page.getByText("Previewing remote files from Example Remote.", { exact: true })).toBeVisible();
  expect(trackRequests).toEqual([]);
});

test("an OpenList tab shows an unindexed source as empty and an incomplete index as incomplete", async ({ page }) => {
  let index: OpenListIndexSummary = {
    status: "none",
    running: false,
    followUp: false,
    works: 0,
    dirs: { listed: 0, pending: 1, failed: 0 },
    lastCompleteAt: null,
    lastAttemptAt: null,
    stopReason: null,
    cards: null,
  };
  const works: RemoteWork[] = [];
  await mockRemoteSource(page, () => undefined, { role: "user" });
  await page.route("**/api/library-sources", (route) =>
    route.fulfill({
      json: [
        librarySourceFixture({
          id: 1,
          code: "example_remote",
          displayName: "Example Remote",
          sourceType: "openlist",
          catalog: false,
        }),
      ] satisfies LibrarySource[],
    }),
  );
  await page.route("**/api/remote-sources/1/works?*", (route) =>
    route.fulfill({ json: remoteWorksResponseFixture(works, { index, sortApplied: false }) }),
  );
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  // Nothing indexed reads as an empty source, not as a failure.
  await expect(page.getByText("This source has not been indexed yet.", { exact: true })).toBeVisible();
  await expect(page.getByText("Remote source is unavailable", { exact: true })).toHaveCount(0);
  // A reader sees the state but has no way into the index.
  await expect(page.getByRole("button", { name: "Open index", exact: true })).toHaveCount(0);

  index = {
    ...index,
    status: "partial",
    works: 1,
    dirs: { listed: 2, pending: 3, failed: 1 },
    lastAttemptAt: "2026-01-01T00:00:00Z",
  };
  works.push(remoteWorkFixture({ remoteId: "51", primaryCode: "RJ00000051", title: "Indexed remote work" }));
  await page.reload();
  await selectLibrarySource(page, "Example Remote");
  await expect(page.getByText("Indexed remote work", { exact: true })).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: "The index is incomplete" })).toHaveText(
    "The index is incomplete (3 folders not listed, 1 failed). Works in those folders are not shown.",
  );
});

test("an OpenList tab says its cards are filling and retries the ones that failed", async ({ page }) => {
  let phase: "pending" | "failed" | "filled" = "pending";
  const retries: string[] = [];
  await mockRemoteSource(page, () => undefined, { role: "user" });
  await page.route("**/api/library-sources", (route) =>
    route.fulfill({
      json: [
        librarySourceFixture({
          id: 1,
          code: "example_remote",
          displayName: "Example Remote",
          sourceType: "openlist",
          catalog: false,
        }),
      ] satisfies LibrarySource[],
    }),
  );
  await page.route("**/api/remote-sources/1/works?*", (route) => {
    if (new URL(route.request().url()).searchParams.get("retryCards") === "true") {
      retries.push(phase);
      phase = "filled";
    }
    const title = phase === "filled" ? "Described remote work" : "[RJ00000051] Example folder";
    const works = [remoteWorkFixture({ remoteId: "51", primaryCode: "RJ00000051", title })];
    const cardMetadata = {
      pending: { pending: 1, failed: 0 },
      failed: { pending: 0, failed: 1 },
      filled: undefined,
    }[phase];
    return route.fulfill({ json: { ...remoteWorksResponseFixture(works, { sortApplied: false }), cardMetadata } });
  });
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  // A card still showing its folder name reads as on its way.
  await expect(page.getByText("[RJ00000051] Example folder", { exact: true })).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: "Getting details" })).toHaveText(
    "Getting details for 1 work…",
  );
  await expect(page.getByRole("button", { name: "Try again", exact: true })).toHaveCount(0);

  // The page reads itself again and shows a failure with a retry.
  phase = "failed";
  await expect(page.getByText("Details for 1 work could not be loaded.", { exact: true })).toBeVisible({
    timeout: 10_000,
  });
  await page.getByRole("button", { name: "Try again", exact: true }).click();
  await expect(page.getByText("Described remote work", { exact: true })).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: "Details for" })).toHaveCount(0);
  expect(retries).toEqual(["failed"]);
});

test("a source manager opens the OpenList index from the source tab", async ({ page }) => {
  await mockRemoteSource(page, () => undefined);
  await page.route("**/api/library-sources", (route) =>
    route.fulfill({
      json: [
        librarySourceFixture({
          id: 1,
          code: "example_remote",
          displayName: "Example Remote",
          sourceType: "openlist",
          catalog: false,
        }),
      ] satisfies LibrarySource[],
    }),
  );
  const summary: OpenListIndexSummary = {
    status: "none",
    running: false,
    followUp: false,
    works: 0,
    dirs: { listed: 0, pending: 1, failed: 0 },
    lastCompleteAt: null,
    lastAttemptAt: null,
    stopReason: null,
    cards: null,
  };
  await page.route("**/api/remote-sources/1/works?*", (route) =>
    route.fulfill({ json: remoteWorksResponseFixture([], { index: summary, sortApplied: false }) }),
  );
  await page.route("**/api/file-sources/1/openlist-index", (route) =>
    route.fulfill({
      json: {
        ...summary,
        sourceId: 1,
        rootPath: "/works",
        scanDepth: 3,
        run: null,
        refreshBypassesServerCache: null,
      } satisfies OpenListIndexState,
    }),
  );
  await page.route("**/api/file-sources/1/openlist-index/dirs", (route) =>
    route.fulfill({ status: 404, json: { error: "Not found", code: "not_found" } satisfies ApiErrorBody }),
  );
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  await page.getByRole("button", { name: "Open index", exact: true }).click();
  const panel = page.getByRole("dialog", { name: "OpenList index" });
  await expect(panel.getByText("Not indexed yet", { exact: true })).toBeVisible();
  await expect(panel.getByText("The root folder has not been listed yet.", { exact: true })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Index all", exact: true })).toBeEnabled();
});

test("a source manager fills the remaining work cards from the source tab's badge", async ({ page }, testInfo) => {
  await mockRemoteSource(page, () => undefined);
  await page.route("**/api/library-sources", (route) =>
    route.fulfill({
      json: [
        librarySourceFixture({
          id: 1,
          code: "example_remote",
          displayName: "Example Remote",
          sourceType: "openlist",
          catalog: false,
        }),
      ] satisfies LibrarySource[],
    }),
  );
  const cards: OpenListCards = {
    codes: 10,
    described: 2,
    found: 3,
    notFound: 1,
    remaining: 4,
    foundOlderThan: { "30": 3, "90": 2, "180": 0, "365": 0 },
    running: false,
    waiting: false,
    path: "",
    retry: false,
    auto: false,
    cacheCovers: false,
    current: "",
    failed: 0,
    etaSeconds: null,
    secondsPerRequest: 1.5,
    kind: "fill",
    done: 2,
    left: null,
    stopReason: "read_failed",
  };
  const summary: OpenListIndexSummary = {
    status: "complete",
    running: false,
    followUp: false,
    works: 10,
    dirs: { listed: 1, pending: 0, failed: 0 },
    lastCompleteAt: null,
    lastAttemptAt: null,
    stopReason: null,
    cards,
  };
  const state = (next: OpenListCards): OpenListIndexState => ({
    ...summary,
    cards: next,
    sourceId: 1,
    rootPath: "/works",
    scanDepth: 3,
    run: null,
    refreshBypassesServerCache: null,
  });
  await page.route("**/api/remote-sources/1/works?*", (route) =>
    route.fulfill({ json: remoteWorksResponseFixture([], { index: summary, sortApplied: false }) }),
  );
  await page.route("**/api/file-sources/1/openlist-index", (route) => route.fulfill({ json: state(cards) }));
  await page.route("**/api/file-sources/1/openlist-index/dirs*", (route) =>
    route.fulfill({
      json: {
        dir: {
          path: "/works",
          name: "works",
          depth: 0,
          status: "listed",
          running: false,
          errorKind: null,
          listedAt: null,
          attemptedAt: null,
          dirCount: 0,
          workCount: 10,
          subtree: { works: 10, pending: 0, failed: 0 },
          expandable: false,
        },
        children: [],
        cards,
      } satisfies OpenListIndexDirListing,
    }),
  );
  await page.route("**/api/file-sources/1/openlist-index/works*", (route) =>
    route.fulfill({ json: { works: [], total: 0, page: 1, pageSize: 50 } }),
  );
  const fills: unknown[] = [];
  await page.route("**/api/file-sources/1/openlist-index/card-fills", (route) => {
    fills.push(route.request().postDataJSON());
    return route.fulfill({
      status: 202,
      json: state({ ...cards, running: true, cacheCovers: true, current: "RJ01000004", etaSeconds: 600 }),
    });
  });
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  await page.getByRole("button", { name: "Work cards: 5 of 10 covered", exact: true }).click();
  const panel = page.getByRole("dialog", { name: "OpenList index" });
  const section = panel.getByRole("region", { name: "Work cards" }).first();
  await expect(section.getByText("5 / 10 covered · 1 not found", { exact: false })).toBeVisible();
  // The last fill stopped on a failed read, and says only that.
  await expect(section.getByText("stopped because the index could not be read", { exact: false })).toBeVisible();
  await expect(section.getByRole("button", { name: "Recheck 1 not found", exact: true })).toBeVisible();

  // A refresh asks about cards older than the chosen age, and keeps each card until it is replaced.
  await section.getByRole("button", { name: "Refresh older cards", exact: true }).click();
  const refresh = page.getByRole("dialog", { name: "Refresh older cards" });
  await expect(refresh.getByRole("radio", { name: "90 days" })).toHaveAttribute("aria-checked", "true");
  await expect(refresh.getByText(/up to 2 requests/)).toBeVisible();
  await refresh.getByRole("radio", { name: "30 days" }).click();
  await expect(refresh.getByText(/up to 3 requests/)).toBeVisible();
  await expect(refresh.getByText(/a failed request keeps it/)).toBeVisible();
  await refresh.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(refresh).toBeHidden();

  await section.getByRole("button", { name: "Fill 4 remaining", exact: true }).click();

  // The confirmation states the requests and time, and covers cost one more request each.
  const confirm = page.getByRole("dialog", { name: "Fill work cards" });
  await expect(confirm.getByText(/up to 4 requests, about 1 minute/)).toBeVisible();
  await confirm.getByRole("checkbox", { name: /Also cache covers/ }).click();
  await expect(confirm.getByText(/up to 8 requests, about 1 minute/)).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("card-fill-confirm.png") });
  await confirm.getByRole("button", { name: "Start", exact: true }).click();

  expect(fills).toEqual([{ cacheCovers: true }]);
  await expect(section.getByRole("progressbar", { name: "Work cards" })).toBeVisible();
  await expect(section.getByText("About 10 minutes left", { exact: false })).toBeVisible();
  await expect(section.getByRole("button", { name: "Stop", exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("card-fill-running.png") });
});

test("@desktop the index panel offers Fill beside Retry and shows only the selected folder's cards", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await mockRemoteSource(page, () => undefined);
  await page.route("**/api/library-sources", (route) =>
    route.fulfill({
      json: [
        librarySourceFixture({
          id: 1,
          code: "example_remote",
          displayName: "Example Remote",
          sourceType: "openlist",
          catalog: false,
        }),
      ] satisfies LibrarySource[],
    }),
  );
  // Failed refreshes still hold their cards, so they are not among the codes left.
  const cards: OpenListCards = {
    codes: 100,
    described: 10,
    found: 70,
    notFound: 0,
    remaining: 20,
    foundOlderThan: {},
    running: false,
    waiting: false,
    path: "",
    retry: false,
    auto: false,
    cacheCovers: false,
    current: "",
    failed: 50,
    etaSeconds: null,
    secondsPerRequest: 1.5,
    kind: "refresh",
    done: 0,
    left: null,
    stopReason: null,
  };
  const summary: OpenListIndexSummary = {
    status: "complete",
    running: false,
    followUp: false,
    works: 100,
    dirs: { listed: 3, pending: 0, failed: 0 },
    lastCompleteAt: null,
    lastAttemptAt: null,
    stopReason: null,
    cards,
  };
  await page.route("**/api/remote-sources/1/works?*", (route) =>
    route.fulfill({ json: remoteWorksResponseFixture([], { index: summary, sortApplied: false }) }),
  );
  await page.route("**/api/file-sources/1/openlist-index", (route) =>
    route.fulfill({
      json: {
        ...summary,
        sourceId: 1,
        rootPath: "/works",
        scanDepth: 3,
        run: null,
        refreshBypassesServerCache: null,
      } satisfies OpenListIndexState,
    }),
  );
  const dir = (path: string, name: string, depth: number) => ({
    path,
    name,
    depth,
    status: "listed" as const,
    running: false,
    errorKind: null,
    listedAt: null,
    attemptedAt: null,
    dirCount: depth === 0 ? 2 : 0,
    workCount: 0,
    subtree: { works: depth === 0 ? 100 : 50, pending: 0, failed: 0 },
    expandable: depth === 0,
  });
  const root = dir("/works", "works", 0);
  const circleA = dir("/works/Circle A", "Circle A", 1);
  const circleB = dir("/works/Circle B", "Circle B", 1);
  const heldCircleB: Array<() => void> = [];
  await page.route("**/api/file-sources/1/openlist-index/dirs*", async (route) => {
    const path = new URL(route.request().url()).searchParams.get("path");
    if (path === circleB.path) {
      // Circle B's cards answer only when the test says, and then fail.
      await new Promise<void>((resolve) => heldCircleB.push(resolve));
      await route.fulfill({ status: 500, json: { error: "Internal error", code: "internal" } satisfies ApiErrorBody });
      return;
    }
    const listing: OpenListIndexDirListing =
      path === circleA.path
        ? {
            dir: circleA,
            children: [],
            cards: { codes: 40, described: 4, found: 6, notFound: 0, remaining: 30, foundOlderThan: {} },
          }
        : { dir: root, children: [circleA, circleB], cards };
    await route.fulfill({ json: listing });
  });
  await page.route("**/api/file-sources/1/openlist-index/works*", (route) =>
    route.fulfill({ json: { works: [], total: 0, page: 1, pageSize: 50 } }),
  );
  await page.goto("/");
  await selectLibrarySource(page, "Example Remote");

  await page.getByRole("button", { name: "Work cards: 80 of 100 covered", exact: true }).click();
  const panel = page.getByRole("dialog", { name: "OpenList index" });
  const source = panel.getByRole("region", { name: "Work cards" }).first();
  await expect(source.getByRole("button", { name: "Fill 20 remaining", exact: true })).toBeVisible();
  await expect(source.getByRole("button", { name: "Retry 50 failed", exact: true })).toBeVisible();

  await panel.getByRole("button", { name: /^Circle A/ }).click();
  const details = panel.getByRole("region", { name: "Circle A", exact: true });
  await expect(details.getByText("10 / 40 covered", { exact: true })).toBeVisible();
  await expect(details.getByRole("button", { name: "Fill this folder", exact: true })).toBeVisible();

  // Until Circle B's cards arrive, and after they fail, nothing of Circle A's stays.
  await panel.getByRole("button", { name: /^Circle B/ }).click();
  const other = panel.getByRole("region", { name: "Circle B", exact: true });
  await expect(other.getByRole("heading", { name: "Circle B", exact: true })).toBeVisible();
  await expect(other.getByRole("region", { name: "Work cards" })).toHaveCount(0);
  await expect.poll(() => heldCircleB.length).toBeGreaterThan(0);
  const failed = page.waitForResponse(
    (response) => response.url().includes("/openlist-index/dirs?") && response.status() === 500,
  );
  for (const answer of heldCircleB) answer();
  await failed;
  await expect(other.getByRole("region", { name: "Work cards" })).toHaveCount(0);
  await expect(panel.getByRole("button", { name: "Fill this folder", exact: true })).toHaveCount(0);
});
