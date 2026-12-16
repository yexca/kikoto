import { Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { CollectionFilterPicker } from "@/components/collection/CollectionFilterPicker";
import { SortControl } from "@/components/collection/SortControl";
import { creatorCollectionClassName } from "@/components/creator/CreatorCard";
import { FloatingSelect } from "@/components/ui/floating-select";
import { filterChipClassName, segmentedItemClassName, segmentedListClassName } from "@/components/ui/segmented";
import { WorkCollectionPagination } from "@/components/work-collection/WorkCollectionPagination";
import { WorkSectionHeading } from "@/components/work-collection/WorkSectionHeading";
import { formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type DLTreeCircle, type DLTreeSummary, type OpenListCardCoverage } from "@/lib/api";
import { openCircleRoute } from "@/lib/circleNavigationState";
import { startLoad } from "@/lib/effectScope";
import { dismissKeyboardOnEnter } from "@/lib/keyboard";
import { cn } from "@/lib/tailwindClassNames";

import { ListedCircleCard } from "./ListedCircleCard";
import {
  LISTED_CIRCLES_ORDERS,
  LISTED_OWNERSHIPS,
  LISTED_WORKS_ORDERS,
  listedCoverageShares,
  listedTerm,
  listedWorksQuery,
  listingOnlyCodes,
  type ListedState,
} from "./listedModel";
import { ListedGrid, ListedSectionState, type ListedLayout } from "./ListedParts";
import { ListedCardStatus, ListedWorkCard, patchListedItems, type ListedCardActions } from "./ListedWorkCard";
import { useListedLoad } from "./useListedLoad";

/** How long typing waits before the search asks the server. */
const SEARCH_DELAY_MS = 300;

/**
 * All: every listed work, searched, filtered by ownership and, when a
 * server declares it, by type, ordered, and paged; or the circles that group
 * them. Above the works, the card coverage says how much of the list the tag
 * and rating filters can see.
 */
export function ListedAllSection({
  state,
  summary,
  layout,
  actions,
  onChange,
}: {
  state: ListedState;
  summary: DLTreeSummary;
  layout: ListedLayout;
  actions: ListedCardActions;
  onChange: (patch: Partial<ListedState>) => void;
}) {
  const { t } = useTranslation();
  const circles = state.browse === "circles";
  const coverage =
    (state.source ? summary.sources.find((item) => item.sourceId === state.source)?.coverage : summary.coverage) ??
    null;
  const offersTypes = summary.fields.includes("workType");

  return (
    <section id="listed-all" className="min-w-0 scroll-mt-24" aria-labelledby="listed-all-heading">
      <WorkSectionHeading id="listed-all-heading" title={t("subscriptions.listed.sections.all")} />
      <ListedAllToolbar state={state} offersTypes={offersTypes} onChange={onChange} />
      <ListedTerms state={state} onChange={onChange} />
      {circles ? (
        <ListedCircles state={state} pageSize={layout.pageSize} onChange={onChange} />
      ) : (
        <>
          {coverage && coverage.codes > 0 && <ListedCoverage coverage={coverage} />}
          <ListedWorks state={state} layout={layout} actions={actions} onChange={onChange} />
        </>
      )}
    </section>
  );
}

function ListedAllToolbar({
  state,
  offersTypes,
  onChange,
}: {
  state: ListedState;
  offersTypes: boolean;
  onChange: (patch: Partial<ListedState>) => void;
}) {
  const { t } = useTranslation();
  const circles = state.browse === "circles";
  const [query, setQuery] = useState(state.q);
  useEffect(() => setQuery(state.q), [state.q]);
  useEffect(() => {
    if (query.trim() === state.q.trim()) return;
    const timer = window.setTimeout(() => onChange({ q: query }), SEARCH_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [query, state.q, onChange]);
  const searchLabel = circles ? t("subscriptions.listed.all.searchCircles") : t("subscriptions.listed.all.search");
  const types = useListedTypes(state.source, state.ownership, offersTypes && !circles);
  const typeOptions = [
    { value: "", label: t("subscriptions.listed.all.allTypes") },
    ...types.map((item) => ({ value: item.value, label: `${item.value} (${item.count})` })),
  ];

  return (
    <div className="mb-3 flex flex-wrap items-center gap-x-2 gap-y-2" data-toast-avoid>
      <div className="search-field flex min-h-10 w-full min-w-0 items-center gap-2 rounded-lg border bg-card px-3 text-sm sm:w-auto sm:min-w-[14rem] sm:max-w-xl sm:flex-1">
        <Search className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <input
          className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground"
          enterKeyHint="search"
          value={query}
          onKeyDown={dismissKeyboardOnEnter}
          onChange={(event) => setQuery(event.target.value)}
          placeholder={searchLabel}
          aria-label={searchLabel}
        />
        {query.trim() && (
          <button
            type="button"
            className="touch-target grid h-8 w-8 shrink-0 place-items-center rounded-sm text-muted-foreground hover:text-foreground"
            onClick={() => {
              setQuery("");
              onChange({ q: "" });
            }}
            aria-label={t("collection.clearSearch")}
            title={t("collection.clearSearch")}
          >
            <X className="h-4 w-4" />
          </button>
        )}
      </div>
      <div className="ml-auto flex min-w-0 shrink-0 flex-wrap items-center gap-2">
        <div role="radiogroup" aria-label={t("subscriptions.listed.all.browse")} className={segmentedListClassName()}>
          {(["works", "circles"] as const).map((browse) => (
            <button
              key={browse}
              type="button"
              role="radio"
              aria-checked={state.browse === browse}
              className={segmentedItemClassName(state.browse === browse, "h-7 px-2.5 text-xs")}
              onClick={() => state.browse !== browse && onChange({ browse, q: "", page: 1 })}
            >
              {t(`subscriptions.listed.all.browseBy.${browse}`)}
            </button>
          ))}
        </div>
        {circles ? (
          <FloatingSelect
            value={state.circlesOrder}
            options={LISTED_CIRCLES_ORDERS.map((order) => ({
              value: order,
              label: t(`subscriptions.listed.all.circleOrders.${order}`),
            }))}
            ariaLabel={t("library.sort")}
            onValueChange={(value) => {
              const order = LISTED_CIRCLES_ORDERS.find((item) => item === value);
              if (order) onChange({ circlesOrder: order });
            }}
            className="h-8 w-auto min-w-[8rem]"
          />
        ) : (
          <SortControl
            options={LISTED_WORKS_ORDERS.map((order) => ({
              value: order,
              label: t(`subscriptions.listed.all.orders.${order}`),
            }))}
            value={state.worksOrder}
            direction={state.desc ? "desc" : "asc"}
            onChange={(order) => onChange({ worksOrder: order })}
            onDirectionChange={(direction) => onChange({ desc: direction === "desc" })}
            align="end"
          />
        )}
        {offersTypes && !circles && types.length > 0 && (
          <CollectionFilterPicker
            label={t("subscriptions.listed.all.type")}
            value={state.types[0] ?? ""}
            defaultValue=""
            options={typeOptions}
            onChange={(value) => onChange({ types: value ? [value] : [] })}
          />
        )}
        <CollectionFilterPicker
          label={t("subscriptions.listed.all.ownership")}
          value={state.ownership}
          defaultValue="unowned"
          options={LISTED_OWNERSHIPS.map((ownership) => ({
            value: ownership,
            label: t(`subscriptions.listed.ownership.${ownership}`),
          }))}
          onChange={(ownership) => onChange({ ownership })}
        />
      </div>
    </div>
  );
}

/** The listed types with their counts, for a type filter; empty while a server declares none. */
function useListedTypes(source: number | null, ownership: ListedState["ownership"], enabled: boolean) {
  const [types, setTypes] = useState<{ value: string; count: number }[]>([]);
  useEffect(() => {
    if (!enabled) {
      setTypes([]);
      return;
    }
    return startLoad((signal) => api.getDLTreeTypes({ source, ownership }, signal), {
      onSuccess: (answer) => setTypes(answer.items),
      onError: () => setTypes([]),
    });
  }, [source, ownership, enabled]);
  return types;
}

/** The circle, tag, voice, and type terms in force, each with a way to remove it. */
function ListedTerms({ state, onChange }: { state: ListedState; onChange: (patch: Partial<ListedState>) => void }) {
  const { t } = useTranslation();
  const chips = [
    ...state.circles.map((value) => ({ kind: "circle" as const, value })),
    ...state.voices.map((value) => ({ kind: "voice" as const, value })),
    ...state.tags.map((value) => ({ kind: "tag" as const, value })),
  ];
  if (chips.length === 0) return null;
  const remove = (kind: "circle" | "voice" | "tag", value: string) => {
    if (kind === "circle") onChange({ circles: state.circles.filter((item) => item !== value) });
    if (kind === "voice") onChange({ voices: state.voices.filter((item) => item !== value) });
    if (kind === "tag") onChange({ tags: state.tags.filter((item) => item !== value) });
  };
  return (
    <div className="mb-3 flex flex-wrap gap-1.5">
      {chips.map((chip) => {
        const term = listedTerm(chip.value);
        const label = t(`subscriptions.listed.all.terms.${chip.kind}`, { name: term.name });
        const text = term.exclude ? t("subscriptions.listed.all.terms.excluded", { term: label }) : label;
        return (
          <button
            key={`${chip.kind}:${chip.value}`}
            type="button"
            className={filterChipClassName(true)}
            aria-label={t("subscriptions.listed.all.terms.remove", { term: text })}
            title={t("subscriptions.listed.all.terms.remove", { term: text })}
            onClick={() => remove(chip.kind, chip.value)}
          >
            {text}
            <X className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        );
      })}
    </div>
  );
}

/**
 * How many listed codes a card describes, as one bar: through a library
 * work, through a DLsite card, or as a code DLsite does not list. Tag and
 * rating filters match only works with a card, which the line says.
 */
function ListedCoverage({ coverage }: { coverage: OpenListCardCoverage }) {
  const { t } = useTranslation();
  const shares = listedCoverageShares(coverage);
  const percent = (share: number) => Math.floor(share * 100);
  const label = t("subscriptions.listed.coverage.label", {
    percent: percent(shares.covered),
    library: percent(shares.library),
    card: percent(shares.card),
    notFound: percent(shares.notFound),
  });
  return (
    <div className="mb-3 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span
        role="img"
        aria-label={label}
        title={label}
        className="flex h-1.5 w-40 shrink-0 gap-px overflow-hidden rounded-full bg-muted"
      >
        <span className="h-full bg-success" style={{ width: `${shares.library * 100}%` }} />
        <span className="h-full bg-primary/70" style={{ width: `${shares.card * 100}%` }} />
        <span className="h-full bg-muted-foreground/40" style={{ width: `${shares.notFound * 100}%` }} />
      </span>
      <span className="tabular-nums" aria-hidden="true">
        {label}
      </span>
      <span className="min-w-0">{t("subscriptions.listed.coverage.note")}</span>
    </div>
  );
}

function ListedWorks({
  state,
  layout,
  actions,
  onChange,
}: {
  state: ListedState;
  layout: ListedLayout;
  actions: ListedCardActions;
  onChange: (patch: Partial<ListedState>) => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const request = listedWorksQuery(state, layout.pageSize);
  const load = useListedLoad(
    JSON.stringify(request),
    (signal) => api.getDLTreeWorks(request, signal),
    (page) => listingOnlyCodes(page.items).length > 0,
  );
  const page = load.data;
  const items = page?.items ?? [];
  const totalPages = page ? Math.max(1, Math.ceil(page.total / Math.max(1, page.pageSize))) : 1;
  return (
    <>
      <ListedSectionState
        loading={load.loading}
        error={page ? null : load.error}
        empty={items.length === 0}
        emptyText={t("subscriptions.listed.all.empty")}
        onRetry={load.retry}
      />
      {items.length > 0 && page && (
        <div className="space-y-4" aria-busy={load.loading}>
          <p className="text-xs tabular-nums text-muted-foreground">
            {t("subscriptions.listed.all.count", {
              count: page.total,
              value: formatNumber(page.total, resolvedLocale),
            })}
          </p>
          <ListedGrid layout={layout}>
            {items.map((item) => (
              <ListedWorkCard
                key={item.code}
                item={item}
                context={<ListedCardStatus item={item} added={state.worksOrder === "added"} />}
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
            page={state.page}
            pageSize={page.pageSize}
            totalItems={page.total}
            totalPages={totalPages}
            onPageChange={(next) => onChange({ page: next })}
          />
        </div>
      )}
    </>
  );
}

/**
 * The circles of the listed works. A circle that matches a known circle
 * opens its page on its listed works; any other narrows All to its name.
 */
function ListedCircles({
  state,
  pageSize,
  onChange,
}: {
  state: ListedState;
  pageSize: number;
  onChange: (patch: Partial<ListedState>) => void;
}) {
  const { t } = useTranslation();
  const request = {
    source: state.source,
    q: state.q,
    ownership: state.ownership,
    order: state.circlesOrder,
    page: state.page,
    pageSize,
  };
  const load = useListedLoad(JSON.stringify(request), (signal) => api.getDLTreeCircles(request, signal));
  const page = load.data;
  const items = page?.items ?? [];
  const totalPages = page ? Math.max(1, Math.ceil(page.total / Math.max(1, page.pageSize))) : 1;
  const open = (circle: DLTreeCircle) => {
    if (circle.circleId) openCircleRoute(circle.circleId, { availability: "listed" });
    else onChange({ browse: "works", circles: [circle.name], q: "", page: 1 });
  };
  return (
    <>
      <ListedSectionState
        loading={load.loading}
        error={page ? null : load.error}
        empty={items.length === 0}
        emptyText={t("subscriptions.listed.circles.empty")}
        onRetry={load.retry}
      />
      {items.length > 0 && page && (
        <div className="space-y-4" aria-busy={load.loading}>
          <ul className={cn(creatorCollectionClassName)}>
            {items.map((circle) => (
              <ListedCircleCard
                key={`${circle.circleId ?? ""}:${circle.name}`}
                circle={circle}
                onOpen={() => open(circle)}
              />
            ))}
          </ul>
          <WorkCollectionPagination
            placement="bottom"
            page={state.page}
            pageSize={page.pageSize}
            totalItems={page.total}
            totalPages={totalPages}
            onPageChange={(next) => onChange({ page: next })}
          />
        </div>
      )}
    </>
  );
}
