import { ArrowRight } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { filterChipClassName } from "@/components/ui/segmented";
import { WorkCollectionPagination } from "@/components/work-collection/WorkCollectionPagination";
import { WorkSectionHeading } from "@/components/work-collection/WorkSectionHeading";
import { dateTimeFormat, formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type DLTreeBatch } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import { listedBatchDate, listingOnlyCodes, type ListedState } from "./listedModel";
import { ListedGrid, ListedSectionState, type ListedLayout } from "./ListedParts";
import { ListedCardStatus, ListedWorkCard, patchListedItems, type ListedCardActions } from "./ListedWorkCard";
import { useListedLoad } from "./useListedLoad";

/**
 * New listings: the works the latest sync batches added, one batch at a
 * time, newest first, unowned works only unless the owned switch is on. A
 * work whose card the server is still filling shows the mirror's details.
 * View all opens All ordered by when works were listed. Until a sync brings
 * a dated batch, every batch is what the list held before the first sync,
 * which All already shows, so the section stays hidden; it also waits for
 * the first answer, so it never shows only to vanish.
 */
export function ListedNewSection({
  state,
  layout,
  actions,
  onChange,
  onViewAll,
}: {
  state: ListedState;
  layout: ListedLayout;
  actions: ListedCardActions;
  onChange: (patch: Partial<ListedState>) => void;
  onViewAll: () => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const request = {
    source: state.source,
    batch: state.batch,
    ownership: state.newOwned ? ("all" as const) : ("unowned" as const),
    page: state.newPage,
    pageSize: layout.pageSize,
  };
  const load = useListedLoad(
    JSON.stringify(request),
    (signal) => api.getDLTreeNew(request, signal),
    (page) => listingOnlyCodes(page.items).length > 0,
  );
  const page = load.data;
  const items = page?.items ?? [];
  const batches = page?.batches ?? [];
  const selected = page?.batch ?? state.batch;
  const dayFormat = dateTimeFormat(resolvedLocale, { month: "short", day: "numeric" });
  const undated = batches.filter((batch) => !listedBatchDate(batch));
  const batchLabel = (batch: DLTreeBatch, index: number) => {
    const date = listedBatchDate(batch);
    // Batches the list held before the first sync have no date; several are numbered in their order.
    const day = date
      ? dayFormat.format(date)
      : undated.length > 1
        ? t("subscriptions.listed.new.undatedBatchNumbered", { number: undated.indexOf(batch) + 1 })
        : t("subscriptions.listed.new.undatedBatch");
    return index === 0 ? t("subscriptions.listed.new.latestBatch", { day }) : day;
  };
  const totalPages = page ? Math.max(1, Math.ceil(page.total / Math.max(1, page.pageSize))) : 1;
  const hasNewListings = batches.length > undated.length;
  if (page ? !hasNewListings : !load.error) return null;

  return (
    <section id="listed-new" className="min-w-0 scroll-mt-24" aria-labelledby="listed-new-heading">
      <WorkSectionHeading
        id="listed-new-heading"
        title={t("subscriptions.listed.sections.new")}
        count={page ? page.total : undefined}
        action={
          <Button variant="ghost" size="sm" className="h-8 text-primary" onClick={onViewAll}>
            {t("subscriptions.listed.new.viewAll")}
            <ArrowRight className="h-4 w-4" aria-hidden="true" />
          </Button>
        }
      />
      {(batches.length > 0 || state.newOwned) && (
        <div className="-mx-1 mb-3 flex min-w-0 items-center gap-1.5 overflow-x-auto px-1 pb-0.5 scrollbar-hidden">
          <div role="radiogroup" aria-label={t("subscriptions.listed.new.batches")} className="flex shrink-0 gap-1.5">
            {batches.map((batch, index) => {
              const active = batch.key === selected;
              return (
                <button
                  key={batch.key}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  className={filterChipClassName(active)}
                  onClick={() => !active && onChange({ batch: index === 0 ? null : batch.key, newPage: 1 })}
                >
                  {batchLabel(batch, index)}
                  <span className={cn("tabular-nums", !active && "text-muted-foreground/80")}>
                    {formatNumber(batch.total, resolvedLocale)}
                  </span>
                </button>
              );
            })}
          </div>
          <span className="h-5 w-px shrink-0 bg-border" aria-hidden="true" />
          <button
            type="button"
            role="switch"
            aria-checked={state.newOwned}
            className={filterChipClassName(state.newOwned)}
            onClick={() => onChange({ newOwned: !state.newOwned, newPage: 1 })}
          >
            {t("subscriptions.listed.new.includeOwned")}
          </button>
        </div>
      )}
      <ListedSectionState
        loading={load.loading}
        error={page ? null : load.error}
        empty={items.length === 0}
        emptyText={t("subscriptions.listed.new.empty")}
        onRetry={load.retry}
      />
      {items.length > 0 && (
        <div className="space-y-4" aria-busy={load.loading}>
          <ListedGrid layout={layout}>
            {items.map((item) => (
              <ListedWorkCard
                key={item.code}
                item={item}
                context={<ListedCardStatus item={item} />}
                {...actions}
                onWorkChange={(workId, patch) =>
                  load.setData(
                    (current) => current && { ...current, items: patchListedItems(current.items, workId, patch) },
                  )
                }
              />
            ))}
          </ListedGrid>
          <WorkCollectionPagination
            placement="bottom"
            page={state.newPage}
            pageSize={page?.pageSize ?? layout.pageSize}
            totalItems={page?.total ?? 0}
            totalPages={totalPages}
            onPageChange={(newPage) => onChange({ newPage })}
          />
        </div>
      )}
    </section>
  );
}
