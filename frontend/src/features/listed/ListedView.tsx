import { useCallback, useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { FloatingSelect } from "@/components/ui/floating-select";
import type { DLTreeSummary } from "@/lib/api";

import { ListedAllSection } from "./ListedAllSection";
import type { ListedState } from "./listedModel";
import { ListedNewSection } from "./ListedNewSection";
import type { ListedLayout } from "./ListedParts";
import { ListedPicksSection } from "./ListedPicksSection";
import { useListedWatch } from "./ListedWorkCard";

/**
 * Discover's Listed view: the works the enabled list sources (DLTree) list,
 * which the library mostly lacks, in three sections one after another: New
 * listings, Maybe like, and All. The page keeps the view's state in its
 * address and hands it in; `section` scrolls to its section once.
 */
export function ListedView({
  summary,
  state,
  layout,
  demo,
  canWatch,
  canMark,
  onStateChange,
  onOpenWork,
}: {
  summary: DLTreeSummary;
  state: ListedState;
  layout: ListedLayout;
  demo: boolean;
  canWatch: boolean;
  canMark: boolean;
  /** `push` records the change as a history entry of its own. */
  onStateChange: (next: ListedState, history: "push" | "replace") => void;
  onOpenWork: (code: string) => void;
}) {
  const watch = useListedWatch();
  // `sources:write` may start a card fill of the listed works the account likes.
  const auth = useAuth();
  const canFill = !demo && !auth.demoMode && auth.hasPermission("sources:write");
  const actions = { demo, cardLayout: layout.cardLayout, canWatch, canMark, watch, onOpenWork, onWorkChange: () => {} };
  const latest = useRef(state);
  latest.current = state;

  // A section named in the address scrolls into view once, after it renders.
  const scrolledTo = useRef<string | null>(null);
  useEffect(() => {
    if (!state.section || scrolledTo.current === state.section) return;
    scrolledTo.current = state.section;
    const frame = window.requestAnimationFrame(() =>
      document.getElementById(`listed-${state.section}`)?.scrollIntoView({ block: "start" }),
    );
    return () => window.cancelAnimationFrame(frame);
  }, [state.section]);

  const changeNew = useCallback(
    (patch: Partial<ListedState>) => onStateChange({ ...latest.current, ...patch }, "replace"),
    [onStateChange],
  );
  // A change to All's filters returns to its first page; a page or browse change is its own history entry.
  const changeAll = useCallback(
    (patch: Partial<ListedState>) => {
      const next = { ...latest.current, ...patch, section: "all" as const };
      if (!("page" in patch)) next.page = 1;
      onStateChange(next, "page" in patch || "browse" in patch ? "push" : "replace");
    },
    [onStateChange],
  );
  const viewAll = () => {
    scrolledTo.current = null;
    onStateChange(
      { ...latest.current, section: "all", browse: "works", worksOrder: "added", desc: true, page: 1 },
      "push",
    );
  };

  return (
    <div className="min-w-0 space-y-8">
      <ListedNewSection state={state} layout={layout} actions={actions} onChange={changeNew} onViewAll={viewAll} />
      <ListedPicksSection source={state.source} layout={layout} actions={actions} canFill={canFill} />
      <ListedAllSection state={state} summary={summary} layout={layout} actions={actions} onChange={changeAll} />
    </div>
  );
}

/**
 * Chooses which list source the view shows, or all of them together; it
 * shows only while more than one is enabled. The names are the sources' own.
 */
export function ListedSourcePicker({
  summary,
  source,
  onChange,
}: {
  summary: DLTreeSummary;
  source: number | null;
  onChange: (source: number | null) => void;
}) {
  const { t } = useTranslation();
  if (summary.sources.length < 2) return null;
  const options = [
    { value: "", label: t("subscriptions.listed.allSources") },
    ...summary.sources.map((item) => ({ value: String(item.sourceId), label: item.displayName })),
  ];
  return (
    <FloatingSelect
      value={source ? String(source) : ""}
      options={options}
      ariaLabel={t("subscriptions.listed.source")}
      onValueChange={(value) => onChange(value ? Number(value) : null)}
      className="h-8 w-auto min-w-[7rem] max-w-[12rem]"
    />
  );
}
