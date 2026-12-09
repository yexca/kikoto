import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { changeApiSession } from "@/lib/apiSession";
import { syntheticWorkCode } from "@/test-support/workCode";

const mocks = vi.hoisted(() => ({
  listings: vi.fn(),
  ApiError: class extends Error {
    constructor(
      message: string,
      readonly status: number,
    ) {
      super(message);
    }
  },
}));
vi.mock("@/lib/api", () => ({ api: { getDLTreeListings: mocks.listings }, ApiError: mocks.ApiError }));
vi.mock("@/i18n", () => ({ default: { t: (key: string) => key } }));
import { coverSourceMarks, forgetListedSources, listedSourcesOf, requestListedSources } from "./listedSources";

const first = syntheticWorkCode("RJ", 1);
const second = syntheticWorkCode("RJ", 2);
const listing = {
  sourceId: 7,
  displayName: "Example Index",
  code: first,
  title: null,
  circle: null,
  sizeBytes: null,
  syncedAt: "",
};

beforeEach(() => {
  vi.useFakeTimers();
  forgetListedSources();
});
afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
});

it("asks once for every card shown together and keeps the answer", async () => {
  mocks.listings.mockResolvedValue({ enabled: true, listings: [listing] });

  requestListedSources(first);
  requestListedSources(second);
  await vi.runAllTimersAsync();
  requestListedSources(first);
  await vi.runAllTimersAsync();

  expect(mocks.listings).toHaveBeenCalledTimes(1);
  expect(mocks.listings).toHaveBeenCalledWith([first, second]);
  expect(listedSourcesOf(first)).toEqual([listing]);
  expect(listedSourcesOf(second)).toEqual([]);
});

it("stops asking once no DLTree source is enabled", async () => {
  mocks.listings.mockResolvedValue({ enabled: false, listings: [] });

  requestListedSources(first);
  await vi.runAllTimersAsync();
  requestListedSources(second);
  await vi.runAllTimersAsync();

  expect(mocks.listings).toHaveBeenCalledTimes(1);
});

it("keeps the unavailable warning beside a listing, which never stands in for a source", () => {
  const unavailable = { key: "source:unavailable", label: "unavailable", variant: "warning" as const };

  const marks = coverSourceMarks([], true, unavailable, [listing]);

  expect(marks.map((mark) => mark.key)).toEqual(["source:unavailable", "source:listed:7"]);
  expect(coverSourceMarks([], false, unavailable, []).length).toBe(0);
});

it("asks again after the viewer signs in, having stopped for a viewer who could not read", async () => {
  mocks.listings.mockRejectedValueOnce(new mocks.ApiError("unauthorized", 401));
  requestListedSources(first);
  await vi.runAllTimersAsync();
  requestListedSources(second);
  await vi.runAllTimersAsync();
  expect(mocks.listings).toHaveBeenCalledTimes(1);

  changeApiSession();
  mocks.listings.mockResolvedValue({ enabled: true, listings: [listing] });
  requestListedSources(first);
  await vi.runAllTimersAsync();

  expect(mocks.listings).toHaveBeenCalledTimes(2);
  expect(listedSourcesOf(first)).toEqual([listing]);
});

it("drops the answers of the signed-out viewer when the session changes", async () => {
  mocks.listings.mockResolvedValue({ enabled: true, listings: [listing] });
  requestListedSources(first);
  await vi.runAllTimersAsync();
  expect(listedSourcesOf(first)).toEqual([listing]);

  changeApiSession();

  expect(listedSourcesOf(first)).toEqual([]);
});

it("keeps no answer that was asked for before a sync finished", async () => {
  let answerBeforeSync: (value: unknown) => void = () => undefined;
  mocks.listings.mockReturnValueOnce(new Promise((resolve) => (answerBeforeSync = resolve)));
  requestListedSources(first);
  await vi.advanceTimersByTimeAsync(100);

  forgetListedSources();
  answerBeforeSync({ enabled: true, listings: [] });
  await vi.runAllTimersAsync();
  expect(listedSourcesOf(first)).toEqual([]);

  mocks.listings.mockResolvedValue({ enabled: true, listings: [listing] });
  requestListedSources(first);
  await vi.runAllTimersAsync();

  expect(mocks.listings).toHaveBeenCalledTimes(2);
  expect(listedSourcesOf(first)).toEqual([listing]);
});
