import { describe, expect, it } from "vitest";

import type {
  RemoteFetchEdition,
  RemoteFetchFileDecision,
  RemoteWorkDetail,
  RemoteWorkSavePlan,
  RemoteWorkSavePlanItem,
} from "@/lib/api";
import {
  createDemoRemoteFetchPlan,
  createRemoteFetchDraft,
  createRemoteFetchRequestId,
  editionLocalRoots,
  familyLocalEditions,
  remoteFetchConflictItems,
  remoteFetchExtensions,
  remoteFetchExtensionSelection,
  remoteFetchEditionRemoteCode,
  remoteFetchPlanKey,
  remoteFetchReadiness,
  selectRemoteFetchEdition,
  selectableFetchTargetRoots,
  setRemoteFetchExtensionIncluded,
  withRemoteFetchPlan,
} from "./remoteFetchWorkspaceModel";

describe("remote fetch workspace model", () => {
  it("uses the checked source code while keeping the selected local edition", () => {
    const remoteDetail = detail("RJ00000002");
    const mappedPlan = { ...plan("RJ00000001"), editionCode: "RJ00000001", remoteCode: "RJ00000002" };
    mappedPlan.preparation.editions = [
      {
        workId: 1,
        primaryCode: "RJ00000001",
        title: "Example Work",
        metadataLanguage: "CHI_HANS",
        editionLabel: "Chinese",
        translationKind: "unknown",
        classificationSource: "dlsite",
        makerId: "",
        originMakerId: "",
        origin: false,
        localRoots: [],
        sources: [
          {
            sourceId: 7,
            sourceCode: "example_remote_a",
            displayName: "Example Remote A",
            status: "available",
            remoteId: "2",
            primaryCode: "RJ00000002",
            editionCode: "RJ00000001",
            remoteCode: "RJ00000002",
            title: "Example Work",
            coverUrl: "",
            workId: 1,
            hasRemote: true,
            hasTracked: false,
            hasCache: false,
            hasLocal: false,
            error: "",
            elapsedMs: 0,
          },
        ],
      },
    ];
    expect(remoteFetchEditionRemoteCode(mappedPlan.preparation, 7, "RJ00000001")).toBe("RJ00000002");
    expect(remoteFetchEditionRemoteCode(mappedPlan.preparation, 8, "RJ00000001")).toBe("RJ00000001");
    const draft = createRemoteFetchDraft({
      intent: { sourceId: 7, remoteCode: "RJ00000002" },
      detail: remoteDetail,
      paths: ["track.mp3"],
      plan: mappedPlan,
    });
    expect(draft.intent.editionCode).toBe("RJ00000001");
    expect(draft.intent.remoteCode).toBe("RJ00000002");
    const selected = selectRemoteFetchEdition({
      draft,
      detail: remoteDetail,
      paths: ["track.mp3"],
      editionCode: "RJ00000001",
    });
    expect(selected.intent.editionCode).toBe("RJ00000001");
    expect(selected.intent.remoteCode).toBe("RJ00000002");
  });

  it("creates an opaque Fetch request id", () => {
    expect(createRemoteFetchRequestId(() => "stable-id")).toBe("fetch:stable-id");
  });

  it("keeps the request id while the same draft is reviewed", () => {
    const remoteDetail = detail("REMOTE-1");
    remoteDetail.primaryCode = "RJ00000000";
    const draft = createRemoteFetchDraft({
      intent: { sourceId: 7, remoteCode: "REMOTE-1", canonicalCode: "RJ00000000" },
      detail: remoteDetail,
      paths: ["Disc/01.mp3"],
      plan: plan("REMOTE-1"),
      requestId: "fetch:stable",
    });

    const reviewed = {
      ...draft,
      selectedPaths: new Set(["Disc/01.mp3", "Disc/02.mp3"]),
      targetRoot: "/data/REMOTE-1",
      planDirty: true,
    };

    expect(reviewed.requestId).toBe("fetch:stable");
    expect(reviewed.intent.remoteCode).toBe("REMOTE-1");
    expect(reviewed.intent.canonicalCode).toBe("RJ00000000");
  });

  it("starts a distinct idempotency scope when the selected edition changes", () => {
    const draft = createRemoteFetchDraft({
      intent: { sourceId: 7, remoteCode: "REMOTE-1" },
      detail: detail("REMOTE-1"),
      paths: ["01.mp3"],
      plan: plan("REMOTE-1"),
      requestId: "fetch:first-edition",
    });

    const changed = selectRemoteFetchEdition({
      draft,
      detail: detail("REMOTE-2"),
      paths: ["02.mp3"],
      requestId: "fetch:second-edition",
    });

    expect(changed.requestId).toBe("fetch:second-edition");
    expect(changed.intent.remoteCode).toBe("REMOTE-2");
    expect(changed.plan).toBeNull();
    expect(Array.from(changed.selectedPaths)).toEqual(["02.mp3"]);
  });

  it("builds a local-only preview plan for demo Fetch", () => {
    const remoteDetail = detail("REMOTE-1");
    remoteDetail.primaryCode = "RJ00000000";
    remoteDetail.languageEditions = [
      {
        remoteCode: "RJ00000000",
        language: "JPN",
        label: "Japanese",
        displayOrder: 0,
        current: true,
        origin: true,
      },
    ];
    remoteDetail.tracks = [
      {
        type: "folder",
        title: "Disc",
        hash: "",
        streamUrl: "",
        downloadUrl: "",
        durationSeconds: null,
        sizeBytes: null,
        cacheLocationId: null,
        cachePath: "",
        cacheAvailable: false,
        localLocationId: null,
        localPath: "",
        localAvailable: false,
        children: [
          {
            type: "audio",
            title: "01.mp3",
            hash: "track",
            streamUrl: "https://demo.invalid/01.mp3",
            downloadUrl: "https://demo.invalid/01.mp3",
            durationSeconds: 60,
            sizeBytes: 1024,
            cacheLocationId: null,
            cachePath: "",
            cacheAvailable: false,
            localLocationId: null,
            localPath: "",
            localAvailable: false,
            children: [],
          },
        ],
      },
    ];

    const preview = createDemoRemoteFetchPlan({ detail: remoteDetail, paths: ["Disc/01.mp3"] });

    expect(preview.saveRoot).toBe("/data/demo-preview/RJ00000000");
    expect(preview.summary).toMatchObject({ total: 1, promote: 1, conflict: 0 });
    expect(preview.items[0]).toMatchObject({
      action: "preview",
      status: "preview only",
      targetPath: "/data/demo-preview/RJ00000000/Disc/01.mp3",
    });
    expect(preview.preparation.warnings[0]).toContain("preview-only");
  });

  it("reports complete and partial extension selections", () => {
    const paths = ["Disc/01.MP3", "Disc/02.mp3", "Disc/cover.jpg"];

    expect(remoteFetchExtensionSelection(paths, new Set(["Disc/01.MP3"]), "mp3")).toEqual({
      count: 2,
      checked: false,
      indeterminate: true,
    });
    expect(remoteFetchExtensionSelection(paths, new Set(["Disc/01.MP3", "Disc/02.mp3"]), "MP3")).toEqual({
      count: 2,
      checked: true,
      indeterminate: false,
    });
  });

  it("lists the extensions present, most common first", () => {
    const paths = ["Disc/01.MP3", "Disc/02.mp3", "Disc/cover.jpg", "Disc/README", "Disc\\03.wav", "Disc/.hidden"];

    expect(remoteFetchExtensions(paths)).toEqual([
      { extension: "mp3", count: 2 },
      { extension: "jpg", count: 1 },
      { extension: "wav", count: 1 },
    ]);
  });

  it("changes one extension without discarding other selected files", () => {
    const paths = ["Disc/01.mp3", "Disc/02.flac", "Disc/cover.jpg"];
    const selected = new Set(["Disc/cover.jpg"]);

    const included = setRemoteFetchExtensionIncluded(paths, selected, "mp3", true);
    expect(Array.from(included).sort()).toEqual(["Disc/01.mp3", "Disc/cover.jpg"]);

    const excluded = setRemoteFetchExtensionIncluded(paths, included, "mp3", false);
    expect(Array.from(excluded)).toEqual(["Disc/cover.jpg"]);
  });
});

function detail(remoteCode: string): RemoteWorkDetail {
  return {
    sourceId: 7,
    sourceCode: "example_remote",
    sourceName: "Example Remote",
    remoteId: remoteCode,
    primaryCode: remoteCode,
    remoteCode,
    title: "Synthetic work",
    coverUrl: "",
    sourceUrl: "",
    publicWorkUrl: "",
    circle: "Synthetic circle",
    rating: null,
    sales: null,
    price: null,
    ageRating: "unknown",
    releaseDate: "",
    durationSeconds: null,
    tags: [],
    voiceActors: [],
    importStatus: "remote",
    workId: null,
    metadataPresentation: { defaultVariantKey: "", variants: [] },
    tracks: [],
    languageEditions: [],
  };
}

function plan(code: string): RemoteWorkSavePlan {
  return {
    sourceId: 7,
    primaryCode: code,
    saveRoot: `/data/${code}`,
    fetchRoot: { rootPath: "", status: "not_applicable", conflict: false, message: "" },
    localFiles: [],
    items: [],
    summary: { total: 0, skipExisting: 0, cacheHit: 0, cacheDownload: 0, promote: 0, conflict: 0 },
    preparation: {
      requestedCode: code,
      canonicalCode: code,
      metadataStatus: "complete",
      warnings: [],
      editions: [],
    },
  };
}

describe("Fetch target folders", () => {
  const root = (id: number, rootPath: string, state: "active" | "pending_cleanup" | "ignored") => ({
    id,
    fileSourceId: 1,
    rootPath,
    role: "external" as const,
    state,
    availability: "available" as const,
    primary: false,
  });

  it("offers only folders the server accepts as a target", () => {
    const edition = {
      localRoots: [
        root(1, "Library/RJ00000000", "active"),
        root(2, "Archive/RJ00000000", "pending_cleanup"),
        root(3, "Ignored/RJ00000000", "ignored"),
        root(4, "remote/RJ00000000", "active"),
      ],
    };

    expect(selectableFetchTargetRoots(edition, "remote/RJ00000000").map((item) => item.rootPath)).toEqual([
      "Library/RJ00000000",
    ]);
    expect(editionLocalRoots(edition)).toHaveLength(4);
  });

  it("treats a missing folder list as empty", () => {
    expect(editionLocalRoots({ localRoots: null })).toEqual([]);
    expect(editionLocalRoots(undefined)).toEqual([]);
    expect(selectableFetchTargetRoots({ localRoots: null }, "remote/RJ00000000")).toEqual([]);
  });
});

describe("Fetch plan and selection", () => {
  const draft = (reviewed = plan("RJ00000001")) =>
    createRemoteFetchDraft({
      intent: { sourceId: 7, remoteCode: "RJ00000001" },
      detail: detail("RJ00000001"),
      paths: ["01.mp3", "02.mp3"],
      plan: reviewed,
      requestId: "fetch:stable",
    });
  const idle = { readOnly: false, busy: false, publishing: false, planFailed: false };

  it("drops a plan made for a selection that has changed since", () => {
    const requested = { ...draft(), selectedPaths: new Set(["01.mp3"]), planDirty: true };
    const key = remoteFetchPlanKey(requested);
    const answer = { ...plan("RJ00000001"), saveRoot: "/data/answer" };

    const edited = { ...requested, selectedPaths: new Set(["02.mp3"]) };
    expect(withRemoteFetchPlan(edited, answer, key)).toBe(edited);
    expect(withRemoteFetchPlan({ ...requested, targetRoot: "/data/other" }, answer, key).plan?.saveRoot).toBe(
      "/data/RJ00000001",
    );

    const applied = withRemoteFetchPlan(requested, answer, key);
    expect(applied.plan?.saveRoot).toBe("/data/answer");
    expect(applied.planDirty).toBe(false);
  });

  it("is ready only once the current plan answers the selection without a conflict", () => {
    const reviewed = draft();
    const edited = { ...reviewed, planDirty: true };
    const conflicting = plan("RJ00000001");
    conflicting.summary.conflict = 1;

    expect(remoteFetchReadiness({ ...idle, draft: reviewed })).toBe("ready");
    expect(remoteFetchReadiness({ ...idle, draft: reviewed, readOnly: true })).toBe("read_only");
    expect(remoteFetchReadiness({ ...idle, draft: reviewed, busy: true })).toBe("checking");
    expect(remoteFetchReadiness({ ...idle, draft: reviewed, busy: true, publishing: true })).toBe("publishing");
    expect(remoteFetchReadiness({ ...idle, draft: edited })).toBe("checking");
    expect(remoteFetchReadiness({ ...idle, draft: edited, planFailed: true })).toBe("failed");
    expect(remoteFetchReadiness({ ...idle, draft: { ...edited, selectedPaths: new Set<string>() } })).toBe("empty");
    expect(remoteFetchReadiness({ ...idle, draft: draft(conflicting) })).toBe("blocked");
  });

  it("keeps a decided conflict on the list, open again once the plan says it remains", () => {
    const item = (itemKey: string, targetConflict: boolean) =>
      ({
        itemKey,
        targetConflict,
        resolution: "auto",
        remoteSourceId: 7,
        targetPath: itemKey,
      }) as RemoteWorkSavePlanItem;
    const reviewed = { ...plan("RJ00000001"), items: [item("a", true), item("b", true), item("c", false)] };
    const decisions: Record<string, RemoteFetchFileDecision> = {
      b: { itemKey: "b", sourceId: 7, resolution: "rename", targetPath: "b" },
    };
    const open = (planCurrent: boolean) =>
      remoteFetchConflictItems(reviewed, decisions, planCurrent).map((entry) => [entry.item.itemKey, entry.open]);

    expect(open(false)).toEqual([
      ["a", true],
      ["b", false],
    ]);
    expect(open(true)).toEqual([
      ["a", true],
      ["b", true],
    ]);
  });

  it("names the editions stored in the library, without folders waiting for cleanup", () => {
    const edition = (primaryCode: string, states: ("active" | "pending_cleanup" | "ignored")[]) =>
      ({
        primaryCode,
        localRoots: states.map((state, index) => ({ id: index, rootPath: `Library/${primaryCode}/${index}`, state })),
      }) as RemoteFetchEdition;
    const preparation = {
      ...plan("RJ00000002").preparation,
      editions: [
        edition("RJ00000001", ["pending_cleanup", "active"]),
        edition("RJ00000002", ["active"]),
        edition("RJ00000003", ["ignored"]),
        edition("RJ00000004", []),
      ],
    };

    expect(
      familyLocalEditions(preparation, "rj00000002").map(({ edition: { primaryCode }, rootPaths, selected }) => ({
        primaryCode,
        rootPaths,
        selected,
      })),
    ).toEqual([
      { primaryCode: "RJ00000001", rootPaths: ["Library/RJ00000001/1"], selected: false },
      { primaryCode: "RJ00000002", rootPaths: ["Library/RJ00000002/0"], selected: true },
    ]);
    expect(familyLocalEditions(null, "RJ00000002")).toEqual([]);
  });
});
