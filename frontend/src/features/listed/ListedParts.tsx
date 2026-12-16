import { Loader2 } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import type { CompactWorkCardLayout } from "@/components/work-card/CompactWorkCard";
import {
  workCollectionClassName,
  workCollectionStyle,
  type WorkCollectionColumnSetting,
} from "@/components/work-collection/WorkCollectionLayout";
import { ApiError } from "@/lib/api";

/** Discover's display choice, which the Listed view's grids follow. */
export type ListedLayout = {
  cardLayout: CompactWorkCardLayout | null;
  mobileColumns: WorkCollectionColumnSetting;
  desktopColumns: WorkCollectionColumnSetting;
  pageSize: number;
};

export function ListedGrid({ layout, children }: { layout: ListedLayout; children: ReactNode }) {
  return (
    <ol
      className={workCollectionClassName()}
      style={workCollectionStyle(layout.mobileColumns, layout.desktopColumns, layout.cardLayout)}
    >
      {children}
    </ol>
  );
}

/**
 * What a section shows instead of its works: loading before the first
 * answer, a failure with Retry, or its empty text. Null once there is
 * something to show.
 */
export function ListedSectionState({
  loading,
  error,
  empty,
  emptyText,
  onRetry,
}: {
  loading: boolean;
  error: unknown;
  empty: boolean;
  emptyText: string;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  if (error) {
    const message =
      error instanceof ApiError || error instanceof Error ? error.message : t("subscriptions.listed.loadFailed");
    return (
      <div className="space-y-3 rounded-lg border border-error-border bg-error-surface p-4 text-sm" role="alert">
        <p className="text-error-foreground">{message || t("subscriptions.listed.loadFailed")}</p>
        <Button size="sm" variant="outline" onClick={onRetry}>
          {t("common.retry")}
        </Button>
      </div>
    );
  }
  if (loading && empty) {
    return (
      <div className="flex items-center gap-2 py-8 text-sm text-muted-foreground" role="status">
        <Loader2 className="h-4 w-4 animate-spin" />
        {t("common.loading")}
      </div>
    );
  }
  if (empty) return <p className="py-8 text-center text-sm text-muted-foreground">{emptyText}</p>;
  return null;
}
