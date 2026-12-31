import i18n from "@/i18n";
import {
  type RemoteFetchFileDecision,
  type RemoteFetchEdition,
  type RemoteFetchLocalRoot,
  type RemoteFetchPreparation,
  type RemoteLanguageEdition,
  type RemoteWorkDetail,
  type RemoteWorkSavePlan,
  type RemoteWorkSavePlanItem,
  type SourceAvailabilitySource,
} from "../../../lib/api";
import { buildRemoteTree, flattenTreeFiles, type TreeNode } from "../media/mediaTreeModel";
import { formatRemoteFetchPlanConflict, hasRemoteFetchConflicts } from "../../../lib/remoteFetchPlan";

/** The folders an edition is stored in, also when a response omits the list. */
export function editionLocalRoots(
  edition: { localRoots?: RemoteFetchLocalRoot[] | null } | null | undefined,
): RemoteFetchLocalRoot[] {
  return edition?.localRoots ?? [];
}

/**
 * The folders a Fetch can publish into besides its planned root. The server
 * accepts only an active folder of the edition as a target.
 */
export function selectableFetchTargetRoots(
  edition: { localRoots?: RemoteFetchLocalRoot[] | null } | null | undefined,
  plannedRoot: string,
) {
  return editionLocalRoots(edition).filter((root) => root.state === "active" && root.rootPath !== plannedRoot);
}

export type FetchIntent = {
  sourceId: number;
  remoteCode: string;
  editionCode?: string;
  sourceDisplayName?: string;
  canonicalCode?: string;
  detail?: RemoteWorkDetail;
  excludeExtensions?: string[];
};

export type RemoteFetchDraft = {
  intent: FetchIntent;
  detail: RemoteWorkDetail;
  selectedPaths: Set<string>;
  selectedLocalPaths: Set<string>;
  targetRoot: string;
  plan: RemoteWorkSavePlan | null;
  preparation: RemoteFetchPreparation;
  decisions: Record<string, RemoteFetchFileDecision>;
  planDirty: boolean;
  message: string;
  requestId: string;
};

export type RemoteFetchExtensionSelection = {
  count: number;
  checked: boolean;
  indeterminate: boolean;
};

/** What a Fetch draft waits for, or `ready` once its reviewed plan can be submitted. */
export type RemoteFetchReadiness = "publishing" | "empty" | "failed" | "checking" | "blocked" | "read_only" | "ready";

/** An edition of the work's family that already has a folder in the library. */
export type FamilyLocalEdition = {
  edition: RemoteFetchEdition;
  rootPaths: string[];
  /** Whether it is the edition the Fetch would download. */
  selected: boolean;
};

/**
 * The editions of the family stored in the library, so a viewer sees that a
 * Fetch adds another copy. A folder waiting for cleanup or ignored does not count.
 */
export function familyLocalEditions(
  preparation: RemoteFetchPreparation | null | undefined,
  selectedEditionCode: string,
): FamilyLocalEdition[] {
  return (preparation?.editions ?? []).flatMap((edition) => {
    const rootPaths = editionLocalRoots(edition)
      .filter((root) => root.state === "active")
      .map((root) => root.rootPath);
    if (rootPaths.length === 0) return [];
    return [
      { edition, rootPaths, selected: edition.primaryCode.toUpperCase() === selectedEditionCode.trim().toUpperCase() },
    ];
  });
}

/** Names everything a plan answers, so a plan is applied only to the draft it was made for. */
export function remoteFetchPlanKey(draft: RemoteFetchDraft) {
  return JSON.stringify({
    request: draft.requestId,
    source: draft.intent.sourceId,
    code: remoteDetailActionCode(draft.detail),
    edition: draft.intent.editionCode ?? "",
    remote: Array.from(draft.selectedPaths).sort(),
    local: Array.from(draft.selectedLocalPaths).sort(),
    targetRoot: draft.targetRoot,
    decisions: Object.values(draft.decisions).sort((left, right) => left.itemKey.localeCompare(right.itemKey)),
  });
}

export function remoteFetchSelectedCount(draft: Pick<RemoteFetchDraft, "selectedPaths" | "selectedLocalPaths">) {
  return draft.selectedPaths.size + draft.selectedLocalPaths.size;
}

/** Whether the draft's plan no longer answers its selection and has to be made again. */
export function remoteFetchNeedsPlan(draft: RemoteFetchDraft) {
  return (!draft.plan || draft.planDirty) && remoteFetchSelectedCount(draft) > 0;
}

/** The draft with `plan`, or unchanged when it was edited after the plan was requested. */
export function withRemoteFetchPlan(draft: RemoteFetchDraft, plan: RemoteWorkSavePlan, planKey: string) {
  if (remoteFetchPlanKey(draft) !== planKey) return draft;
  return {
    ...draft,
    plan,
    preparation: plan.preparation,
    planDirty: false,
    message: formatRemoteFetchPreparation(plan),
  };
}

/** The decision made for a planned file, or the one its plan already follows. */
export function remoteFetchItemDecision(
  decisions: Record<string, RemoteFetchFileDecision>,
  item: RemoteWorkSavePlanItem,
): RemoteFetchFileDecision {
  return (
    decisions[item.itemKey] ?? {
      itemKey: item.itemKey,
      sourceId: item.remoteSourceId,
      resolution: item.resolution || "auto",
      targetPath: item.targetPath,
    }
  );
}

/**
 * The files whose target conflicts, with those already decided so the decision
 * can still be changed. A decided file stays open once the current plan says
 * its conflict remains, such as a new name that is taken as well.
 */
export function remoteFetchConflictItems(
  plan: RemoteWorkSavePlan | null | undefined,
  decisions: Record<string, RemoteFetchFileDecision>,
  planCurrent: boolean,
) {
  return (plan?.items ?? []).flatMap((item) => {
    const decided = remoteFetchItemDecision(decisions, item).resolution !== "auto";
    if (!item.targetConflict && !decided) return [];
    return [{ item, open: item.targetConflict && (planCurrent || !decided) }];
  });
}

export function remoteFetchExtensionSelection(
  paths: string[],
  selectedPaths: ReadonlySet<string>,
  extension: string,
): RemoteFetchExtensionSelection {
  const suffix = `.${extension.toLowerCase()}`;
  const matching = paths.filter((path) => path.toLowerCase().endsWith(suffix));
  const selected = matching.filter((path) => selectedPaths.has(path)).length;
  return {
    count: matching.length,
    checked: matching.length > 0 && selected === matching.length,
    indeterminate: selected > 0 && selected < matching.length,
  };
}

export function setRemoteFetchExtensionIncluded(
  paths: string[],
  selectedPaths: ReadonlySet<string>,
  extension: string,
  included: boolean,
) {
  const suffix = `.${extension.toLowerCase()}`;
  const next = new Set(selectedPaths);
  for (const path of paths) {
    if (!path.toLowerCase().endsWith(suffix)) continue;
    if (included) next.add(path);
    else next.delete(path);
  }
  return next;
}

// File-type filters list the extensions actually present, most common first.
export function remoteFetchExtensions(paths: string[]) {
  const counts = new Map<string, number>();
  for (const path of paths) {
    const name = path.split(/[\\/]/).pop() ?? "";
    const dot = name.lastIndexOf(".");
    if (dot <= 0 || dot === name.length - 1) continue;
    const extension = name.slice(dot + 1).toLowerCase();
    counts.set(extension, (counts.get(extension) ?? 0) + 1);
  }
  return Array.from(counts, ([extension, count]) => ({ extension, count })).sort(
    (left, right) => right.count - left.count || left.extension.localeCompare(right.extension),
  );
}

// Returns null when no selected file reports a size, so the UI can omit the total.
export function remoteFetchSelectedBytes(root: TreeNode, selectedPaths: ReadonlySet<string>) {
  let total = 0;
  let known = false;
  const visit = (node: TreeNode) => {
    for (const file of node.files) {
      if (!selectedPaths.has(file.sourcePath) || file.sizeBytes === null) continue;
      total += file.sizeBytes;
      known = true;
    }
    for (const child of node.children.values()) visit(child);
  };
  visit(root);
  return known ? total : null;
}

export function remoteFetchReadiness({
  draft,
  readOnly,
  busy,
  publishing,
  planFailed,
}: {
  draft: RemoteFetchDraft;
  readOnly: boolean;
  /** Whether a command runs, such as loading another edition. */
  busy: boolean;
  publishing: boolean;
  planFailed: boolean;
}): RemoteFetchReadiness {
  if (publishing) return "publishing";
  if (busy) return "checking";
  if (remoteFetchSelectedCount(draft) === 0) return "empty";
  if (remoteFetchNeedsPlan(draft)) return planFailed ? "failed" : "checking";
  if (draft.plan && hasRemoteFetchConflicts(draft.plan)) return "blocked";
  return readOnly ? "read_only" : "ready";
}

export function createRemoteFetchRequestId(randomUUID?: () => string) {
  const uuid =
    randomUUID ??
    (typeof globalThis.crypto?.randomUUID === "function" ? () => globalThis.crypto.randomUUID() : undefined);
  const random = uuid ? uuid() : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
  return `fetch:${random}`;
}

export function createRemoteFetchDraft({
  intent,
  detail,
  paths,
  plan,
  requestId = createRemoteFetchRequestId(),
}: {
  intent: FetchIntent;
  detail: RemoteWorkDetail;
  paths: string[];
  plan: RemoteWorkSavePlan;
  requestId?: string;
}): RemoteFetchDraft {
  return {
    intent: {
      ...intent,
      editionCode: plan.editionCode || plan.primaryCode,
      remoteCode: plan.remoteCode || remoteDetailActionCode(detail),
      detail,
    },
    detail,
    selectedPaths: new Set(paths),
    selectedLocalPaths: new Set(),
    targetRoot: "",
    plan,
    preparation: plan.preparation,
    decisions: {},
    planDirty: false,
    message: formatRemoteFetchPreparation(plan),
    requestId,
  };
}

export function selectRemoteFetchEdition({
  draft,
  detail,
  paths,
  editionCode,
  requestId = createRemoteFetchRequestId(),
}: {
  draft: RemoteFetchDraft;
  detail: RemoteWorkDetail;
  paths: string[];
  editionCode?: string;
  requestId?: string;
}): RemoteFetchDraft {
  return {
    ...draft,
    intent: {
      ...draft.intent,
      editionCode: editionCode || detail.primaryCode,
      remoteCode: remoteDetailActionCode(detail),
      detail,
    },
    detail,
    selectedPaths: new Set(paths),
    selectedLocalPaths: new Set(),
    targetRoot: "",
    plan: null,
    decisions: {},
    planDirty: false,
    message: "",
    requestId,
  };
}

export function createDemoRemoteFetchPlan({
  detail,
  paths,
  targetRoot = "",
}: {
  detail: RemoteWorkDetail;
  paths: string[];
  targetRoot?: string;
}): RemoteWorkSavePlan {
  const requestedCode = remoteDetailActionCode(detail) || detail.remoteId || "demo-work";
  const canonicalCode = detail.primaryCode || requestedCode;
  const saveRoot = normalizeDemoFetchRoot(targetRoot, canonicalCode);
  const tree = buildRemoteTree(detail.tracks, { sourceId: detail.sourceId, workCode: remoteDetailActionCode(detail) });
  const filesByPath = new Map(flattenTreeFiles(tree).map((file) => [file.sourcePath, file]));
  const source = demoSourceAvailability(detail);
  const items = Array.from(new Set(paths)).map((path, index) => {
    const file = filesByPath.get(path);
    const normalizedPath = path.replace(/^[\\/]+/, "");
    const targetPath = `${saveRoot}/${normalizedPath}`;
    return {
      itemKey: `demo:${detail.sourceId}:${canonicalCode}:${index + 1}`,
      path,
      kind: file?.kind || "file",
      sizeBytes: file?.sizeBytes ?? null,
      sourceKind: "remote",
      action: "preview",
      status: "preview only",
      sourcePath: path,
      localSourcePath: "",
      cachePath: file?.cachePath || "",
      targetPath,
      mediaItemId: file?.mediaItemId ?? -(index + 1),
      localPaths: [],
      targetExists: false,
      targetConflict: false,
      targetConflictReason: "",
      targetSizeBytes: null,
      originalTargetPath: targetPath,
      resolution: "auto" as const,
      remoteSourceId: detail.sourceId,
      remoteSourceCode: detail.sourceCode,
      remoteSourceName: detail.sourceName,
      remotePath: path,
      sourceOptions: [
        {
          sourceId: source.sourceId,
          sourceCode: source.sourceCode,
          sourceName: source.displayName,
          path,
          sizeBytes: file?.sizeBytes ?? null,
        },
      ],
    };
  });
  const preparation = createDemoFetchPreparation(detail, requestedCode, canonicalCode, source);
  return {
    sourceId: detail.sourceId,
    primaryCode: canonicalCode,
    saveRoot,
    fetchRoot: { rootPath: "", status: "not_applicable", conflict: false, message: "" },
    localFiles: [],
    items,
    summary: {
      total: items.length,
      skipExisting: 0,
      cacheHit: 0,
      cacheDownload: 0,
      promote: items.length,
      conflict: 0,
    },
    preparation,
  };
}

export function remoteDetailActionCode(detail: RemoteWorkDetail) {
  return detail.remoteCode || detail.primaryCode || detail.remoteId;
}

export function remoteFetchEditionRemoteCode(
  preparation: RemoteFetchPreparation,
  sourceId: number,
  editionCode: string,
) {
  const edition = preparation.editions.find((item) => item.primaryCode.toUpperCase() === editionCode.toUpperCase());
  const source = edition?.sources.find((item) => item.sourceId === sourceId && item.status === "available");
  return source?.remoteCode || source?.primaryCode || editionCode;
}

export function formatRemoteFetchPreparation(plan: RemoteWorkSavePlan) {
  if (hasRemoteFetchConflicts(plan)) return formatRemoteFetchPlanConflict(plan);
  const editions = plan.preparation?.editions.length ?? 0;
  const local = plan.localFiles.length;
  const warning = plan.preparation?.warnings[0];
  const summary = `Review ${editions || 1} language ${editions === 1 ? "edition" : "editions"}, ${local} local files, and the planned result before fetching.`;
  return warning ? `${summary} Metadata is ${plan.preparation.metadataStatus}: ${warning}` : summary;
}

function createDemoFetchPreparation(
  detail: RemoteWorkDetail,
  requestedCode: string,
  canonicalCode: string,
  source: SourceAvailabilitySource,
): RemoteFetchPreparation {
  const languageEditions =
    detail.languageEditions.length > 0
      ? detail.languageEditions
      : [
          {
            remoteCode: canonicalCode,
            language: "",
            label: i18n.t("remoteFetch.originEdition"),
            displayOrder: 0,
            current: true,
            origin: true,
          } satisfies RemoteLanguageEdition,
        ];
  const editions: RemoteFetchEdition[] = languageEditions.map((edition) => ({
    workId: detail.workId ?? 0,
    primaryCode: edition.remoteCode || canonicalCode,
    title: detail.title,
    metadataLanguage: edition.language,
    editionLabel: edition.label || i18n.t(edition.origin ? "remoteFetch.originEdition" : "remoteFetch.languageEdition"),
    translationKind: edition.origin ? "origin" : "unknown",
    classificationSource: "demo-preview",
    makerId: "",
    originMakerId: "",
    origin: edition.origin,
    localRoots: [],
    sources: [source],
  }));
  return {
    requestedCode,
    canonicalCode,
    metadataStatus: "complete",
    warnings: [i18n.t("remoteFetch.demoPreviewOnly")],
    editions,
  };
}

function demoSourceAvailability(detail: RemoteWorkDetail): SourceAvailabilitySource {
  return {
    sourceId: detail.sourceId,
    sourceCode: detail.sourceCode,
    displayName: detail.sourceName,
    status: "available",
    remoteId: detail.remoteId,
    primaryCode: detail.primaryCode || detail.remoteCode,
    title: detail.title,
    coverUrl: detail.coverUrl,
    workId: detail.workId,
    hasRemote: true,
    hasTracked: false,
    hasCache: false,
    hasLocal: false,
    error: "",
    elapsedMs: 0,
  };
}

function normalizeDemoFetchRoot(targetRoot: string, code: string) {
  const trimmed = targetRoot.trim().replace(/[\\/]+$/, "");
  if (trimmed) return trimmed;
  const safeCode = code.replace(/[^A-Za-z0-9._-]+/g, "_") || "work";
  return `/data/demo-preview/${safeCode}`;
}
