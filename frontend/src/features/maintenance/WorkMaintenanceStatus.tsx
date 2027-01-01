import { AlertTriangle, CheckCircle2, Cloud, CloudDownload, HardDrive, RefreshCw, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Badge } from "@/components/ui/badge";
import type { MaintenanceWork } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

/** Whether a metadata retry can be queued for a row: an issue not already retrying, or a first sync. */
export function canRetryMetadata(work: MaintenanceWork) {
  return work.metadataIssues.some((issue) => !issue.retrying) || (work.metadataNotSynced && !work.metadataSyncing);
}

/** The work a metadata retry queues: the edition with a DLsite issue, or the never-synced family itself. */
export function metadataRetryWorkId(work: MaintenanceWork) {
  const item = work.metadataIssues.find((issue) => issue.providerCode === "dlsite" && !issue.retrying);
  if (item) return item.workId;
  return work.metadataNotSynced && !work.metadataSyncing ? work.id : null;
}

/** Whether an edition's provider reports the product as not found, an outcome a user may dismiss. */
export function isNotFoundIssue(item: MaintenanceWork["metadataIssues"][number]) {
  return item.issues.some((issue) => issue.status === "unavailable");
}

/** The editions whose not-found outcome a dismissal settles, once each. */
export function metadataDismissWorkIds(work: MaintenanceWork) {
  return [...new Set(work.metadataIssues.filter(isNotFoundIssue).map((item) => item.workId))];
}

/** Whether the row needs any attention: a metadata issue, a first sync, or no available source. */
export function workNeedsAttention(work: MaintenanceWork) {
  return work.metadataIssues.length > 0 || work.metadataNotSynced || work.sourceTier === "none";
}

const attentionBadgeClassName = "px-1.5 py-0 text-[11px]";

/** A recovery button under the state or issue it settles, taller on a phone. */
export const compactActionClassName = "h-7 gap-1.5 px-2 max-sm:h-9 max-sm:px-3";

/** One inspector state as an icon and its text; only the icon takes the attention color. */
function InspectorState({
  icon: Icon,
  attention,
  children,
}: {
  icon: LucideIcon;
  attention?: boolean;
  children: ReactNode;
}) {
  return (
    <span className="flex min-w-0 items-start gap-1.5 leading-5">
      <Icon
        className={cn("mt-[3px] h-3.5 w-3.5 shrink-0", attention ? "text-warning" : "text-muted-foreground")}
        aria-hidden="true"
      />
      <span className="min-w-0 break-words">{children}</span>
    </span>
  );
}

/**
 * The inspected work's metadata state while no provider reported an issue:
 * never synced, filled by a remote source, or complete, with a running sync
 * below. Without metadata access the state is unknown and shows a dash.
 */
export function MetadataStatus({ work, known }: { work: MaintenanceWork; known: boolean }) {
  const { t } = useTranslation();
  if (!known) return <span className="text-muted-foreground">—</span>;
  return (
    <>
      {work.metadataNotSynced ? (
        <InspectorState icon={AlertTriangle} attention>
          {t("workMaintenance.notSynced")}
        </InspectorState>
      ) : work.remoteMetadataSource ? (
        <InspectorState icon={CloudDownload}>
          {t("workMaintenance.remoteMetadata", { source: work.remoteMetadataSource })}
        </InspectorState>
      ) : (
        <InspectorState icon={CheckCircle2}>{t("workMaintenance.statusComplete")}</InspectorState>
      )}
      {work.metadataSyncing && (
        <span role="status" className="mt-1 flex items-center gap-1.5 text-xs leading-5 text-primary">
          <RefreshCw className="h-3.5 w-3.5 shrink-0 animate-spin" aria-hidden="true" />
          {t("workMaintenance.syncing")}
        </span>
      )}
    </>
  );
}

/**
 * What a table row needs, and nothing for a healthy work: a metadata issue or
 * first sync (when the viewer may see metadata), no available source, and a
 * sync in progress. The inspector shows the complete states.
 */
export function WorkAttentionStatus({ work, metadataKnown }: { work: MaintenanceWork; metadataKnown: boolean }) {
  const { t } = useTranslation();
  const metadata = metadataKnown
    ? work.metadataIssues.length > 0
      ? "workMaintenance.metadata"
      : work.metadataNotSynced
        ? "workMaintenance.notSynced"
        : null
    : null;
  const syncing = metadataKnown && (work.metadataSyncing || work.metadataIssues.some((issue) => issue.retrying));
  const noSource = work.sourceTier === "none";
  if (!metadata && !noSource && !syncing) return null;
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
      {metadata && (
        <Badge variant="warning" className={attentionBadgeClassName}>
          {t(metadata)}
        </Badge>
      )}
      {noSource && (
        <Badge variant="warning" className={attentionBadgeClassName}>
          {t("workMaintenance.noSource")}
        </Badge>
      )}
      {syncing && (
        <span role="status" className="flex items-center gap-1.5 text-xs text-primary">
          <RefreshCw className="h-3 w-3 animate-spin" aria-hidden="true" />
          {t(
            work.metadataIssues.some((issue) => issue.retrying) ? "metadataIssues.retrying" : "workMaintenance.syncing",
          )}
        </span>
      )}
    </span>
  );
}

/** The best source the inspected family is available from: local before remote; none needs attention. */
export function SourceStatus({ tier }: { tier: MaintenanceWork["sourceTier"] }) {
  const { t } = useTranslation();
  if (tier === "none")
    return (
      <InspectorState icon={AlertTriangle} attention>
        {t("workMaintenance.noSource")}
      </InspectorState>
    );
  return (
    <InspectorState icon={tier === "local" ? HardDrive : Cloud}>
      {t(tier === "local" ? "workMaintenance.sourceLocal" : "workMaintenance.sourceRemote")}
    </InspectorState>
  );
}
