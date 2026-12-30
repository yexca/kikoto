import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { toastFromError, useToast } from "@/components/ui/toast";
import { LayoutWorkCard, type CompactWorkCardLayout } from "@/components/work-card/CompactWorkCard";
import { sourcePresenceBadges } from "@/components/work-card/sourceBadges";
import { WorkCardActionFooter } from "@/components/work-card/WorkCardActionFooter";
import { WorkCardContextItem, WorkCardContextStrip, WorkCardStatusBadge } from "@/components/work-card/WorkCardContext";
import { dlsiteTagBadges, userTagBadges, type WorkCardViewModel } from "@/components/work-card/workCardModel";
import { dateTimeFormat } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type DLTreeWorkItem, type Work } from "@/lib/api";
import { openCircleRoute } from "@/lib/circleNavigationState";
import { workCodeRoute } from "@/lib/workDetailNavigation";

/**
 * The card of a listed code: its work when the library has one, otherwise
 * what its DLsite card or, while that card is being filled, the mirror
 * says. A code without files shows no "no source" mark, since the list is
 * not the library.
 */
export function listedCardView(item: DLTreeWorkItem, unknownCircle: string): WorkCardViewModel {
  const work = item.work;
  const fallback = item.fallback;
  if (work) {
    return {
      code: work.primaryCode,
      title: work.title || fallback.title,
      titleSource: work.titleSource,
      circle: work.circle || fallback.circle || unknownCircle,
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
      dlsiteTags: dlsiteTagBadges(work.tags),
      userTags: userTagBadges(work.userTags ?? []),
      sourceBadges: sourcePresenceBadges(work.sourcePresence, work.availability).filter(
        (badge) => item.inLibrary || badge.key !== "source:no-source",
      ),
      sourceBadgeStyle: "icon",
    };
  }
  return {
    code: fallback.code || item.code,
    title: fallback.title || item.code,
    circle: fallback.circle || unknownCircle,
    // The list's circle is a credit too, so a card that has only the list's details still names it.
    credits: Boolean(fallback.circle) || fallback.voiceActors.length > 0,
    voiceActors: fallback.voiceActors,
    coverUrl: fallback.coverUrl,
    rating: fallback.rating,
    ratingCount: fallback.ratingCount,
    sales: fallback.sales,
    dlsiteTags: dlsiteTagBadges(fallback.tags),
    sourceBadges: [],
    sourceBadgeStyle: "icon",
    sourceUnavailableFallback: false,
  };
}

/** Codes added to Availability Watch from the view, and those being added. */
export function useListedWatch() {
  const { t } = useTranslation();
  const toast = useToast();
  const [watched, setWatched] = useState<Set<string>>(() => new Set());
  const [watching, setWatching] = useState<Set<string>>(() => new Set());
  const watch = async (code: string) => {
    setWatching((current) => new Set(current).add(code));
    try {
      await api.addAvailabilityWatchTargets([code]);
      setWatched((current) => new Set(current).add(code));
    } catch (error) {
      toast.notify(toastFromError(error, t("subscriptions.feed.watchFailed")));
    } finally {
      setWatching((current) => {
        const next = new Set(current);
        next.delete(code);
        return next;
      });
    }
  };
  return { watched, watching, watch };
}

export type ListedWatch = ReturnType<typeof useListedWatch>;

export type ListedCardActions = {
  demo: boolean;
  cardLayout: CompactWorkCardLayout | null;
  /** The account may add codes to Availability Watch. */
  canWatch: boolean;
  /** The account may add library works to lists, rate, and mark them. */
  canMark: boolean;
  watch: ListedWatch;
  onOpenWork: (code: string) => void;
  onWorkChange: (workId: number, patch: Partial<Work>) => void;
};

/**
 * What the line above a listed card says: that it shows the mirror's details
 * while its card is filled, with the source that lists it, or that DLsite
 * does not list the code; otherwise when a sync first listed it, if `added`.
 */
export function ListedCardStatus({ item, added = false }: { item: DLTreeWorkItem; added?: boolean }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  if (!item.work && item.fallback.described === "listing") {
    const source = item.sources[0]?.displayName ?? "";
    return (
      <WorkCardContextStrip detail={t("subscriptions.listed.card.fillingCard")}>
        <WorkCardStatusBadge tone="neutral" className="border-dashed">
          {source ? t("subscriptions.listed.card.listingFrom", { source }) : t("subscriptions.listed.card.listingOnly")}
        </WorkCardStatusBadge>
      </WorkCardContextStrip>
    );
  }
  if (!item.work && item.fallback.described === "not_found") {
    return <WorkCardContextStrip detail={t("subscriptions.listed.card.notOnDlsite")} />;
  }
  if (added && item.addedAt) {
    const date = new Date(item.addedAt);
    const text = Number.isNaN(date.getTime())
      ? ""
      : t("subscriptions.listed.card.listedOn", {
          date: dateTimeFormat(resolvedLocale, { month: "short", day: "numeric" }).format(date),
        });
    return <WorkCardContextStrip detail={text} />;
  }
  return <WorkCardContextStrip />;
}

/** A listed code as a Discover card under its context line. */
export function ListedWorkCard({
  item,
  context,
  demo,
  cardLayout,
  canWatch,
  canMark,
  watch,
  onOpenWork,
  onWorkChange,
}: ListedCardActions & { item: DLTreeWorkItem; context: ReactNode }) {
  const { t } = useTranslation();
  const view = listedCardView(item, t("workCard.unknownCircle"));
  const footer = demo ? undefined : (
    <WorkCardActionFooter
      layout={cardLayout}
      dlsiteUrl={item.work?.dlsiteUrl || item.fallback.dlsiteUrl}
      watch={
        canWatch
          ? {
              watched: item.watched || watch.watched.has(item.code),
              pending: watch.watching.has(item.code),
              onWatch: () => void watch.watch(item.code),
            }
          : null
      }
      work={item.work}
      canMark={canMark}
      onWorkChange={onWorkChange}
    />
  );
  return (
    <WorkCardContextItem label={view.title} context={context}>
      <LayoutWorkCard
        layout={cardLayout}
        work={view}
        canOpen={!demo}
        href={workCodeRoute(item.code)}
        onOpen={() => onOpenWork(item.code)}
        onCircleOpen={demo ? undefined : (externalId: string) => openCircleRoute(externalId)}
        footer={footer}
      />
    </WorkCardContextItem>
  );
}

/** Applies a work's saved personal state to the items that show it. */
export function patchListedItems<T extends DLTreeWorkItem>(items: T[], workId: number, patch: Partial<Work>): T[] {
  return items.map((item) => (item.work?.id === workId ? { ...item, work: { ...item.work, ...patch } } : item));
}
