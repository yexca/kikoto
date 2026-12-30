import { expect, test, type Page } from "@playwright/test";

import type {
  FavoriteList,
  FavoriteWorksPage,
  ListeningStatus,
  SourceAvailabilityResponse,
  UserTag,
  Work,
} from "../../src/lib/api";
import { syntheticWorkCode } from "../../src/test-support/workCode";
import {
  type ApiErrorBody,
  type ApiResponse,
  authenticatedStateFixture,
  circleSummaryPageFixture,
  favoriteListFixture,
  runtimeSettingsFixture,
  voiceSummaryPageFixture,
  workDetailFixture,
  workFixture,
  worksPageFixture,
} from "./fixtures/api";
import { libraryViewButton, openLibraryView } from "./fixtures/library-view";

const baseWork = workFixture({
  title: "Favorite work 1",
  ageRating: "R18",
  releaseDate: "2026-01-01",
  circle: "Example Circle",
  circleExternalId: "RG09998001",
  rating: 4.5,
  sales: 10,
  tags: ["Example metadata tag"],
  userTags: [{ id: 1, name: "Quiet", color: "" }],
  availableLocations: 1,
  availability: ["local"],
  listeningStatus: "listening",
  favorite: true,
});

async function mockFavorites(
  page: Page,
  options: {
    delayedList?: { id: number; started: () => void; gate: Promise<void> };
    onFavoriteWorksRequest?: (availability: string) => void;
    onFavoriteWorksSearch?: (search: URLSearchParams) => void;
    interactiveQuickMark?: boolean;
    onMembershipUpdate?: (body: unknown) => void;
  } = {},
) {
  let savedTags: UserTag[] = baseWork.userTags;
  let quickMark: ListeningStatus = baseWork.listeningStatus;
  let favoriteLists: FavoriteList[] = [
    favoriteListFixture(),
    favoriteListFixture({ id: 2, name: "Study", sortOrder: 0, kind: "user" }),
  ];
  const works: Work[] = Array.from({ length: 24 }, (_, index) => ({
    ...baseWork,
    id: index + 1,
    primaryCode: syntheticWorkCode("RJ", index),
    title: `Favorite work ${index + 1}`,
    userTags: index === 17 ? savedTags : [],
  }));
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (url.pathname === "/api/auth/me") {
      await route.fulfill({
        json: authenticatedStateFixture({
          permissions: ["library:read", "playback:use", "favorites:write", "tags:write"],
          devMode: true,
        }),
      });
      return;
    }
    if (url.pathname === "/api/favorite-lists" && request.method() === "GET") {
      await route.fulfill({ json: favoriteLists });
      return;
    }
    if (url.pathname === "/api/favorite-lists" && request.method() === "POST") {
      const body = request.postDataJSON() as { name: string; description?: string; icon?: string };
      const list = favoriteListFixture({
        id: Math.max(...favoriteLists.map((item) => item.id)) + 1,
        name: body.name,
        description: body.description ?? "",
        icon: body.icon ?? "",
        sortOrder: favoriteLists.filter((item) => item.kind === "user").length,
        kind: "user",
      });
      favoriteLists = [...favoriteLists, list];
      await route.fulfill({ json: list });
      return;
    }
    if (url.pathname === "/api/favorite-lists/membership/summary") {
      const body = request.postDataJSON() as { workIds: number[] };
      await route.fulfill({
        json: {
          total: body.workIds.length,
          lists: [{ listId: 2, count: 1 }],
        } satisfies ApiResponse<"summarizeFavoriteListMembership">,
      });
      return;
    }
    if (url.pathname === "/api/favorite-lists/membership") {
      const body = request.postDataJSON() as { workIds: number[] };
      options.onMembershipUpdate?.(body);
      await route.fulfill({
        json: { updated: body.workIds.length } satisfies ApiResponse<"updateFavoriteListMembership">,
      });
      return;
    }
    const favoriteListMatch = url.pathname.match(/^\/api\/favorite-lists\/(\d+)$/);
    if (favoriteListMatch && request.method() === "PATCH") {
      const id = Number(favoriteListMatch[1]);
      const body = request.postDataJSON() as { name?: string; description?: string; icon?: string; sortOrder?: number };
      favoriteLists = favoriteLists.map((list) => (list.id === id ? { ...list, ...body } : list));
      const updated = favoriteLists.find((list) => list.id === id);
      if (!updated) {
        await route.fulfill({ status: 404, json: { error: "Favorite list not found" } satisfies ApiErrorBody });
        return;
      }
      await route.fulfill({ json: updated });
      return;
    }
    if (favoriteListMatch && request.method() === "DELETE") {
      const id = Number(favoriteListMatch[1]);
      favoriteLists = favoriteLists.filter((list) => list.id !== id);
      await route.fulfill({ json: { ok: true, deleted: id } satisfies ApiResponse<"deleteFavoriteList"> });
      return;
    }
    if (url.pathname === "/api/favorite-works") {
      options.onFavoriteWorksRequest?.(url.searchParams.get("availability") ?? "");
      options.onFavoriteWorksSearch?.(url.searchParams);
      const delayedList = options.delayedList;
      if (delayedList && url.searchParams.get("listId") === String(delayedList.id)) {
        delayedList.started();
        await delayedList.gate;
      }
      const emptied = options.interactiveQuickMark && quickMark === "none";
      await route.fulfill({
        json: {
          ...worksPageFixture(
            emptied
              ? []
              : works.map((work) => ({
                  ...work,
                  listeningStatus: quickMark,
                })),
            {
              page: Number(url.searchParams.get("page") ?? 1),
              total: emptied ? 0 : 48,
            },
          ),
          shelfTotal: emptied ? 0 : 48,
          listCounts: { "1": emptied ? 0 : 24, "2": 24 },
          statusCounts: quickMark === "none" ? {} : { [quickMark]: 48 },
        } satisfies FavoriteWorksPage,
      });
      return;
    }
    if (url.pathname === "/api/circles") {
      await route.fulfill({ json: circleSummaryPageFixture([], { pageSize: 100 }) });
      return;
    }
    if (url.pathname === "/api/voices") {
      await route.fulfill({ json: voiceSummaryPageFixture([], { pageSize: 100 }) });
      return;
    }
    if (url.pathname === "/api/library-sources") {
      await route.fulfill({ json: [] });
      return;
    }
    if (url.pathname === "/api/runtime-settings") {
      await route.fulfill({ json: runtimeSettingsFixture({ anonymousAccessEnabled: false }) });
      return;
    }
    if (url.pathname === "/api/works") {
      await route.fulfill({ json: worksPageFixture(works) });
      return;
    }
    const detailMatch = url.pathname.match(/^\/api\/works\/(\d+)$/);
    if (detailMatch) {
      const id = Number(detailMatch[1]);
      const work = works.find((item) => item.id === id) ?? works[0];
      await route.fulfill({
        json: workDetailFixture(work, { userTags: id === 18 ? savedTags : work.userTags, ageRating: "" }),
      });
      return;
    }
    if (url.pathname === "/api/tags" && url.searchParams.get("scope") === "work") {
      await route.fulfill({
        json: {
          scope: "work",
          tags: [{ id: 5, name: "Focus", color: "", usageCount: 3 }],
        } satisfies ApiResponse<"listUserTags">,
      });
      return;
    }
    const tagsMatch = url.pathname.match(/^\/api\/works\/(\d+)\/tags$/);
    if (tagsMatch && request.method() === "PUT") {
      const body = request.postDataJSON() as { tags: string[] };
      savedTags = body.tags.map((name, index) => ({ id: index + 10, name, color: "" }));
      await route.fulfill({
        json: { workId: Number(tagsMatch[1]), userTags: savedTags } satisfies ApiResponse<"setWorkUserTags">,
      });
      return;
    }
    if (/^\/api\/works\/\d+\/media$/.test(url.pathname)) {
      await route.fulfill({
        json: { workId: 18, mediaWorkId: 18, mediaItems: [] } satisfies ApiResponse<"getWorkMedia">,
      });
      return;
    }
    if (/^\/api\/works\/\d+\/favorite-lists$/.test(url.pathname)) {
      await route.fulfill({
        json: [
          favoriteListFixture({ selected: true }),
          favoriteListFixture({ id: 2, name: "Study", sortOrder: 0, kind: "user", selected: true }),
        ],
      });
      return;
    }
    if (/^\/api\/works\/\d+\/user-state$/.test(url.pathname) && request.method() === "PATCH") {
      const body = request.postDataJSON() as { listeningStatus?: ListeningStatus };
      quickMark = body.listeningStatus ?? quickMark;
      await route.fulfill({
        json: {
          workId: 1,
          listeningStatus: quickMark,
          favorite: false,
          userRating: null,
        } satisfies ApiResponse<"updateWorkUserState">,
      });
      return;
    }
    if (/^\/api\/works\/[^/]+\/source-availability$/.test(url.pathname)) {
      await route.fulfill({
        json: { workCode: "RJ00000017", checkedAt: "", sources: [] } satisfies SourceAvailabilityResponse,
      });
      return;
    }
    await route.fulfill({ status: 404, json: { error: `Not mocked: ${url.pathname}` } satisfies ApiErrorBody });
  });
}

test("@desktop bulk list changes stay pending until applied and leave untouched lists alone", async ({
  page,
}, testInfo) => {
  const updates: unknown[] = [];
  await mockFavorites(page, { onMembershipUpdate: (body) => updates.push(body) });
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto("/favorites");

  await (await openLibraryView(page)).getByRole("button", { name: "Select works" }).click();
  await page.getByRole("checkbox", { name: "Select all on this page", exact: true }).click();
  await page.getByRole("button", { name: "Change lists (24)", exact: true }).click();
  const picker = page.getByRole("dialog", { name: "24 selected works" });
  const search = picker.getByRole("combobox", { name: "Search or create a list" });
  await expect(search).toBeFocused();
  const study = picker.getByRole("option", { name: /^Study/ });
  await expect(study).toHaveAttribute("aria-checked", "mixed");
  await expect(study).toContainText("1/24");
  const apply = picker.getByRole("button", { name: "Apply to 24 works", exact: true });
  await expect(apply).toBeDisabled();

  // A mixed list cycles through all and none back to untouched.
  await study.click();
  await expect(study).toHaveAttribute("aria-selected", "true");
  await expect(study).toContainText("+23");
  await study.click();
  await expect(study).toContainText("−1");
  await study.click();
  await expect(study).toHaveAttribute("aria-checked", "mixed");
  await expect(apply).toBeDisabled();

  // Pending changes survive an outside click.
  await study.click();
  await page.getByRole("heading", { name: "All Favorites", level: 2 }).click();
  await expect(picker).toBeVisible();

  await search.fill("Example Sleep");
  await search.press("Enter");
  const created = picker.getByRole("option", { name: /^Example Sleep/ });
  await expect(created).toHaveAttribute("aria-selected", "true");
  await expect(created).toContainText("+24");
  await expect(search).toHaveValue("");
  await page.screenshot({ path: testInfo.outputPath("bulk-list-picker.png") });

  await apply.click();
  await expect(picker).toHaveCount(0);
  expect(updates).toEqual([
    { workIds: Array.from({ length: 24 }, (_, index) => index + 1), addListIds: [2, 3], removeListIds: [] },
  ]);
  await expect(
    page.getByRole("navigation", { name: "Favorite shelves" }).getByRole("button", { name: /^Example Sleep/ }),
  ).toBeVisible();
});

test("@desktop shelves edit their own list directly and list moves save without leaving the shelf", async ({
  page,
}) => {
  const listWrites: { id: string; body: unknown }[] = [];
  page.on("request", (request) => {
    const match = /\/api\/favorite-lists\/(\d+)$/.exec(new URL(request.url()).pathname);
    if (match && request.method() === "PATCH") listWrites.push({ id: match[1], body: request.postDataJSON() });
  });
  await mockFavorites(page);
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto("/favorites");
  const shelves = page.getByRole("navigation", { name: "Favorite shelves" });

  await shelves.getByRole("button", { name: "Add list", exact: true }).click();
  const newList = page.getByRole("dialog", { name: "New list" });
  await newList.getByLabel("Name").fill("Example Night");
  await newList.getByRole("button", { name: "Create list", exact: true }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "Example Night", level: 2 })).toBeVisible();

  await shelves.getByRole("button", { name: "Edit lists", exact: true }).click();
  const listManager = page.getByRole("dialog", { name: "Edit lists" });
  await listManager.getByRole("button", { name: "Move up: Example Night" }).click();
  await expect(listManager.getByRole("listitem").first()).toContainText("Example Night");
  await expect
    .poll(() => listWrites)
    .toEqual([
      { id: "3", body: { sortOrder: 0 } },
      { id: "2", body: { sortOrder: 1 } },
    ]);
  await listManager.getByRole("button", { name: "Done", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Example Night", level: 2 })).toBeVisible();
  await expect(shelves.getByRole("button", { name: /^(Example Night|Study)/ })).toHaveText([
    /^Example Night/,
    /^Study/,
  ]);

  // The shelf's own Edit list opens the editor alone, and deleting there closes it.
  await page.getByRole("button", { name: "Edit list", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "Edit list" });
  await expect(editor.getByRole("form", { name: "Edit list: Example Night" })).toBeVisible();
  // Escape closes the icon picker only, not the editor beneath it.
  await editor.getByRole("button", { name: "Icon: Default list icon" }).click();
  await expect(page.getByRole("dialog", { name: "Icon" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog", { name: "Icon" })).toHaveCount(0);
  await expect(editor.getByRole("form", { name: "Edit list: Example Night" })).toBeVisible();
  await editor.getByRole("button", { name: "Delete list", exact: true }).click();
  await page
    .getByRole("alertdialog", { name: "Delete list?" })
    .getByRole("button", { name: "Delete", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "All Favorites", level: 2 })).toBeVisible();
});

test("@desktop favorites puts shelves in a named list beside search and work controls", async ({ page }) => {
  await mockFavorites(page);
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto("/favorites");

  const shelves = page.getByRole("navigation", { name: "Favorite shelves" });
  const search = page.getByPlaceholder("Search title, code, circle, tag, or creator");
  const filterButton = page.getByRole("button", { name: /^Filters/ });
  // The shelf list names the whole collection All; its header keeps All Favorites.
  await expect(shelves.getByRole("button", { name: /^All\b/ })).toHaveAttribute("aria-pressed", "true");
  // Marked is a status filter, not a shelf.
  await expect(shelves.getByRole("button", { name: /^Marked/ })).toHaveCount(0);
  // Followed circles and voice actors live on their own pages, not among the shelves.
  await expect(shelves.getByRole("button", { name: /^Circles/ })).toHaveCount(0);
  await expect(search).toBeVisible();
  await expect(filterButton).toHaveAccessibleName("Filters");
  const sortButton = page.getByRole("button", { name: "Sort: Marked or added" });
  await expect(sortButton).toBeVisible();
  await expect(libraryViewButton(page)).toBeVisible();
  // A wide shelf puts its one-line header, search, and every work control in one row.
  const heading = page.getByRole("heading", { name: "All Favorites", level: 2 });
  await expect(page.locator("header").filter({ has: heading })).toContainText("Page 1 of 2");
  const headingBox = await heading.boundingBox();
  const searchBox = await search.boundingBox();
  const filterBox = await filterButton.boundingBox();
  expect(headingBox).not.toBeNull();
  expect(searchBox).not.toBeNull();
  expect(filterBox).not.toBeNull();
  expect(searchBox!.x).toBeGreaterThan(headingBox!.x + headingBox!.width);
  // The order, the filter, and View follow search, as in every works toolbar.
  const sortBox = (await sortButton.boundingBox())!;
  const viewBox = (await libraryViewButton(page).boundingBox())!;
  expect(searchBox!.x + searchBox!.width).toBeLessThanOrEqual(sortBox.x);
  expect(sortBox.x + sortBox.width).toBeLessThanOrEqual(filterBox!.x);
  expect(filterBox!.x + filterBox!.width).toBeLessThanOrEqual(viewBox.x);
  const middle = (box: { y: number; height: number }) => box.y + box.height / 2;
  expect(Math.abs(middle(filterBox!) - middle(headingBox!))).toBeLessThan(8);
  await expect(page.getByRole("button", { name: "Previous page" })).toHaveCount(1);

  // One filter button holds both the listening status, with counts, and the resource filter.
  await filterButton.click();
  const filters = page.getByRole("dialog", { name: "Filters" });
  const statusFilters = filters.getByRole("region", { name: "Listening status filters" });
  const resourceFilters = filters.getByRole("region", { name: "Resource filters" });
  await expect(statusFilters.getByRole("button", { name: /^All/ })).toHaveAttribute("aria-pressed", "true");
  await expect(resourceFilters.getByRole("button")).toHaveText(["All", "Available", "Local", "Remote", "Missing"]);
  await resourceFilters.getByRole("button", { name: "Remote" }).click();
  await expect.poll(() => page.evaluate(() => window.history.state?.favoritesBrowseState?.availability)).toBe("remote");
  await statusFilters.getByRole("button", { name: /^Any mark/ }).click();
  await expect.poll(() => page.evaluate(() => window.history.state?.favoritesBrowseState?.status)).toBe("marked");
  await expect(filterButton).toHaveAccessibleName("Filters: Any mark · Remote");
  await statusFilters.getByRole("button", { name: /^Finished/ }).click();
  await expect.poll(() => page.evaluate(() => window.history.state?.favoritesBrowseState?.status)).toBe("finished");
  await expect(filterButton).toHaveAccessibleName("Filters: Finished · Remote");
  await filters.getByRole("button", { name: "Clear filters" }).click();
  await expect
    .poll(() => page.evaluate(() => window.history.state?.favoritesBrowseState))
    .toEqual(expect.objectContaining({ status: "all", availability: "all" }));
  await page.keyboard.press("Escape");
  await expect(filters).toHaveCount(0);

  await (await openLibraryView(page)).getByRole("button", { name: "Select works" }).click();
  await (await openLibraryView(page)).getByRole("button", { name: "Cancel selection" }).click();
  await expect(page.getByRole("button", { name: "Exit selection mode", exact: true })).toHaveCount(0);

  // The list always names its shelves and has no label toggles.
  await expect(shelves.getByRole("button", { name: /^Study/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /tab names/ })).toHaveCount(0);

  // The list stays at its sticky offset when the page reaches its end.
  await page.evaluate(() => window.scrollTo(0, 600));
  const stickyTop = (await shelves.boundingBox())!.y;
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  await expect.poll(async () => (await shelves.boundingBox())!.y).toBe(stickyTop);
  await page.evaluate(() => window.scrollTo(0, 0));
});

test("@desktop hiding the shelf list gives the works the full width and stays hidden on this device", async ({
  page,
}) => {
  await mockFavorites(page);
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto("/favorites");

  const shelves = page.getByRole("navigation", { name: "Favorite shelves" });
  const heading = page.getByRole("heading", { name: "All Favorites", level: 2 });
  const hide = page.getByRole("button", { name: "Hide shelves", exact: true });
  await expect(shelves).toBeVisible();
  await expect(hide).toHaveAttribute("aria-expanded", "true");
  const shownHeadingX = (await heading.boundingBox())!.x;

  await hide.click();
  const show = page.getByRole("button", { name: "Show shelves", exact: true });
  await expect(shelves).toHaveCount(0);
  await expect(show).toHaveAttribute("aria-expanded", "false");
  await expect(show).toBeFocused();
  // The open shelf keeps its header, and the works move into the space the list held.
  await expect.poll(async () => (await heading.boundingBox())!.x).toBeLessThan(shownHeadingX - 100);
  await expect(page.locator('[data-favorite-work-id="1"]')).toBeVisible();

  await page.reload();
  await expect(heading).toBeVisible();
  await expect(shelves).toHaveCount(0);
  await show.click();
  await expect(shelves.getByRole("button", { name: /^Study/ })).toBeVisible();
  await page.reload();
  await expect(shelves).toBeVisible();
});

test("@desktop Edit lists edits, adds, and deletes lists in one dialog", async ({ page }) => {
  await mockFavorites(page);
  await page.setViewportSize({ width: 1600, height: 900 });
  await page.goto("/favorites");

  const shelves = page.getByRole("navigation", { name: "Favorite shelves" });
  await shelves.getByRole("button", { name: "Edit lists", exact: true }).click();
  const listManager = page.getByRole("dialog", { name: "Edit lists" });
  await expect(listManager).toBeVisible();
  await expect(listManager.getByRole("button", { name: "Edit list: Study" })).toBeVisible();

  // Editing from Edit lists replaces the organizer in the same dialog and returns to it.
  await listManager.getByRole("button", { name: "Edit list: Study" }).click();
  const listDialog = page.getByRole("dialog");
  const editForm = listDialog.getByRole("form", { name: "Edit list: Study" });
  await expect(editForm).toBeVisible();
  await expect(listDialog).toHaveCount(1);
  const iconButton = editForm.getByRole("button", { name: "Icon: Default list icon" });
  await editForm.getByLabel("Name").fill("Focus");
  await editForm.getByLabel("Description").fill("Deep listening");
  await iconButton.click();
  await page.getByRole("dialog", { name: "Icon" }).getByRole("radio", { name: "Moon" }).click();
  await expect(editForm.getByRole("button", { name: "Icon: Moon" })).toBeFocused();
  const renameRequest = page.waitForRequest(
    (request) => request.method() === "PATCH" && /\/api\/favorite-lists\/2$/.test(request.url()),
  );
  await listDialog.getByRole("button", { name: "Save", exact: true }).click();
  expect((await renameRequest).postDataJSON()).toEqual(
    expect.objectContaining({ name: "Focus", description: "Deep listening", icon: "moon" }),
  );
  await expect(listManager.getByRole("button", { name: "Edit list: Focus" })).toBeVisible();

  await listManager.getByRole("button", { name: "Add list", exact: true }).click();
  const addForm = listDialog.getByRole("form", { name: "New list" });
  await expect(addForm).toBeVisible();
  await addForm.getByLabel("Name").fill("focus ");
  await expect(addForm.getByText("Another list already has this name.")).toBeVisible();
  await addForm.getByLabel("Name").fill("Example List");
  await addForm.getByLabel("Description").fill("Example description");
  await listDialog.getByRole("button", { name: "Create list", exact: true }).click();
  await expect(listManager.getByRole("button", { name: "Edit list: Example List" })).toBeVisible();

  const deleteListButton = listManager.getByRole("button", { name: "Delete: Example List" });
  await deleteListButton.click();
  const deleteConfirmation = page.getByRole("alertdialog", { name: "Delete list?" });
  await expect(deleteConfirmation).toBeVisible();
  await expect(listManager).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(1);
  await deleteConfirmation.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(deleteConfirmation).toHaveCount(0);
  await expect(deleteListButton).toBeFocused();

  await deleteListButton.click();
  await page
    .getByRole("alertdialog", { name: "Delete list?" })
    .getByRole("button", { name: "Delete", exact: true })
    .click();
  await expect(page.getByRole("alertdialog", { name: "Delete list?" })).toHaveCount(0);
  await expect(listManager.getByRole("button", { name: "Edit list: Example List" })).toHaveCount(0);
  await expect(listManager).toBeVisible();

  await page.getByRole("button", { name: "Close favorite list editor" }).click();
  await expect(listManager).toHaveCount(0);
});

test("mobile favorites names the open shelf in the header above one row of controls", async ({ page }) => {
  await mockFavorites(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/favorites");

  // One panel sets the listening status and the resource, and its button names what is set.
  await page.getByRole("button", { name: "Filters", exact: true }).click();
  const filters = page.getByRole("dialog", { name: "Filters" });
  await filters
    .getByRole("region", { name: "Listening status filters" })
    .getByRole("button", { name: /^Any mark/ })
    .click();
  await filters.getByRole("region", { name: "Resource filters" }).getByRole("button", { name: "Local" }).click();
  await expect
    .poll(() => page.evaluate(() => window.history.state?.favoritesBrowseState))
    .toEqual(expect.objectContaining({ status: "marked", availability: "local" }));
  await expect(page.getByRole("button", { name: "Filters: Any mark · Local" })).toBeVisible();
  await filters.getByRole("button", { name: "Clear filters" }).click();
  await expect
    .poll(() => page.evaluate(() => window.history.state?.favoritesBrowseState))
    .toEqual(expect.objectContaining({ status: "all", availability: "all" }));
  await page.keyboard.press("Escape");
  await expect(page.getByRole("button", { name: "Sort: Marked or added" })).toBeVisible();

  // The View sheet holds the display options and selecting works.
  await page.getByRole("button", { name: "View", exact: true }).click();
  const viewSheet = page.getByRole("dialog", { name: "View" });
  await expect(viewSheet.getByRole("radio", { name: "Auto" })).toHaveAttribute("aria-checked", "true");
  await viewSheet.getByRole("button", { name: "Select works" }).click();
  await expect(viewSheet).toHaveCount(0);
  await page.getByRole("button", { name: "Exit selection mode", exact: true }).click();

  // The app header names the page, or the open shelf, in place of the page name; its menu switches shelves and edits lists.
  const header = page.locator("header");
  const shelfMenuButton = header.getByRole("button", { name: "Favorite list: All", exact: true });
  await expect(shelfMenuButton).toHaveText("Favorites");
  await expect(header.getByRole("heading", { name: "Favorites", level: 1 })).toBeHidden();
  await shelfMenuButton.click();
  const shelfMenu = page.getByRole("menu", { name: "Favorite lists" });
  await expect(shelfMenu.getByRole("menuitemradio", { name: /^All/ })).toHaveAttribute("aria-checked", "true");
  const shelfItemBox = await shelfMenu.getByRole("menuitemradio", { name: /^Study/ }).boundingBox();
  expect(shelfItemBox).not.toBeNull();
  expect(shelfItemBox!.height).toBeGreaterThanOrEqual(44);
  await shelfMenu.getByRole("menuitemradio", { name: /^Study/ }).click();
  await expect(shelfMenu).toHaveCount(0);
  const studyMenuButton = page.getByRole("button", { name: "Favorite list: Study", exact: true });
  await expect(header.getByRole("button", { name: "Favorite list: Study", exact: true })).toHaveText("Study");
  await studyMenuButton.click();
  await shelfMenu.getByRole("menuitem", { name: "Edit lists", exact: true }).click();
  const mobileListManager = page.getByRole("dialog", { name: "Edit lists" });
  await expect(mobileListManager).toBeVisible();
  await mobileListManager.getByRole("button", { name: "Add list", exact: true }).click();
  const mobileListDialog = page.getByRole("dialog", { name: "New list" });
  await expect(mobileListDialog.getByRole("form", { name: "New list" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(1);
  const mobileListDialogBox = await mobileListDialog.boundingBox();
  const mobileViewport = page.viewportSize();
  expect(mobileListDialogBox).not.toBeNull();
  expect(mobileViewport).not.toBeNull();
  expect(mobileListDialogBox!.y).toBeGreaterThanOrEqual(0);
  expect(mobileListDialogBox!.y + mobileListDialogBox!.height).toBeLessThanOrEqual(mobileViewport!.height);
  await mobileListDialog.getByRole("button", { name: "Back", exact: true }).click();
  await mobileListManager.getByRole("button", { name: "Done", exact: true }).click();

  // The header menu names the open shelf; the phone draws no shelf header line and keeps only the bottom pager.
  await expect(page.getByRole("heading", { name: "Study", level: 2 })).toBeAttached();
  await expect(
    page.locator("header").filter({ has: page.getByRole("heading", { name: "Study", level: 2 }) }),
  ).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Previous page" })).toHaveCount(1);

  // Search takes the header over; the shelf menu waits in the toolbar row, so a query can follow to another shelf.
  await header.getByRole("button", { name: "Search", exact: true }).click();
  const search = header.getByRole("searchbox");
  await expect(search).toBeFocused();
  await search.fill("Favorite");
  await studyMenuButton.click();
  await shelfMenu.getByRole("menuitemradio", { name: /^All/ }).click();
  await expect(search).toHaveValue("Favorite");
  await expect(shelfMenuButton).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Favorite list: All", exact: true })).toBeVisible();
  await header.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(shelfMenuButton).toBeVisible();
});

test("mobile favorites pagination returns to the page top", async ({ page }) => {
  await mockFavorites(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/favorites");
  const nextPage = page.getByRole("button", { name: "Next page" }).last();
  await nextPage.scrollIntoViewIfNeeded();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(300);
  await nextPage.click();
  await expect.poll(() => page.evaluate(() => window.history.state?.favoritesBrowseState?.page)).toBe(2);
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeLessThan(10);
});

test("favorites detail Back and mobile tab switches preserve filters, selection, and scroll", async ({ page }) => {
  await mockFavorites(page);
  await page.goto(
    "/favorites?status=listening&availability=local&list=2&page=2&pageSize=24&sort=sales&direction=asc&seed=314159",
  );
  await expect(page.locator("header").getByRole("button", { name: "Favorite list: Study", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Sort: Sales" }).click();
  await expect(page.getByRole("menuitemradio", { name: "Sales" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menuitemradio", { name: "Sales" })).toHaveCount(0);
  await page.getByRole("button", { name: "View", exact: true }).click();
  await page.getByRole("dialog", { name: "View" }).getByRole("button", { name: "Select works" }).click();
  await page.locator('[aria-label="Select work"]').nth(17).click();
  const target = page.getByText("Favorite work 18", { exact: true });
  await target.scrollIntoViewIfNeeded();
  const savedScroll = await page.evaluate(() => window.scrollY);
  expect(savedScroll).toBeGreaterThan(500);
  await target.click();

  await expect(page).toHaveURL(/RJ00000017/);
  // Personal tags are edited from the hero tag row, without opening Info.
  await expect(page.getByRole("list", { name: "My tags", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Edit tags" }).click();
  const tagEditor = page.getByRole("dialog", { name: "Edit tags" });
  const tagSearch = tagEditor.getByRole("combobox", { name: "Search or create a tag" });
  await tagSearch.fill("Night");
  await tagSearch.press("Enter");
  // A typed list adds every tag at once, keeps tags already selected, reuses an existing spelling,
  // and leaves the unfinished name in the field.
  await tagSearch.fill("quiet, focus，Rain, Dra");
  await expect(tagSearch).toHaveValue("Dra");
  await tagSearch.fill("");
  for (const name of [/Quiet/, /Night/, /Focus/, /Rain/]) {
    await expect(tagEditor.getByRole("option", { name })).toHaveAttribute("aria-selected", "true");
  }
  await tagEditor.getByRole("option", { name: /Night/ }).click();
  await tagEditor.getByRole("option", { name: /Rain/ }).click();
  await expect(tagEditor.getByRole("option", { name: /Night/ })).toHaveAttribute("aria-selected", "false");
  await page.keyboard.press("Escape");
  await expect(tagEditor).toBeHidden();
  await expect(page.getByRole("list", { name: "My tags", exact: true }).getByRole("listitem")).toHaveText([
    "Quiet",
    "Focus",
  ]);

  await page.getByRole("main").getByRole("button", { name: "Back to favorites", exact: true }).click();
  await expect(page).toHaveURL(/\/favorites$/);
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(savedScroll - 100);
  await page.locator("footer").getByRole("button", { name: "Library", exact: true }).click();
  await expect(page).toHaveURL((url) => url.pathname === "/");
  await page.locator("footer").getByRole("button", { name: "Favorites", exact: true }).click();
  await expect(page).toHaveURL(/\/favorites$/);
  await expect(page.getByRole("button", { name: "Sort: Sales" })).toBeVisible();
  await expect(page.getByText("1 selected", { exact: true })).toBeVisible();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(savedScroll - 100);
  const params = new URL(page.url()).searchParams;
  expect(params.size).toBe(0);
  const restoredState = await page.evaluate(() => window.history.state?.favoritesBrowseState);
  expect(restoredState).toEqual(
    expect.objectContaining({
      status: "listening",
      availability: "local",
      list: 2,
      page: 2,
      pageSize: 24,
      sort: "sales",
      direction: "asc",
      randomSeed: 314159,
    }),
  );
});

test("a personal tag typed before the last save is on screen keeps the tag that save stored", async ({ page }) => {
  // React renders loaded data from a MessageChannel task. Holding those tasks keeps the row on the
  // render from before the save settled, which otherwise lasts too briefly to type into on purpose.
  await page.addInitScript(() => {
    const postMessage = MessagePort.prototype.postMessage;
    const held: (() => void)[] = [];
    let holding = false;
    MessagePort.prototype.postMessage = function (this: MessagePort, message: unknown) {
      if (holding) held.push(() => postMessage.call(this, message));
      else postMessage.call(this, message);
    };
    Object.assign(window, {
      heldRenders: held,
      holdRenders: () => {
        holding = true;
      },
      releaseRenders: () => {
        holding = false;
        for (const post of held.splice(0)) post();
      },
    });
  });
  await mockFavorites(page);
  const saves: string[][] = [];
  page.on("request", (request) => {
    if (request.method() === "PUT" && new URL(request.url()).pathname === "/api/works/18/tags") {
      saves.push((request.postDataJSON() as { tags: string[] }).tags);
    }
  });
  await page.goto("/favorites");
  await page.getByText("Favorite work 18", { exact: true }).click();
  await page.getByRole("button", { name: "Edit tags" }).click();
  const tagEditor = page.getByRole("dialog", { name: "Edit tags" });
  const tagSearch = tagEditor.getByRole("combobox", { name: "Search or create a tag" });
  await expect(tagEditor.getByRole("option", { name: /Focus/ })).toBeVisible();

  await page.evaluate("holdRenders()");
  const reloaded = page.waitForResponse(
    (response) => response.request().method() === "GET" && new URL(response.url()).pathname === "/api/works/18",
  );
  await tagSearch.fill("Night");
  await tagSearch.press("Enter");
  await (await reloaded).finished();
  // The saved work has arrived and only waits to be rendered.
  await expect.poll(() => page.evaluate("heldRenders.length")).toBeGreaterThan(0);
  await tagSearch.fill("Rain,");
  await page.evaluate("releaseRenders()");

  await expect
    .poll(() => saves)
    .toEqual([
      ["Quiet", "Night"],
      ["Quiet", "Night", "Rain"],
    ]);
  for (const name of [/Quiet/, /Night/, /Rain/]) {
    await expect(tagEditor.getByRole("option", { name })).toHaveAttribute("aria-selected", "true");
  }
});

test("switching favorite lists keeps the controls and works in place while works load", async ({ page }) => {
  let releaseListRequest: () => void = () => undefined;
  const listRequestGate = new Promise<void>((resolve) => {
    releaseListRequest = resolve;
  });
  let markListRequestStarted: () => void = () => undefined;
  const listRequestStarted = new Promise<void>((resolve) => {
    markListRequestStarted = resolve;
  });
  await mockFavorites(page, { delayedList: { id: 2, started: markListRequestStarted, gate: listRequestGate } });
  await page.goto("/favorites");

  const firstWork = page.locator('[data-favorite-work-id="1"]').getByText("Favorite work 1", { exact: true });
  const shelfMenuButton = page.locator("header").getByRole("button", { name: /^Favorite list:/ });
  const toolbar = page.getByRole("button", { name: "View", exact: true });
  await expect(shelfMenuButton).toHaveAccessibleName("Favorite list: All");
  await expect(firstWork).toBeVisible();
  const toolbarBefore = await toolbar.boundingBox();
  const worksRegionBefore = await page.locator('[data-favorite-work-id="1"]').boundingBox();

  await shelfMenuButton.click();
  await page
    .getByRole("menu", { name: "Favorite lists" })
    .getByRole("menuitemradio", { name: /^Study/ })
    .click();
  await listRequestStarted;
  await expect(shelfMenuButton).toHaveAccessibleName("Favorite list: Study");
  await expect(firstWork).toBeVisible();
  await expect(page.getByRole("status", { name: "Loading favorite works" })).toHaveCount(0);
  const toolbarWhileLoading = await toolbar.boundingBox();
  const worksRegionWhileLoading = await page.locator('[data-favorite-work-id="1"]').boundingBox();
  expect(toolbarWhileLoading).toEqual(toolbarBefore);
  expect(worksRegionWhileLoading).toEqual(worksRegionBefore);

  releaseListRequest();
  await expect(firstWork).toBeVisible();
});

test("unmarking a work refreshes All Favorites and removes it immediately", async ({ page }) => {
  await mockFavorites(page, { interactiveQuickMark: true });
  await page.goto("/favorites");

  await expect(page.locator('[data-favorite-work-id="1"]').getByText("Favorite work 1", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Mark: Listening" }).first().click();
  await page.getByRole("button", { name: "Unmarked" }).click();

  await expect(page.getByText("Favorite work 1", { exact: true })).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "No favorite works yet" })).toBeVisible();
  const shelfMenuButton = page.locator("header").getByRole("button", { name: "Favorite list: All", exact: true });
  await expect(page.locator("header").getByText("0 works", { exact: true })).toBeVisible();
  await shelfMenuButton.click();
  await expect(
    page.getByRole("menu", { name: "Favorite lists" }).getByRole("menuitemradio", { name: /^All/ }),
  ).toContainText("0");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Filters", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Filters" }).getByRole("button", { name: /^Any mark/ })).toContainText(
    "0",
  );
});

test("an entry that opened the Marked list shows All Favorites filtered to any mark", async ({ page }) => {
  const requests: URLSearchParams[] = [];
  await mockFavorites(page, { onFavoriteWorksSearch: (search) => requests.push(search) });
  await page.goto("/favorites?list=1");

  await expect(page.getByRole("heading", { name: "All Favorites", level: 2 })).toBeVisible();
  await expect(page.getByRole("button", { name: "Filters: Any mark", exact: true })).toBeVisible();
  await expect
    .poll(() => requests.at(-1)?.toString())
    .toEqual(expect.stringMatching(/listId=all.*status=marked|status=marked.*listId=all/));
});

test("filters favorites by availability and keeps the selection out of the canonical URL", async ({ page }) => {
  const availabilityRequests: string[] = [];
  await mockFavorites(page, {
    onFavoriteWorksRequest: (availability) => availabilityRequests.push(availability),
  });
  await page.goto("/favorites");

  await page.getByRole("button", { name: "Filters", exact: true }).click();
  const resourceFilters = page
    .getByRole("dialog", { name: "Filters" })
    .getByRole("region", { name: "Resource filters" });
  await resourceFilters.getByRole("button", { name: "Available" }).click();
  await expect.poll(() => availabilityRequests.at(-1)).toBe("available");
  await expect(page.getByRole("button", { name: "Filters: Available" })).toBeVisible();

  expect(new URL(page.url()).searchParams.size).toBe(0);
  await resourceFilters.getByRole("button", { name: "All", exact: true }).click();
  await expect.poll(() => availabilityRequests.at(-1)).toBe("all");
});
