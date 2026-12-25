import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import type { SourceVisibilityMode } from "@/components/source-visibility/sourceVisibility";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import type { CompactWorkCardLayout } from "@/components/work-card/CompactWorkCard";
import { workCollectionClassName, workCollectionStyle } from "@/components/work-collection/WorkCollectionLayout";
import { WorkCollectionLoadingState } from "@/components/work-collection/WorkCollectionLoadingState";
import { WorkCollectionPagination } from "@/components/work-collection/WorkCollectionPagination";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";
import type { ListeningStatus, SourcePresenceItem, Work } from "@/lib/api";
import type { LibraryColumnSetting } from "@/lib/libraryBrowseState";

import { LibraryDownloadedWorks, useLibraryDownloadedOnly } from "./LibraryDownloadedFilter";
import { LibraryResultCount } from "./LibraryResultCount";
import type { LocalLibraryScope } from "./libraryRoutes";
import { LibraryWorkCard } from "./LibraryWorkCard";

const maxSkeletonCards = 12;

/**
 * The local or tracked works of the Library: the loaded page as cards with its
 * pagination, its first-page placeholders, or its empty and load-failure states. Results that fit one page
 * state their count in place of the top page bar. A failure keeps the last
 * loaded cards on screen beside the retry.
 */
export function LocalLibraryPanel({
  scope,
  works,
  pagination,
  resultCount,
  loadError,
  isLoading,
  onRetry,
  recommendationBadgesUnavailable,
  filtered,
  onClearFilters,
  showRecommendationScore,
  mobileColumns,
  desktopColumns,
  cardLayout,
  coverSourceMode,
  onOpen,
  onRecommendationOpen,
  onStatusChange,
  onRatingChange,
  onFavoriteSaved,
  onTagOpen,
  onUserTagOpen,
  onUntrack,
  canUntrack,
  isUntracking,
  onFetch,
  isFetchBusy,
}: {
  scope: LocalLibraryScope;
  works: Work[];
  pagination: {
    page: number;
    pageSize: number;
    totalItems: number;
    totalPages: number;
    onPageChange: (page: number) => void;
  };
  /** Null until the first page loads. */
  resultCount: number | null;
  loadError: unknown;
  isLoading: boolean;
  onRetry: () => void;
  /** Score badges are on, but the loaded page could not be scored. */
  recommendationBadgesUnavailable: boolean;
  /** A search or quick-mark filter narrows the list. */
  filtered: boolean;
  onClearFilters: () => void;
  showRecommendationScore: boolean;
  mobileColumns: LibraryColumnSetting;
  desktopColumns: LibraryColumnSetting;
  cardLayout: CompactWorkCardLayout | null;
  coverSourceMode: SourceVisibilityMode;
  onOpen: (work: Work) => void;
  onRecommendationOpen: (work: Work) => void;
  onStatusChange: (workID: number, status: ListeningStatus) => Promise<void>;
  onRatingChange: (workID: number, rating: number | null) => Promise<void>;
  onFavoriteSaved: (work: Work, favorite: boolean) => void;
  onTagOpen: (tag: string) => void;
  onUserTagOpen: (tag: string) => void;
  onUntrack?: (work: Work, source: SourcePresenceItem) => Promise<void>;
  canUntrack: () => boolean;
  isUntracking: boolean;
  onFetch?: (work: Work, source: SourcePresenceItem) => void;
  isFetchBusy: boolean;
}) {
  const { t } = useTranslation();
  // Phones show the page beside the result count in the toolbar instead.
  const mobileNavigationLayout = useMobileNavigationLayout();
  // Until the first page answers, an empty list is not yet known to be empty.
  const failed = loadError !== null;
  const firstPagePending = resultCount === null && !failed;
  const downloadedOnly = useLibraryDownloadedOnly();
  if (downloadedOnly.active) return <LibraryDownloadedWorks />;
  return (
    <div className="space-y-3">
      {!failed &&
        !mobileNavigationLayout &&
        (pagination.totalPages > 1 ? (
          <WorkCollectionPagination {...pagination} placement="top" compactMobile compactTop />
        ) : (
          <LibraryResultCount value={resultCount} />
        ))}
      {recommendationBadgesUnavailable && (
        <FailureNotice
          size="line"
          kind="temporary"
          title={t("failure.recommendBadges")}
          retrying={isLoading}
          onRetry={onRetry}
        />
      )}
      {failed && (
        <FailureNotice
          size={works.length === 0 ? "area" : "line"}
          title={t("library.couldNotLoad")}
          error={loadError}
          onRetry={onRetry}
        />
      )}
      {works.length === 0 ? (
        firstPagePending ? (
          <WorkCollectionLoadingState
            count={Math.min(pagination.pageSize, maxSkeletonCards)}
            mobileColumns={mobileColumns}
            desktopColumns={desktopColumns}
            cardLayout={cardLayout}
          />
        ) : (
          !failed && <EmptyLibraryWorksCard scope={scope} filtered={filtered} onClear={onClearFilters} />
        )
      ) : (
        <section
          className={workCollectionClassName()}
          style={workCollectionStyle(mobileColumns, desktopColumns, cardLayout)}
        >
          {works.map((work) => (
            <LibraryWorkCard
              key={work.id}
              work={work}
              showRecommendationScore={showRecommendationScore}
              onRecommendationOpen={onRecommendationOpen}
              onOpen={onOpen}
              onStatusChange={onStatusChange}
              onRatingChange={onRatingChange}
              onFavoriteSaved={onFavoriteSaved}
              onTagOpen={onTagOpen}
              onUserTagOpen={onUserTagOpen}
              coverSourceScope={scope}
              coverSourceMode={coverSourceMode}
              onUntrack={onUntrack}
              canUntrack={canUntrack}
              isUntracking={isUntracking}
              onFetch={onFetch}
              isFetchBusy={isFetchBusy}
              layout={cardLayout}
            />
          ))}
        </section>
      )}
      {!failed && <WorkCollectionPagination {...pagination} placement="bottom" />}
    </div>
  );
}

function EmptyLibraryWorksCard({
  scope,
  filtered,
  onClear,
}: {
  scope: LocalLibraryScope;
  filtered: boolean;
  onClear: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Card>
      <CardContent className="flex flex-wrap items-center justify-between gap-3 p-5 text-sm text-muted-foreground">
        <span>{scope === "tracked" ? t("library.noTrackedWorks") : t("library.noLocalWorks")}</span>
        {filtered && (
          <Button variant="outline" size="sm" onClick={onClear}>
            {t("library.clearSearchAndFilters")}
          </Button>
        )}
      </CardContent>
    </Card>
  );
}
