import i18n from "@/i18n";
import type { RemoteWorkSavePlan, RemoteWorkSavePlanItem } from "@/lib/api";
import type { RemoteFetchRootReview } from "@/lib/remoteSourceApi";

/** What a plan says about a target it cannot take. */
export type TargetConflict = Pick<
  RemoteWorkSavePlanItem,
  "targetConflictCode" | "targetConflictReason" | "targetConflictWith" | "targetBlock" | "targetBlocker"
>;

/** Why a planned file cannot take its target, in the UI language; empty without a conflict. */
export function targetConflictText(item: TargetConflict): string {
  // A server before the codes names only what blocks the target.
  const code = item.targetConflictCode || item.targetBlock;
  if (!code) return item.targetConflictReason;
  return i18n.t(`remoteFetch.targetConflict.${code}`, {
    path: item.targetBlocker ?? "",
    other: item.targetConflictWith ?? "",
    defaultValue: item.targetConflictReason,
  });
}

/** Why a Fetch folder cannot be used, in the UI language. */
export function fetchRootConflictText(review: RemoteFetchRootReview): string {
  const fallback = review.message || i18n.t("remoteFetch.fetchFolderReview");
  return review.code ? i18n.t(`remoteFetch.rootConflict.${review.code}`, { defaultValue: fallback }) : fallback;
}

export function hasRemoteFetchConflicts(plan: RemoteWorkSavePlan) {
  return plan.fetchRoot.conflict || plan.summary.conflict > 0 || plan.items.some((item) => item.targetConflict);
}

export function formatRemoteFetchPlanConflict(plan: RemoteWorkSavePlan) {
  const details: string[] = [];
  if (plan.fetchRoot.conflict) {
    const root = plan.fetchRoot.rootPath ? `${plan.fetchRoot.rootPath}: ` : "";
    details.push(`${root}${fetchRootConflictText(plan.fetchRoot)}`);
  }
  const conflicts = plan.items.filter((item) => item.targetConflict);
  const preview = conflicts
    .slice(0, 3)
    .map((item) => `${item.targetPath}: ${targetConflictText(item) || i18n.t("remoteFetch.actionConflict")}`)
    .join("; ");
  if (preview) details.push(preview);
  if (conflicts.length > 3) details.push(i18n.t("remoteFetch.moreConflicts", { count: conflicts.length - 3 }));
  if (details.length === 0) return i18n.t("remoteFetch.planBlocked");
  return i18n.t("remoteFetch.destinationBlocked", { details: details.join("; ") });
}
