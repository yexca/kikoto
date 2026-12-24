import { RefreshCw } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { WorkListings } from "@/features/work-detail/source/useWorkListings";
import { formatDateTime } from "@/features/work-detail/workDetailHelpers";
import i18n from "@/i18n";

export function NoSourceDirectoryPanel({
  checking,
  checkedAt,
  listings,
  description,
  onRefresh,
}: {
  checking: boolean;
  checkedAt: string;
  /** Without a file source, a DLTree source that lists the work is the one lead to it. */
  listings: WorkListings;
  description?: string;
  /** Asks the remote sources again; absent where none can have the work. */
  onRefresh?: () => void;
}) {
  const listedSources = listings.sources.filter((source) => source.listed);
  return (
    <div className="rounded-md border border-warning-border bg-warning-surface p-4 text-sm text-warning-foreground">
      <div className="font-medium">{i18n.t("libraryDetail.noSourceLinked")}</div>
      <p className="mt-1 text-warning-foreground/80">
        {description ?? i18n.t("libraryDetail.noSourceDirectoryDescription")}
      </p>
      {listedSources.length > 0 && (
        <div className="mt-3 flex flex-wrap gap-2">
          {listedSources.map((source) => (
            <Badge key={source.sourceId} variant="outline">
              {i18n.t("workCard.listedIn", { source: source.displayName })}
            </Badge>
          ))}
        </div>
      )}
      {onRefresh && (
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={onRefresh} disabled={checking}>
            <RefreshCw className={`h-4 w-4 ${checking ? "animate-spin" : ""}`} />
            {i18n.t("libraryDetail.checkSources")}
          </Button>
          {!checking && checkedAt && (
            <span className="text-xs text-warning-foreground/80">
              {i18n.t("libraryDetail.checkedAt", { time: formatDateTime(checkedAt) })}
            </span>
          )}
        </div>
      )}
    </div>
  );
}
