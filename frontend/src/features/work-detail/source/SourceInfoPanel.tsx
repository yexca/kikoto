import { Clock3, Cloud, CloudOff, GitBranchPlus, HardDrive } from "lucide-react";
import type { ReactNode } from "react";

import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import { sourceTabStatusClass } from "@/features/work-detail/source/sourceContextModel";
import type { WorkListings } from "@/features/work-detail/source/useWorkListings";
import { WorkListingsRow } from "@/features/work-detail/source/WorkListingsRow";
import { type ActiveSourceInfoModel, formatCount, formatDateTime } from "@/features/work-detail/workDetailHelpers";
import i18n from "@/i18n";

/** The shown source's facts and actions, then the DLTree sources that list the work and its metadata time. */
export function SourceInfoPanel({
  sourceInfo,
  dlsiteFetchedAt,
  listings,
  actions,
}: {
  sourceInfo: ActiveSourceInfoModel;
  dlsiteFetchedAt: string;
  listings: WorkListings;
  /** The selected source's actions; a viewer allowed none sees the panel without them. */
  actions?: ReactNode;
}) {
  return (
    <aside
      className="min-w-0 divide-y overflow-hidden rounded-xl border bg-card"
      aria-label={i18n.t("libraryDetail.sourceInfo")}
      data-testid="detail-source-metadata"
    >
      <ActiveSourceInfo info={sourceInfo} />
      {actions && <div className="p-2 empty:hidden">{actions}</div>}
      <WorkListingsRow listings={listings} />
      {dlsiteFetchedAt && (
        <div className="flex items-center gap-2 px-4 py-3 text-2xs text-muted-foreground">
          <Clock3 className="h-3.5 w-3.5 shrink-0" />
          <span className="min-w-0 truncate tabular-nums">
            {i18n.t("libraryDetail.metadataUpdatedAt", { time: formatDateTime(dlsiteFetchedAt) })}
          </span>
        </div>
      )}
    </aside>
  );
}

function ActiveSourceInfo({ info }: { info: ActiveSourceInfoModel }) {
  const SourceIcon =
    info.kind === "local"
      ? HardDrive
      : info.kind === "tracked"
        ? GitBranchPlus
        : info.kind === "remote"
          ? Cloud
          : CloudOff;
  const { files, playable, knownSizeFiles, sizeBytes } = info.stats;
  const countPending = info.loading && files === 0;
  // A size summed from only some files reads as approximate; its title names how many were measured.
  const partialSize = knownSizeFiles > 0 && knownSizeFiles < files;
  const sizeValue =
    knownSizeFiles > 0 ? `${partialSize ? "≈" : ""}${formatBytes(sizeBytes)}` : info.loading ? "..." : "—";

  // The source tabs already show an available source's status, and the Hero stat strip its duration.
  return (
    <div data-testid="active-source-info" className="w-full min-w-0 space-y-2 p-4 text-sm">
      <div className="flex min-w-0 items-center gap-2 font-semibold">
        <SourceIcon className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className="truncate" title={info.label}>
          {info.label}
        </span>
      </div>
      {info.status !== "available" && (
        <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <span className={`h-2 w-2 rounded-full ${sourceTabStatusClass(info.status)}`} aria-hidden="true" />
          <span>{info.statusLabel}</span>
        </div>
      )}
      <dl className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1 text-2xs leading-4">
        <SourceInfoMetric
          label={i18n.t("libraryDetail.playable")}
          value={countPending ? "..." : formatCount(playable)}
        />
        <SourceInfoMetric
          label={i18n.t("libraryDetail.filesLabel")}
          value={countPending ? "..." : formatCount(files)}
        />
        <SourceInfoMetric
          label={i18n.t("libraryDetail.size")}
          value={sizeValue}
          title={
            partialSize ? i18n.t("libraryDetail.filesMeasured", { known: knownSizeFiles, total: files }) : undefined
          }
        />
      </dl>
    </div>
  );
}

function SourceInfoMetric({ label, value, title }: { label: string; value: string; title?: string }) {
  return (
    <div className="inline-flex shrink-0 items-baseline gap-1">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="font-semibold tabular-nums text-foreground" title={title}>
        {value}
      </dd>
    </div>
  );
}
