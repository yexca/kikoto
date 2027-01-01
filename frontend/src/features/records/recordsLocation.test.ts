import { describe, expect, it } from "vitest";

import {
  closeOverlayNavigation,
  historyStateWithRecordTrail,
  openCrumbNavigation,
  openFolderNavigation,
  openFolderVideoNavigation,
  openOverlayNavigation,
  overShrunkOverlay,
  readRecordsLocation,
  recordTrailFromState,
  recordsHref,
  shrinkOverlayNavigation,
  stepOverlayNavigation,
  type RecordCrumb,
} from "./recordsLocation";

const family: RecordCrumb = { id: 3, name: "Family" };
const trip: RecordCrumb = { id: 7, name: "Summer Trip", posterUrl: "/poster", backdropUrl: "/backdrop" };

describe("Record location", () => {
  it("round-trips the folder and overlay through the URL and keeps defaults out of it", () => {
    expect(recordsHref(readRecordsLocation(""))).toBe("/records");
    const location = readRecordsLocation("?folder=7&photo=12");
    expect(location).toEqual({
      folderId: 7,
      overlay: { kind: "photo", assetId: 12 },
    });
    expect(recordsHref(location)).toBe("/records?folder=7&photo=12");
  });

  it("ignores malformed or legacy view values instead of opening another folder", () => {
    expect(readRecordsLocation("?folder=-2&kind=music&sort=size&play=1.5")).toEqual({
      folderId: 0,
      overlay: null,
    });
  });

  it("opens a child folder as a new entry that carries its breadcrumb trail", () => {
    const current = readRecordsLocation("?folder=3");
    const navigation = openFolderNavigation(current, [family], trip);
    expect(navigation).toEqual({
      mode: "push",
      href: "/records?folder=7",
      state: historyStateWithRecordTrail({}, [family, trip]),
    });
    if (navigation.mode === "back") throw new Error("expected a push");
    expect(recordTrailFromState(navigation.state, 7)).toEqual([family, trip]);
  });

  it("restores a trail only for the folder the entry names", () => {
    const state = historyStateWithRecordTrail({ other: true }, [family, trip]);
    expect(recordTrailFromState(state, 7)).toEqual([family, trip]);
    expect(recordTrailFromState(state, 3)).toBeNull();
    expect(recordTrailFromState(null, 7)).toBeNull();
    expect(recordTrailFromState(null, 0)).toEqual([]);
  });

  it("opens a breadcrumb ancestor, or the root, as a new entry", () => {
    const current = readRecordsLocation("?folder=7&play=4");
    expect(openCrumbNavigation(current, [family, trip], 0)).toMatchObject({
      mode: "push",
      href: "/records?folder=3",
    });
    expect(openCrumbNavigation(current, [family, trip], -1)).toMatchObject({ mode: "push", href: "/records" });
  });

  it("closes an overlay it opened by going back to the folder entry below it", () => {
    const folderState = historyStateWithRecordTrail({}, [family, trip]);
    const folder = readRecordsLocation("?folder=7");
    const open = openOverlayNavigation(folder, folderState, { kind: "video", assetId: 21 });
    expect(open).toMatchObject({ mode: "push", href: "/records?folder=7&play=21" });
    if (open.mode === "back") throw new Error("expected a push");

    const playing = readRecordsLocation("?folder=7&play=21");
    const step = stepOverlayNavigation(playing, open.state, 22);
    expect(step).toEqual({ mode: "replace", href: "/records?folder=7&play=22", state: open.state });

    const close = closeOverlayNavigation(readRecordsLocation("?folder=7&play=22"), open.state);
    expect(close.mode).toBe("back");
    if (close.mode !== "back") throw new Error("expected back");
    expect(close.fallback.href).toBe("/records?folder=7");
    expect(recordTrailFromState(close.fallback.state, 7)).toEqual([family, trip]);
  });

  it("replaces a pasted overlay link with its folder, since no folder entry lies below it", () => {
    const pasted = readRecordsLocation("?folder=7&photo=30");
    expect(closeOverlayNavigation(pasted, null)).toEqual({ mode: "replace", href: "/records?folder=7", state: {} });
  });

  it("opens a Continue watching video over its own folder, and closing it goes back", () => {
    const current = readRecordsLocation("?folder=3");
    const open = openFolderVideoNavigation(current, 7, 21);
    expect(open).toMatchObject({ mode: "push", href: "/records?folder=7&play=21" });
    if (open.mode === "back") throw new Error("expected a push");
    expect(recordTrailFromState(open.state, 7)).toBeNull();
    expect(closeOverlayNavigation(readRecordsLocation("?folder=7&play=21"), open.state).mode).toBe("back");
  });

  it("moves an open overlay instead of stacking a second one", () => {
    const playing = readRecordsLocation("?folder=7&play=21");
    expect(openOverlayNavigation(playing, {}, { kind: "video", assetId: 23 })).toMatchObject({
      mode: "replace",
      href: "/records?folder=7&play=23",
    });
  });

  it("keeps the entry of a shrunk video until it closes or something opens in its place", () => {
    const folder = readRecordsLocation("?folder=3");
    const opened = openOverlayNavigation(folder, {}, { kind: "video", assetId: 4 });
    if (opened.mode === "back") throw new Error("expected a push");
    const shrunk = shrinkOverlayNavigation(readRecordsLocation("?folder=3&play=4"), opened.state);
    if (shrunk.mode === "back") throw new Error("expected a replacement");
    expect(shrunk).toMatchObject({ mode: "replace", href: "/records?folder=3" });
    expect(closeOverlayNavigation(folder, shrunk.state)).toMatchObject({ mode: "back" });

    const photo = openOverlayNavigation(folder, shrunk.state, { kind: "photo", assetId: 9 });
    expect(overShrunkOverlay(photo, folder, shrunk.state)).toMatchObject({
      mode: "replace",
      href: "/records?folder=3&photo=9",
    });
    // A video from a pasted link has no entry of its own, so its folder stays in the history.
    expect(overShrunkOverlay(photo, folder, {})).toBe(photo);
  });
});
