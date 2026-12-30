import i18n from "@/i18n";
import type { RemoteWorkSavePlan } from "@/lib/api";

export function hasRemoteFetchConflicts(plan: RemoteWorkSavePlan) {
  return plan.fetchRoot.conflict || plan.summary.conflict > 0 || plan.items.some((item) => item.targetConflict);
}

export function formatRemoteFetchPlanConflict(plan: RemoteWorkSavePlan) {
  const details: string[] = [];
  if (plan.fetchRoot.conflict) {
    const root = plan.fetchRoot.rootPath ? `${plan.fetchRoot.rootPath}: ` : "";
    details.push(`${root}${plan.fetchRoot.message || i18n.t("remoteFetch.fetchFolderReview")}`);
  }
  const conflicts = plan.items.filter((item) => item.targetConflict);
  const preview = conflicts
    .slice(0, 3)
    .map((item) => `${item.targetPath}: ${item.targetConflictReason || item.status}`)
    .join("; ");
  if (preview) details.push(preview);
  if (conflicts.length > 3) details.push(i18n.t("remoteFetch.moreConflicts", { count: conflicts.length - 3 }));
  if (details.length === 0) return i18n.t("remoteFetch.planBlocked");
  return i18n.t("remoteFetch.destinationBlocked", { details: details.join("; ") });
}
