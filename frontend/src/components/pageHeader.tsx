import { createContext, useContext, useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

import { usePageActive } from "@/components/pageActive";
import { usePageTitle } from "@/components/pageTitle";

export { PageActiveProvider } from "@/components/pageActive";

/**
 * Detail pages hand their return action to the app header instead of rendering
 * their own back button, and a browse page can place its phone title there.
 * Only the visible page may claim the header.
 */
export type PageHeaderBack = {
  /** Accessible name and tooltip of the header back button, e.g. "Back to circles". */
  label: string;
  /** Entity shown beside the section name on wide layouts, which also names the browser tab. */
  title?: string;
  onBack: () => void;
};

type PageHeaderEntry = PageHeaderBack & { id: string };

type PageHeaderRegistry = {
  set: (entry: PageHeaderEntry) => void;
  remove: (id: string) => void;
};

const PageHeaderRegistryContext = createContext<PageHeaderRegistry | null>(null);
const PageHeaderBackContext = createContext<PageHeaderBack | null>(null);
type HeaderSlotContextValue = {
  slot: HTMLElement | null;
  setSlot: (slot: HTMLElement | null) => void;
};
const PageHeaderTitleSlotContext = createContext<HeaderSlotContextValue | null>(null);
const PageHeaderDetailSlotContext = createContext<HeaderSlotContextValue | null>(null);
const PageHeaderActionsSlotContext = createContext<HeaderSlotContextValue | null>(null);

export function PageHeaderProvider({ children }: { children: ReactNode }) {
  const [entries, setEntries] = useState<readonly PageHeaderEntry[]>([]);
  const [titleSlot, setTitleSlot] = useState<HTMLElement | null>(null);
  const [detailSlot, setDetailSlot] = useState<HTMLElement | null>(null);
  const [actionsSlot, setActionsSlot] = useState<HTMLElement | null>(null);
  const titleSlotValue = useMemo(() => ({ slot: titleSlot, setSlot: setTitleSlot }), [titleSlot]);
  const detailSlotValue = useMemo(() => ({ slot: detailSlot, setSlot: setDetailSlot }), [detailSlot]);
  const actionsSlotValue = useMemo(() => ({ slot: actionsSlot, setSlot: setActionsSlot }), [actionsSlot]);
  const registry = useMemo<PageHeaderRegistry>(
    () => ({
      set: (entry) =>
        setEntries((current) => {
          const index = current.findIndex((item) => item.id === entry.id);
          if (index < 0) return [...current, entry];
          const next = [...current];
          next[index] = entry;
          return next;
        }),
      remove: (id) => setEntries((current) => current.filter((item) => item.id !== id)),
    }),
    [],
  );
  const back = entries[entries.length - 1] ?? null;
  return (
    <PageHeaderRegistryContext.Provider value={registry}>
      <PageHeaderBackContext.Provider value={back}>
        <PageHeaderTitleSlotContext.Provider value={titleSlotValue}>
          <PageHeaderDetailSlotContext.Provider value={detailSlotValue}>
            <PageHeaderActionsSlotContext.Provider value={actionsSlotValue}>
              {children}
            </PageHeaderActionsSlotContext.Provider>
          </PageHeaderDetailSlotContext.Provider>
        </PageHeaderTitleSlotContext.Provider>
      </PageHeaderBackContext.Provider>
    </PageHeaderRegistryContext.Provider>
  );
}

/**
 * Where a browse page's own phone title, such as the Library source menu, or
 * what it adds to its name, such as a count, renders in the app header. It
 * collapses while empty.
 */
export function PageHeaderTitleSlot({ className }: { className?: string }) {
  const context = useContext(PageHeaderTitleSlotContext);
  return <div ref={context?.setSlot} className={className} />;
}

/**
 * Renders its children in the header title slot, after the page name, while
 * the calling page is the visible one. With `replacesTitle` the children are
 * the page's own title control and the page name gives way to them. With
 * `fillsHeader` they take the whole phone header after the app icon, such as
 * an open search field, and its actions step aside. A page that passes `flush`
 * draws the phone header's surface itself: none while true, so the header joins
 * the page below it, and an opaque one while false. The children keep the
 * page's own state and context; nothing renders while a detail page holds the
 * header's back button.
 */
export function PageHeaderTitle({
  children,
  replacesTitle = false,
  fillsHeader = false,
  flush,
}: {
  children: ReactNode;
  replacesTitle?: boolean;
  fillsHeader?: boolean;
  flush?: boolean;
}) {
  const context = useContext(PageHeaderTitleSlotContext);
  const active = usePageActive();
  if (!active || !context?.slot) return null;
  return createPortal(
    <>
      {replacesTitle && <span data-replaces-page-title hidden />}
      {fillsHeader && <span data-fills-page-header hidden />}
      {flush !== undefined && <span data-page-header-flush={flush} hidden />}
      {children}
    </>,
    context.slot,
  );
}

/** Where a browse page's own phone header action, such as Search, renders before the shell's. */
export function PageHeaderActionsSlot({ className }: { className?: string }) {
  const context = useContext(PageHeaderActionsSlotContext);
  return <div ref={context?.setSlot} className={className} />;
}

/**
 * Renders its children in the header actions slot while the calling page is
 * the visible one. As with PageHeaderTitle, nothing renders while a detail
 * page, which can cover its own list, holds the header's back button.
 */
export function PageHeaderActions({ children }: { children: ReactNode }) {
  const context = useContext(PageHeaderActionsSlotContext);
  const active = usePageActive();
  const back = useContext(PageHeaderBackContext);
  if (!active || back || !context?.slot) return null;
  return createPortal(children, context.slot);
}

/**
 * Where a detail page's own phone header content, such as a work code, renders
 * after the back button and section name. It collapses while empty.
 */
export function PageHeaderDetailSlot({ className }: { className?: string }) {
  const context = useContext(PageHeaderDetailSlotContext);
  return <div ref={context?.setSlot} className={className} />;
}

/** Renders its children in the header detail slot while the calling page is the visible one. */
export function PageHeaderDetail({ children }: { children: ReactNode }) {
  const context = useContext(PageHeaderDetailSlotContext);
  const active = usePageActive();
  if (!active || !context?.slot) return null;
  return createPortal(children, context.slot);
}

export function usePageHeaderBackState() {
  return useContext(PageHeaderBackContext);
}

/**
 * Claims the app header back button and names the browser tab while the calling
 * page is the visible one. `tabTitle` names the tab where the page shows
 * something more specific than the header's title, such as a circle's series.
 */
export function usePageHeaderBack({
  label,
  title,
  tabTitle = title,
  onBack,
  enabled = true,
}: PageHeaderBack & { tabTitle?: string; enabled?: boolean }) {
  usePageTitle(enabled ? tabTitle : undefined);
  const registry = useContext(PageHeaderRegistryContext);
  const active = usePageActive();
  const id = useId();
  const onBackRef = useRef(onBack);
  useEffect(() => {
    onBackRef.current = onBack;
  });
  useEffect(() => {
    if (!registry || !active || !enabled) return;
    registry.set({ id, label, title, onBack: () => onBackRef.current() });
    return () => registry.remove(id);
  }, [active, enabled, id, label, registry, title]);
}

/** Render-nothing form of usePageHeaderBack for early-return branches. */
export function PageHeaderBackAction(props: PageHeaderBack & { enabled?: boolean }) {
  usePageHeaderBack(props);
  return null;
}
