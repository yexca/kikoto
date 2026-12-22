import type { CircleSourceStat, SourcePresenceItem } from "@/lib/api";
import { isLocalOffline } from "@/lib/localAvailability";
import i18n from "@/i18n";

import type { WorkCardBadge } from "./workCardModel";

export function sourcePresenceBadges(
  sourcePresence: SourcePresenceItem[] | null | undefined,
  availability: string[] = [],
): WorkCardBadge[] {
  const items = sourcePresence ?? [];
  const hasPlayable = workHasLibraryFiles(availability);
  const badges: WorkCardBadge[] = [];
  const seen = new Set<string>();
  const add = (badge: WorkCardBadge) => {
    const key = badge.key ?? badge.label.toLowerCase();
    if (seen.has(key)) return;
    seen.add(key);
    badges.push(badge);
  };

  for (const item of items) {
    const badge = presenceBadge(item, hasPlayable);
    if (badge) add(badge);
  }

  if (badges.length > 0) return sortSourceBadges(badges);
  if (items.length === 0 && !workHasLibraryFiles(availability)) {
    return [{ key: "source:no-source", label: i18n.t("workCard.noSource"), variant: "warning" }];
  }
  return sortSourceBadges(availabilityBadges(availability));
}

function presenceBadge(item: SourcePresenceItem, hasPlayable: boolean): WorkCardBadge | null {
  const type = normalizePresenceType(item.type);
  const availability = item.availability || "unknown";
  if (type === "local") {
    if (isLocalOffline(availability)) {
      return {
        key: "source:local",
        label: `${i18n.t("workCard.local")} · ${i18n.t("libraryOffline.badge")}`,
        variant: "warning",
        title: i18n.t("libraryOffline.title"),
      };
    }
    return {
      key: "source:local",
      label: i18n.t("workCard.local"),
      variant: availability === "available" ? "secondary" : "warning",
      title: i18n.t("workCard.localSource"),
    };
  }
  if (type === "tracked") return trackedPresenceBadge(item, availability, hasPlayable);
  if (type === "source") {
    const sourceName = item.fileSourceName || item.fileSourceCode || i18n.t("workCard.remoteSource");
    return {
      key: `source:${item.fileSourceId ?? sourceName}`,
      label: sourceName,
      variant: availability === "available" ? "outline" : "warning",
    };
  }
  if (!type || type === "remote") return null;
  return { key: `source:${type}`, label: type, variant: availability === "available" ? "outline" : "warning" };
}

function trackedPresenceBadge(item: SourcePresenceItem, availability: string, hasPlayable: boolean) {
  if (availability !== "available") return null;
  const sourceName = item.fileSourceName || item.fileSourceCode || "";
  const unforked = !hasPlayable;
  return {
    key: `source:tracked:${item.fileSourceId ?? (sourceName || "unknown")}`,
    label: unforked ? i18n.t("workCard.unforked") : i18n.t("workCard.tracked"),
    variant: unforked ? ("warning" as const) : ("outline" as const),
    title: sourceName || undefined,
  };
}

export function circleSourceBadges({
  local,
  cache,
  sourceTags = [],
}: {
  local?: boolean;
  cache?: boolean;
  sourceTags?: CircleSourceStat[] | null;
}): WorkCardBadge[] {
  const badges: WorkCardBadge[] = [];
  if (local)
    badges.push({
      key: "source:local",
      label: i18n.t("workCard.local"),
      variant: "secondary",
      title: i18n.t("workCard.localSource"),
    });

  const availableSources = (sourceTags ?? []).filter((source) => source.status === "available" || source.count > 0);
  for (const source of availableSources) {
    if (source.key === "local" || source.key === "cache" || source.key === "remote") continue;
    if (source.sourceId !== null && source.sourceId !== undefined) {
      badges.push({
        key: `source:remote:${source.sourceId}`,
        label: source.displayName || source.key,
        variant: "outline",
      });
    }
  }

  if (cache) badges.push({ key: "source:cache", label: i18n.t("workCard.cache"), variant: "secondary" });
  return sortSourceBadges(dedupeBadges(badges));
}

/**
 * The badge that sums up a work's remote sources when none of them has it: a
 * source that answered it lacks the work is a result, a failed check is not.
 * Disabled sources take no part, and the tooltip names what each source said.
 * Without any answer it reads "Not checked" only where showUnchecked asks.
 */
export function remoteSourceConclusionBadge(
  sourceTags: CircleSourceStat[] | null | undefined,
  { showUnchecked = false }: { showUnchecked?: boolean } = {},
): WorkCardBadge | null {
  const observed = (sourceTags ?? [])
    .filter((source) => typeof source.sourceId === "number" && source.sourceId > 0 && source.key !== "cache")
    .map((source) => ({ source, status: remoteSourceStatus(source.status) }))
    .filter(({ status }) => status !== "disabled");
  const title = observed.map(({ source, status }) => remoteSourceStatusLine(source, status)).join("\n") || undefined;
  if (observed.some(({ status }) => status === "failed")) {
    return { key: "source:check-failed", label: i18n.t("workCard.sourceCheckFailed"), variant: "warning", title };
  }
  if (observed.length > 0 && observed.every(({ status }) => status === "not_found")) {
    return { key: "source:no-source", label: i18n.t("workCard.noAvailableSource"), variant: "secondary", title };
  }
  if (!showUnchecked && !observed.some(({ status }) => status === "not_found")) return null;
  return { key: "source:unchecked", label: i18n.t("workCard.sourceNotChecked"), variant: "warning", title };
}

type RemoteSourceStatus = "not_found" | "failed" | "disabled" | "unchecked";

function remoteSourceStatus(status: string): RemoteSourceStatus {
  switch (status.trim().toLowerCase()) {
    case "not_found":
    case "missing":
      return "not_found";
    case "error":
    case "unavailable":
      return "failed";
    case "disabled":
      return "disabled";
    default:
      return "unchecked";
  }
}

function remoteSourceStatusLine(source: CircleSourceStat, status: RemoteSourceStatus) {
  const name = source.displayName || i18n.t("workCard.remoteSource");
  const label =
    status === "not_found"
      ? i18n.t("workCard.sourceNotFound")
      : status === "failed"
        ? i18n.t("workCard.sourceCheckFailed")
        : i18n.t("workCard.sourceNotChecked");
  return i18n.t("workCard.sourceStatusLine", { name, status: label });
}

export function availabilityDotClassName(badge: WorkCardBadge) {
  if (badge.variant === "warning") return "bg-warning";
  // A source badge that names no copy of the work, such as a work no source
  // has, must not take the available color.
  if (/^source:(?:missing|no-source|unavailable)/u.test(badge.key ?? "")) return "bg-muted-foreground";
  if (badge.key?.startsWith("source:") && !badge.key.startsWith("source:listed")) return "bg-success";
  return "bg-muted-foreground";
}

function availabilityBadges(availability: string[]): WorkCardBadge[] {
  const badges: WorkCardBadge[] = [];
  for (const item of availability) {
    const normalized = item.toLowerCase();
    if (normalized === "remote") continue;
    if (normalized === "local") {
      badges.push({ key: "source:local", label: i18n.t("workCard.local"), variant: "secondary" });
    } else if (normalized === "cache" || normalized === "cached") {
      badges.push({ key: "source:cache", label: i18n.t("workCard.cache"), variant: "secondary" });
    } else if (normalized === "missing") {
      badges.push({ key: "source:missing", label: i18n.t("workCard.missing"), variant: "warning" });
    } else {
      badges.push({ key: `source:${normalized}`, label: item, variant: "outline" });
    }
  }
  return badges;
}

function normalizePresenceType(type: string) {
  const normalized = type.toLowerCase();
  return normalized;
}

/**
 * Whether the library has the work: local or cached files, or a location
 * tracked from a remote source. A work known only by its metadata is not in
 * the library, and the server's Rankings `inLibrary` follows the same rule.
 */
export function workHasLibraryFiles(availability: readonly string[] = []) {
  return availability.some((item) => ["local", "cache", "cached", "remote"].includes(item.toLowerCase()));
}

function dedupeBadges(badges: WorkCardBadge[]) {
  const seen = new Set<string>();
  return badges.filter((badge) => {
    const key = badge.key ?? badge.label;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

export function sortSourceBadges(badges: WorkCardBadge[]) {
  return [...badges].sort(
    (left, right) => sourceBadgeRank(left) - sourceBadgeRank(right) || left.label.localeCompare(right.label),
  );
}

function sourceBadgeRank(badge: WorkCardBadge) {
  const key = badge.key ?? "";
  if (key.startsWith("source:local")) return 0;
  if (key.startsWith("source:tracked")) return 1;
  if (key.startsWith("source:remote")) return 2;
  if (key.startsWith("source:cache")) return 3;
  if (key.startsWith("source:missing")) return 4;
  if (key.startsWith("source:no-source")) return 4;
  if (key.startsWith("source:listed")) return 3.5;
  if (key.startsWith("source:")) return 2;
  return 5;
}
