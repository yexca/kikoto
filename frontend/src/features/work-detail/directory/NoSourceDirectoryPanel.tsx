import { RefreshCw } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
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
    <Notice
      className="p-4"
      title={i18n.t("libraryDetail.noSourceLinked")}
      description={description ?? i18n.t("libraryDetail.noSourceDirectoryDescription")}
    >
      {listedSources.length > 0 && (
        <div className="flex flex-wrap gap-2 pt-2">
          {listedSources.map((source) => (
            <Badge key={source.sourceId} variant="outline">
              {i18n.t("workCard.listedIn", { source: source.displayName })}
            </Badge>
          ))}
        </div>
      )}
      {onRefresh && (
        <div className="flex flex-wrap items-center gap-2 pt-2">
          <Button variant="outline" size="sm" onClick={onRefresh} disabled={checking}>
            <RefreshCw className={`h-4 w-4 ${checking ? "animate-spin" : ""}`} />
            {i18n.t("libraryDetail.checkSources")}
          </Button>
          {!checking && checkedAt && (
            <span className="text-xs text-muted-foreground">
              {i18n.t("libraryDetail.checkedAt", { time: formatDateTime(checkedAt) })}
            </span>
          )}
        </div>
      )}
    </Notice>
  );
}
