import type { TFunction } from "i18next";

import { remoteSourceVisibilityKey, type SourceVisibilityKey } from "@/components/source-visibility/sourceVisibility";
import type { LibrarySource, MediaItem, RemoteWorkDetail, SourceAvailabilitySource, WorkDetail } from "@/lib/api";
import { isLocalOffline } from "@/lib/localAvailability";
import { remoteSourceServesFiles } from "@/lib/remoteSourceCapabilities";

export type DetailSourceIntent = "local" | "tracked" | `remote-source:${number}`;

export type SourceTabInfo = {
  key: string;
  label: string;
  sourceName?: string;
  fileSourceId: number | null;
  kind?: "local" | "remote" | "tracked" | "no_source";
  presence?: NonNullable<WorkDetail["sourcePresence"]>[number];
  status: "available" | "degraded" | "unavailable";
  statusLabel: string;
  /** A local tab whose files are all on an offline storage pool. */
  offline?: boolean;
  /** The viewer's visibility preference this tab follows. */
  visibilityKey?: SourceVisibilityKey;
  /** False for a placeholder the strip hides unless the viewer always shows it. */
  autoVisible?: boolean;
};

export type TrackedPresence = NonNullable<WorkDetail["sourcePresence"]>[number];

export type TrackedPresenceOption = {
  key: string;
  presence: TrackedPresence;
  label: string;
  forked: boolean;
  status: SourceTabInfo["status"];
  statusLabel: string;
};

export type RemoteSourceAvailability = {
  source: LibrarySource;
  summary: SourceAvailabilitySource;
  detail?: RemoteWorkDetail;
  loading?: boolean;
  /** Why the source's details did not load. */
  error?: unknown;
  treeLoading?: boolean;
  /** Why its file tree did not load. */
  treeError?: unknown;
};

export type ReforkTarget = {
  current: RemoteSourceAvailability | null;
  next: RemoteSourceAvailability;
};

/**
 * One unchecked entry for each remote source that holds files, the detail
 * page's remote source tabs before availability answers. A source without
 * files, such as a DLTree index, gets no tab.
 */
export function seedRemoteSourceAvailability(
  sources: LibrarySource[],
  workCode: string,
  preview?: { title: string; coverUrl: string } | null,
): RemoteSourceAvailability[] {
  return sources.filter(remoteSourceServesFiles).map((source) => ({
    source,
    summary: {
      sourceId: source.id,
      sourceCode: source.code,
      displayName: source.displayName,
      status: "unknown" as const,
      remoteId: "",
      primaryCode: workCode,
      title: preview?.title ?? "",
      coverUrl: preview?.coverUrl ?? "",
      workId: null,
      hasRemote: false,
      hasTracked: false,
      hasCache: false,
      hasLocal: false,
      error: "",
      elapsedMs: 0,
    },
  }));
}

export function sourceTabStatusClass(status: SourceTabInfo["status"]) {
  if (status === "available") return "bg-success";
  if (status === "degraded") return "bg-warning";
  return "bg-error";
}

/** Takes the caller's `t`, so a list kept in a memo is built again when the interface language changes. */
export function buildSourceTabs(
  t: TFunction,
  items: MediaItem[],
  remoteSources: RemoteSourceAvailability[] = [],
  sourcePresence: NonNullable<WorkDetail["sourcePresence"]> = [],
  selectedTrackedOption?: TrackedPresenceOption,
): SourceTabInfo[] {
  const localLabel = t("workCard.local");
  const sources = new Map<number, SourceTabInfo>();
  // The local source holding files whose storage pool is offline, if any.
  let offlineSourceId: number | null = null;
  for (const item of items) {
    for (const location of item.locations) {
      if (location.locationType === "local" && isLocalOffline(location.availability))
        offlineSourceId ??= location.fileSourceId;
      if (location.locationType !== "local" || location.availability !== "available") continue;
      if (!sources.has(location.fileSourceId)) {
        sources.set(location.fileSourceId, {
          key: `${location.fileSourceId}:${location.locationType}`,
          label: localLabel,
          sourceName: location.fileSourceName || localLabel,
          fileSourceId: location.fileSourceId,
          kind: "local",
          status: "available",
          statusLabel: t("libraryDetail.sourceStatus.localAvailable"),
          visibilityKey: "local",
        });
      }
    }
  }
  const availableRemotes = remoteSources.filter((remote) => remote.summary.status === "available");
  const pendingRemotes = remoteSources.filter((remote) => ["unknown", "error"].includes(remote.summary.status));
  // Several local file sources (e.g. storage pools) are told apart by name.
  const localTabs = Array.from(sources.values());
  const tabs =
    localTabs.length > 1 ? localTabs.map((tab) => ({ ...tab, label: tab.sourceName ?? tab.label })) : localTabs;
  if (tabs.length === 0 && offlineSourceId !== null) {
    // The files are known but their disk is not mounted; they come back with
    // it. The tab keeps their source, so its folders can still be listed.
    tabs.push({
      key: "local",
      label: localLabel,
      sourceName: localLabel,
      fileSourceId: offlineSourceId,
      kind: "local",
      visibilityKey: "local",
      status: "degraded",
      statusLabel: t("libraryOffline.title"),
      offline: true,
    });
  }
  if (tabs.length === 0) {
    tabs.push({
      key: "local",
      label: localLabel,
      sourceName: localLabel,
      fileSourceId: -1,
      kind: "local",
      visibilityKey: "local",
      status:
        availableRemotes.length > 0 || pendingRemotes.length > 0 || remoteSources.length === 0
          ? "degraded"
          : "unavailable",
      statusLabel:
        availableRemotes.length > 0
          ? t("libraryDetail.sourceStatus.fetchAvailable", { source: availableRemotes[0].source.displayName })
          : pendingRemotes.length > 0 || remoteSources.length === 0
            ? t("libraryDetail.sourceStatus.remotesNeedChecking")
            : t("libraryDetail.sourceStatus.nothingAvailable"),
    });
  }
  const baseTabs: SourceTabInfo[] = [...tabs];
  const trackedOptions = buildTrackedPresenceOptions(t, items, remoteSources, sourcePresence);
  const activeTracked = selectedTrackedOption ?? trackedOptions.find((option) => option.forked) ?? trackedOptions[0];
  const trackedLabel = t("workCard.tracked");
  // Without a tracked presence there is nothing to browse, so the placeholder
  // is shown only when the viewer asks for it.
  baseTabs.push(
    activeTracked
      ? {
          key: "tracked",
          label: trackedLabel,
          sourceName: activeTracked.label,
          fileSourceId: null,
          kind: "tracked",
          presence: activeTracked.presence,
          status: activeTracked.status,
          statusLabel: activeTracked.statusLabel,
          visibilityKey: "tracked",
        }
      : {
          key: "tracked",
          label: trackedLabel,
          sourceName: trackedLabel,
          fileSourceId: null,
          kind: "tracked",
          status: "degraded",
          statusLabel: t("libraryDetail.sourceStatus.noTracked"),
          visibilityKey: "tracked",
          autoVisible: false,
        },
  );
  for (const remote of remoteSources) {
    // A source an administrator turned off is likewise hidden by default.
    const disabled = !remote.source.enabled || remote.summary.status === "disabled";
    const status = disabled
      ? { status: "unavailable" as const, statusLabel: t("libraryDetail.sourceStatus.disabled") }
      : remoteSourceTabStatus(t, remote.summary);
    baseTabs.push({
      key: remoteSourceTabKey(remote.source.id),
      label: remote.source.displayName,
      sourceName: remote.source.displayName,
      fileSourceId: null,
      kind: "remote",
      status: status.status,
      statusLabel: status.statusLabel,
      visibilityKey: remoteSourceVisibilityKey(remote.source.id),
      autoVisible: !disabled,
    });
  }
  return baseTabs;
}

export function buildTrackedPresenceOptions(
  t: TFunction,
  items: MediaItem[],
  remoteSources: RemoteSourceAvailability[],
  sourcePresence: NonNullable<WorkDetail["sourcePresence"]>,
): TrackedPresenceOption[] {
  const availableRemotes = remoteSources.filter((remote) => remote.summary.status === "available");
  return sourcePresence
    .filter((presence) => presence.type === "tracked")
    .map((presence) => {
      const sourceID = trackedPresenceSourceID(presence);
      const matchingRemote = remoteSources.find((remote) => remote.source.id === sourceID);
      const canFork = matchingRemote?.summary.status === "available" || availableRemotes.length > 0;
      const forked = trackedPresenceForked(presence, items);
      return {
        key: trackedPresenceKey(presence),
        presence,
        label: presence.fileSourceName || presence.fileSourceCode || t("workCard.tracked"),
        forked,
        status: forked ? "available" : canFork ? "degraded" : "unavailable",
        statusLabel: forked
          ? t("libraryDetail.sourceStatus.trackedForked")
          : canFork
            ? t("libraryDetail.sourceStatus.trackedReadyToFork")
            : t("libraryDetail.sourceStatus.trackedUnavailable"),
      };
    });
}

export function remoteSourceTabStatus(
  t: TFunction,
  summary: SourceAvailabilitySource,
): Pick<SourceTabInfo, "status" | "statusLabel"> {
  switch (summary.status) {
    case "available":
      return { status: "available", statusLabel: t("libraryDetail.sourceStatus.available") };
    case "unknown":
      return { status: "degraded", statusLabel: t("libraryDetail.sourceStatus.needsChecking") };
    case "error":
      return { status: "degraded", statusLabel: t("workCard.sourceCheckFailed") };
    case "not_found":
      return { status: "unavailable", statusLabel: t("workCard.sourceNotFound") };
    case "disabled":
      return { status: "unavailable", statusLabel: t("libraryDetail.sourceStatus.disabled") };
    default:
      return { status: "unavailable", statusLabel: t("libraryDetail.sourceStatus.unavailable") };
  }
}

export function trackedPresenceSourceID(presence: NonNullable<WorkDetail["sourcePresence"]>[number] | null) {
  return presence?.fileSourceId ?? null;
}

export function trackedPresenceForked(
  presence: NonNullable<WorkDetail["sourcePresence"]>[number] | null,
  items: MediaItem[],
) {
  if (typeof presence?.forked === "boolean") return presence.forked;
  const sourceID = trackedPresenceSourceID(presence);
  if (!sourceID) return false;
  return items.some((item) =>
    item.locations.some(
      (location) =>
        location.fileSourceId === sourceID &&
        location.locationType === "remote_stream" &&
        location.availability === "available",
    ),
  );
}

export function availableForkSources(remoteSources: RemoteSourceAvailability[]) {
  return remoteSources.filter((remote) => remoteSourceCanBrowse(remote.summary));
}

export function remoteSourceForTrackedPresence(
  presence: NonNullable<WorkDetail["sourcePresence"]>[number] | null,
  remoteSources: RemoteSourceAvailability[],
) {
  const sourceID = trackedPresenceSourceID(presence);
  if (!sourceID) return null;
  return remoteSources.find((remote) => remote.source.id === sourceID) ?? null;
}

export function trackedPresenceKey(presence: NonNullable<WorkDetail["sourcePresence"]>[number]) {
  return `tracked:${presence.workId ?? 0}:${presence.fileSourceId ?? 0}:${presence.remoteId ?? ""}:${presence.sourceUrl ?? ""}`;
}

export function remoteSourceCanBrowse(summary: SourceAvailabilitySource) {
  return summary.status === "available";
}

export function remoteSourceTabKey(sourceID: number): `remote-source:${number}` {
  return `remote-source:${sourceID}`;
}

export function remoteAvailabilityRouteCode(summary: SourceAvailabilitySource, fallbackCode: string) {
  return fallbackCode || summary.primaryCode || summary.remoteId;
}

export function currentRemoteSourceWorkCode(
  detail: Pick<RemoteWorkDetail, "remoteCode" | "primaryCode" | "remoteId"> | null | undefined,
  routedCode: string,
  summary: SourceAvailabilitySource,
  fallbackCode: string,
) {
  const detailCode = detail ? detail.remoteCode || detail.primaryCode || detail.remoteId : "";
  return detailCode || routedCode.trim() || remoteAvailabilityRouteCode(summary, fallbackCode);
}
