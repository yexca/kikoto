import { Loader2 } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import type { CompactWorkCardLayout } from "@/components/work-card/CompactWorkCard";
import {
  workCollectionClassName,
  workCollectionStyle,
  type WorkCollectionColumnSetting,
} from "@/components/work-collection/WorkCollectionLayout";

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
 * answer, a failure, or its empty text. Works already shown stay, with a
 * failure to change them in a line above.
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
    return (
      <FailureNotice
        className={empty ? undefined : "mb-4"}
        size={empty ? "area" : "line"}
        title={t("subscriptions.listed.loadFailed")}
        error={error}
        retrying={loading}
        onRetry={onRetry}
      />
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
