import { GitFork, HardDriveDownload } from "lucide-react";
import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";

import { CompactWorkCardShell, type CompactWorkCardLayout } from "@/components/work-card/CompactWorkCard";
import { openWorkDetail, workDetailRoute, type WorkDetailIntent } from "@/lib/workDetailNavigation";
import { WorkCardActionButton, WorkCardDLsiteAction, WorkCardFooter } from "@/components/work-card/WorkCardActions";
import { WorkCardListButton } from "@/components/work-card/WorkCardListButton";
import { WorkCardSelection } from "@/components/work-card/WorkCardMedia";
import { dlsiteTagBadges, userTagBadges, type WorkCardViewModel } from "@/components/work-card/workCardModel";
import { WorkCardQuickMarkButton } from "@/components/work-card/WorkCardQuickMark";
import { WorkCardShell } from "@/components/work-card/WorkCardShell";
import { circleSourceBadges, remoteSourceConclusionBadge } from "@/components/work-card/sourceBadges";
import type { ListeningStatus } from "@/lib/api";
import { DLSITE_ENDPOINTS } from "@/lib/official-links";
import { normalizeListeningStatus } from "@/lib/listeningStatus";
import { hasPlaybackHistory } from "@/lib/playbackHistory";
import { openCircleRoute, openCircleSeriesRoute } from "@/lib/circleNavigationState";
import { currentVoiceReturnPath } from "@/lib/voiceNavigationState";
import { openLibraryTagSearch } from "@/lib/libraryTagSearch";
import { voiceWorkObservedSourceTags, voiceWorkRemoteTarget, type VoiceWorkView } from "@/pages/voiceWorkModel";
import { voiceWorkIsExplicitlyUnavailable } from "@/pages/voiceWorkAvailabilityModel";

export function VoiceWorkCard({
  work,
  layout,
  selected,
  selectable,
  selectionActive,
  onSelectedChange,
  onFork,
  onSave,
  onStatusChange,
  canMark,
  onFavoriteSaved,
  onEnsureWork,
}: {
  work: VoiceWorkView;
  /** The reduced card layout of the chosen card mode, or null for the regular card. */
  layout: CompactWorkCardLayout | null;
  selected: boolean;
  selectable: boolean;
  selectionActive: boolean;
  onSelectedChange: (checked: boolean) => void;
  onFork: () => void;
  onSave: () => void;
  onStatusChange: (status: ListeningStatus) => void;
  /** Checked before the mark menu opens. */
  canMark: () => boolean;
  onFavoriteSaved: (favorite: boolean) => void;
  onEnsureWork: () => Promise<number | null>;
}) {
  const { t } = useTranslation();
  const isKnown = "local" in work;
  const workId = "workId" in work ? work.workId : null;
  const favorite = "favorite" in work ? work.favorite : false;
  const listeningMark = "listeningMark" in work ? work.listeningMark : "none";
  const isUnavailable = voiceWorkIsExplicitlyUnavailable(work);
  const canOpen = Boolean((isKnown && workId) || (!isKnown && work.primaryCode));
  const target = voiceWorkTarget(work);
  const view = voiceWorkCardView(work, t);
  const Shell = layout ? CompactWorkCardShell : WorkCardShell;

  return (
    <Shell
      layout={layout ?? "row"}
      work={view}
      selection={
        selectionActive ? (
          <WorkCardSelection checked={selected} disabled={!selectable} onChange={onSelectedChange} />
        ) : undefined
      }
      canOpen={canOpen}
      href={target && workDetailRoute(target)}
      onOpen={() => {
        if (target) {
          openWorkDetail(target, {
            returnTo: currentVoiceReturnPath(),
            returnLabel: t("returnTo.voices"),
            workPreview: work,
          });
        }
      }}
      onCircleOpen={(externalId) => openCircleRoute(externalId)}
      onSeriesOpen={
        "seriesTitleId" in work && work.seriesTitleId && "circleExternalId" in work && work.circleExternalId
          ? () => openCircleSeriesRoute(work.circleExternalId, work.seriesTitleId)
          : undefined
      }
      onTagOpen={(tag) => openLibraryTagSearch("tag", tag)}
      footer={
        <WorkCardFooter
          className={layout === "row" ? "h-10 border-border/40" : undefined}
          left={<WorkCardDLsiteAction href={voiceWorkDLsiteURL(work)} />}
          right={
            <>
              <WorkCardActionButton
                title={t("detailActions.fork")}
                disabled={!voiceWorkRemoteTarget(work)}
                onClick={(event) => {
                  event.stopPropagation();
                  onFork();
                }}
              >
                <GitFork className="h-4 w-4" />
              </WorkCardActionButton>
              <WorkCardActionButton
                title={t("detailActions.fetch")}
                disabled={!voiceWorkRemoteTarget(work)}
                onClick={(event) => {
                  event.stopPropagation();
                  onSave();
                }}
              >
                <HardDriveDownload className="h-4 w-4" />
              </WorkCardActionButton>
              <WorkCardListButton
                workId={workId}
                active={favorite}
                disabled={!workId && !voiceWorkRemoteTarget(work)}
                ensureWorkId={onEnsureWork}
                onSaved={onFavoriteSaved}
              />
              <WorkCardQuickMarkButton
                value={normalizeListeningStatus(listeningMark)}
                disabled={isUnavailable && !voiceWorkRemoteTarget(work)}
                canOpen={canMark}
                onChange={onStatusChange}
              />
            </>
          }
        />
      }
    />
  );
}

function voiceWorkCardView(work: VoiceWorkView, t: TFunction): WorkCardViewModel {
  const isKnown = "local" in work;
  const sourceName = "sourceName" in work ? work.sourceName : "";
  const observedSourceTags = voiceWorkObservedSourceTags(work);
  const availableBadges = isKnown
    ? circleSourceBadges({ local: work.local, cache: work.cache, sourceTags: observedSourceTags })
    : circleSourceBadges({
        local: work.hasLocal,
        cache: work.hasCache,
        sourceTags: observedSourceTags,
      });
  const conclusion =
    availableBadges.length > 0 ? null : remoteSourceConclusionBadge(observedSourceTags, { showUnchecked: true });
  const sourceBadges = conclusion ? [conclusion] : availableBadges;
  return {
    code: work.primaryCode || sourceName || t("detailActions.source"),
    title: work.title,
    circle: work.circle || sourceName || t("workCard.unknownCircle"),
    circleExternalId: "circleExternalId" in work ? work.circleExternalId : undefined,
    ageRating: work.ageRating,
    voiceActors: work.voiceActors,
    voiceCredits: "voiceCredits" in work ? work.voiceCredits : undefined,
    coverUrl: work.coverUrl,
    rating: work.rating,
    ratingCount: work.ratingCount,
    sales: work.sales,
    regularPrice: "regularPrice" in work ? work.regularPrice : null,
    price: work.price,
    priceCurrency: "priceCurrency" in work ? work.priceCurrency : "JPY",
    series: "series" in work ? work.series || null : null,
    hasLyrics: work.hasLyrics,
    hasPlaybackHistory: "progress" in work && hasPlaybackHistory(work.progress),
    mark: normalizeListeningStatus("listeningMark" in work ? work.listeningMark : "none"),
    dlsiteTags: dlsiteTagBadges(work.tags),
    userTags: isKnown ? userTagBadges(work.userTags ?? [], (tag) => openLibraryTagSearch("user_tag", tag)) : [],
    sourceBadges,
  };
}

function voiceWorkDLsiteURL(work: VoiceWorkView) {
  return "dlsiteUrl" in work && work.dlsiteUrl ? work.dlsiteUrl : DLSITE_ENDPOINTS.workURL("maniax", work.primaryCode);
}

/** The work detail a card opens, or null for a work that neither the library nor a source holds. */
function voiceWorkTarget(work: VoiceWorkView): WorkDetailIntent | null {
  const remote = voiceWorkRemoteTarget(work);
  const source = remote && { sourceId: remote.sourceId, remoteCode: remote.code };
  if (work.workId) return { kind: "known", canonicalCode: work.primaryCode, source };
  return source && { kind: "remote-only", ...source };
}
