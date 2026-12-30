import type { TFunction } from "i18next";
import { memo } from "react";
import { useTranslation } from "react-i18next";

import { WorkCardDLsiteAction, WorkCardFooter } from "@/components/work-card/WorkCardActions";
import { WorkCardListButton } from "@/components/work-card/WorkCardListButton";
import { WorkCardSelection } from "@/components/work-card/WorkCardMedia";
import { dlsiteTagBadges, userTagBadges, type WorkCardViewModel } from "@/components/work-card/workCardModel";
import { WorkCardQuickMarkButton } from "@/components/work-card/WorkCardQuickMark";
import { WorkCardShell } from "@/components/work-card/WorkCardShell";
import { sourcePresenceBadges } from "@/components/work-card/sourceBadges";
import { WorkRatingControl } from "@/components/work-card/WorkRatingControl";
import {
  workCollectionClassName,
  workCollectionStyle,
  type WorkCollectionColumnSetting,
} from "@/components/work-collection/WorkCollectionLayout";
import type { Work } from "@/lib/api";
import { openCircleSeriesRoute } from "@/lib/circleNavigationState";
import { hasPlaybackHistory } from "@/lib/playbackHistory";
import { workCodeRoute } from "@/lib/workDetailNavigation";
import type { FavoriteWorkItemHandlers } from "./FavoriteWorkList";

export function FavoriteWorkGrid({
  works,
  selectedWorkIDs,
  selectionActive,
  isListSaving,
  busy,
  mobileColumns,
  desktopColumns,
  handlers,
  onUserTagOpen,
  newWorkIDs,
}: {
  works: Work[];
  selectedWorkIDs: Set<number>;
  /** Works that are new in the open smart list. */
  newWorkIDs: Set<number>;
  selectionActive: boolean;
  isListSaving: boolean;
  busy: boolean;
  mobileColumns: WorkCollectionColumnSetting;
  desktopColumns: WorkCollectionColumnSetting;
  handlers: FavoriteWorkItemHandlers;
  onUserTagOpen: (tag: string) => void;
}) {
  return (
    <div
      className={workCollectionClassName()}
      style={workCollectionStyle(mobileColumns, desktopColumns)}
      aria-busy={busy}
    >
      {works.map((work) => (
        <div key={work.id} data-favorite-work-id={work.id} tabIndex={-1} className="outline-none">
          <FavoriteWorkCard
            work={work}
            selected={selectedWorkIDs.has(work.id)}
            isNew={newWorkIDs.has(work.id)}
            selectionActive={selectionActive}
            isListSaving={isListSaving}
            handlers={handlers}
            onUserTagOpen={onUserTagOpen}
          />
        </div>
      ))}
    </div>
  );
}

const FavoriteWorkCard = memo(function FavoriteWorkCard({
  work,
  selected,
  isNew,
  selectionActive,
  isListSaving,
  handlers,
  onUserTagOpen,
}: {
  work: Work;
  selected: boolean;
  isNew: boolean;
  selectionActive: boolean;
  isListSaving: boolean;
  handlers: FavoriteWorkItemHandlers;
  onUserTagOpen: (tag: string) => void;
}) {
  const { t } = useTranslation();
  const view = favoriteWorkCardView(work, isNew, onUserTagOpen, t);

  return (
    <WorkCardShell
      work={view}
      selection={
        selectionActive ? (
          <WorkCardSelection checked={selected} onChange={(checked) => handlers.onSelectedChange(work.id, checked)} />
        ) : undefined
      }
      href={workCodeRoute(work.primaryCode)}
      onOpen={() => handlers.onOpen(work)}
      onSeriesOpen={
        work.seriesTitleId && work.circleExternalId
          ? () => openCircleSeriesRoute(work.circleExternalId, work.seriesTitleId)
          : undefined
      }
      footer={
        <WorkCardFooter
          left={<WorkCardDLsiteAction href={work.dlsiteUrl} />}
          right={
            <>
              <WorkCardListButton
                workId={work.id}
                active={work.favorite}
                memberLists={work.memberLists}
                fitLabel
                disabled={isListSaving}
                onSaved={() => void handlers.onListsChanged(work)}
              />
              <WorkRatingControl
                variant="card"
                value={work.userRating ?? null}
                onChange={(rating) => void handlers.onRatingChange(work.id, rating)}
              />
              <WorkCardQuickMarkButton
                value={work.listeningStatus}
                onChange={(status) => void handlers.onStatusChange(work.id, status)}
              />
            </>
          }
        />
      }
    />
  );
});

function favoriteWorkCardView(
  work: Work,
  isNew: boolean,
  onUserTagOpen: (tag: string) => void,
  t: TFunction,
): WorkCardViewModel {
  return {
    code: work.primaryCode,
    title: work.title,
    circle: work.circle || t("workCard.unknownCircle"),
    circleExternalId: work.circleExternalId,
    ageRating: work.ageRating,
    voiceActors: work.voiceActors,
    voiceCredits: work.voiceCredits,
    coverUrl: work.coverUrl,
    rating: work.rating,
    ratingCount: work.ratingCount,
    sales: work.sales,
    regularPrice: work.regularPrice,
    price: work.price,
    priceCurrency: work.priceCurrency,
    series: work.series || null,
    hasLyrics: work.hasLyrics,
    hasPlaybackHistory: hasPlaybackHistory(work.progress),
    dlsiteTags: [
      {
        key: `status:${work.listeningStatus}`,
        label: t(`library.status.${work.listeningStatus}`),
        variant: "secondary",
      },
      ...dlsiteTagBadges(work.tags),
    ],
    userTags: userTagBadges(work.userTags ?? [], onUserTagOpen),
    sourceBadges: sourcePresenceBadges(work.sourcePresence, work.availability),
    coverMark: isNew ? t("favorites.smart.newBadge") : undefined,
  };
}
