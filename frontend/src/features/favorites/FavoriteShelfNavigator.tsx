import {
  Check,
  ChevronDown,
  Heart,
  PanelLeftClose,
  PanelLeftOpen,
  Pencil,
  Plus,
  Zap,
  type LucideIcon,
} from "lucide-react";
import { useId, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { favoriteListIcon } from "@/components/favorite-list/favoriteListIcons";
import { PageHeaderTitle } from "@/components/pageHeader";
import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { SubNavActiveMark, SubNavColumn, SubNavHeading, subNavItemClassName } from "@/components/ui/sub-nav";
import type { FavoriteList } from "@/lib/api";
import { numberFormat } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { cn } from "@/lib/tailwindClassNames";

export type FavoriteShelfNavigation = {
  activeList: "all" | number;
  userLists: FavoriteList[];
  favoriteTotal: number;
  listCounts: Record<string, number>;
  /** New works of each smart list that has some. */
  newCounts: Record<string, number>;
  /** Counts stay hidden until the works counts arrive for this account. */
  worksCountsKnown: boolean;
  listsLoading: boolean;
  /** The lists did not load, so having none says nothing about the account. */
  listsFailed: boolean;
  onWorksShelf: (list: "all" | number) => void;
  onEditLists: () => void;
  onAddList: () => void;
};

type ShelfItem = {
  key: string;
  label: string;
  title: string;
  icon: LucideIcon;
  count: number | null;
  /** A smart list fills itself from a rule. */
  smart?: boolean;
  /** New works of a smart list, shown beside the count. */
  newCount?: number;
  active: boolean;
  onSelect: () => void;
};

function useShelfItems(navigation: FavoriteShelfNavigation) {
  const { t } = useTranslation();
  const worksCount = (value: number) => (navigation.worksCountsKnown ? value : null);
  const all: ShelfItem = {
    key: "all",
    // The page already says Favorites; the open shelf's header keeps the full name.
    label: t("favorites.allShort"),
    title: t("favorites.shelfAllDescription"),
    icon: Heart,
    count: worksCount(navigation.favoriteTotal),
    active: navigation.activeList === "all",
    onSelect: () => navigation.onWorksShelf("all"),
  };
  const lists: ShelfItem[] = navigation.userLists.map((list) => {
    const newCount = navigation.newCounts[String(list.id)] ?? 0;
    const smartTitle = list.kind === "smart" ? t("favorites.smart.kind") : "";
    return {
      key: `list-${list.id}`,
      label: list.name,
      title: [
        list.description || list.name,
        smartTitle,
        newCount > 0 ? t("favorites.smart.newCount", { count: newCount }) : "",
      ]
        .filter(Boolean)
        .join(" · "),
      icon: favoriteListIcon(list),
      count: worksCount(navigation.listCounts[String(list.id)] ?? 0),
      smart: list.kind === "smart",
      newCount: navigation.worksCountsKnown ? newCount : 0,
      active: navigation.activeList === list.id,
      onSelect: () => navigation.onWorksShelf(list.id),
    };
  });
  return { all, lists };
}

/**
 * The wide-layout shelf list: the whole collection, then the user's lists, in
 * the same column form as every other page's secondary navigation.
 * A list's chosen icon tells the lists apart; every item shows its name.
 * The page can hide the whole list with `FavoriteShelfListToggle`.
 */
export function FavoriteShelfSidebar({ id, navigation }: { id?: string; navigation: FavoriteShelfNavigation }) {
  const { t } = useTranslation();
  const { all, lists } = useShelfItems(navigation);
  const sections: { key: string; heading: string; content: ReactNode; actions?: ReactNode }[] = [
    {
      key: "lists",
      heading: t("favorites.myLists"),
      actions: (
        <>
          <ShelfSectionAction
            label={t("favorites.addList")}
            disabled={navigation.listsLoading}
            onClick={navigation.onAddList}
          >
            <Plus className="h-3.5 w-3.5" />
          </ShelfSectionAction>
          <ShelfSectionAction
            label={t("favorites.editLists")}
            disabled={navigation.listsLoading}
            onClick={navigation.onEditLists}
          >
            <Pencil className="h-3.5 w-3.5" />
          </ShelfSectionAction>
        </>
      ),
      content: navigation.listsLoading ? (
        <ShelfSkeletonRows />
      ) : (
        <>
          {lists.map((item) => (
            <ShelfSidebarItem key={item.key} item={item} />
          ))}
          {lists.length === 0 && !navigation.listsFailed && (
            <button type="button" className={subNavItemClassName(false, "text-xs")} onClick={navigation.onAddList}>
              <Plus className="h-4 w-4 shrink-0" />
              {t("favorites.createFirstList")}
            </button>
          )}
        </>
      ),
    },
  ];

  return (
    <SubNavColumn>
      <nav id={id} aria-label={t("favorites.shelves")} className="app-scrollbar min-h-0 overflow-y-auto">
        <div className="grid gap-4">
          <div className="grid gap-0.5">
            <ShelfSidebarItem item={all} />
          </div>
          {sections.map((section) => (
            <ShelfSection key={section.key} heading={section.heading} actions={section.actions}>
              {section.content}
            </ShelfSection>
          ))}
        </div>
      </nav>
    </SubNavColumn>
  );
}

/** Hides or shows the wide-layout shelf list, so the works can take the full width. */
export function FavoriteShelfListToggle({
  hidden,
  controls,
  onToggle,
}: {
  hidden: boolean;
  /** Id of the shelf list while it is shown. */
  controls: string;
  onToggle: () => void;
}) {
  const { t } = useTranslation();
  const label = hidden ? t("favorites.showShelves") : t("favorites.hideShelves");
  const Icon = hidden ? PanelLeftOpen : PanelLeftClose;
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      className="h-9 w-9 shrink-0 text-muted-foreground"
      title={label}
      aria-label={label}
      aria-expanded={!hidden}
      aria-controls={hidden ? undefined : controls}
      onClick={onToggle}
    >
      <Icon className="h-4 w-4" />
    </Button>
  );
}

function ShelfSection({ heading, actions, children }: { heading: string; actions?: ReactNode; children: ReactNode }) {
  const headingID = useId();
  return (
    <section aria-labelledby={headingID} className="min-w-0">
      <SubNavHeading id={headingID} actions={actions}>
        {heading}
      </SubNavHeading>
      <div className="grid gap-0.5">{children}</div>
    </section>
  );
}

function ShelfSectionAction({
  label,
  disabled,
  onClick,
  children,
}: {
  label: string;
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      className="h-7 w-7 text-muted-foreground"
      title={label}
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
    </Button>
  );
}

function ShelfSidebarItem({ item }: { item: ShelfItem }) {
  return (
    <button
      type="button"
      aria-pressed={item.active}
      title={item.title}
      className={subNavItemClassName(item.active)}
      onClick={item.onSelect}
    >
      {item.active && <SubNavActiveMark />}
      <span data-sub-nav-icon="" className="relative grid h-5 w-5 shrink-0 place-items-center">
        <item.icon className="h-5 w-5" aria-hidden="true" />
        {item.smart && <SmartListMark />}
      </span>
      <span className="min-w-0 flex-1 truncate">{item.label}</span>
      {Boolean(item.newCount) && <SmartListNewCount count={item.newCount ?? 0} />}
      {item.count !== null && <span className="shrink-0 text-xs tabular-nums">{item.count}</span>}
    </button>
  );
}

/** Marks a list icon as a smart list. */
function SmartListMark() {
  return (
    <span
      aria-hidden="true"
      className="absolute -bottom-1 -right-1 grid h-3.5 w-3.5 place-items-center rounded-full bg-background text-primary ring-1 ring-border"
    >
      <Zap className="h-2.5 w-2.5" />
    </span>
  );
}

function SmartListNewCount({ count }: { count: number }) {
  const { t } = useTranslation();
  return (
    <span
      className="shrink-0 rounded-full bg-primary px-1.5 text-2xs font-semibold leading-4 tabular-nums text-primary-foreground"
      title={t("favorites.smart.newCount", { count })}
    >
      <span aria-hidden="true">{count}</span>
      <span className="sr-only">{t("favorites.smart.newCount", { count })}</span>
    </span>
  );
}

function ShelfSkeletonRows() {
  return (
    <>
      {Array.from({ length: 3 }, (_, index) => (
        <div key={index} className="skeleton-reveal flex min-h-11 items-center gap-3 px-3">
          <Skeleton className="h-5 w-5 shrink-0" />
          <Skeleton className="h-3 flex-1" />
        </div>
      ))}
    </>
  );
}

const shelfMenuItemClassName =
  "flex min-h-11 w-full items-center gap-2.5 rounded-md px-3 py-1.5 text-left transition-colors hover:bg-muted focus-visible:bg-muted focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50";

/**
 * The phone shelf picker in the app header, in place of the page name: the
 * open shelf with its works count, opening a menu of every shelf followed by
 * Add list and Edit lists.
 */
export function FavoriteShelfHeaderMenu({
  navigation,
  worksTotal,
}: {
  navigation: FavoriteShelfNavigation;
  /** The open shelf's works count, once it is known. */
  worksTotal: number | null;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const { all, lists } = useShelfItems(navigation);
  const [open, setOpen] = useState(false);
  const anchorRef = useRef<HTMLDivElement | null>(null);
  const items = [all, ...lists];
  const current = items.find((item) => item.active);
  const choose = (action: () => void) => {
    setOpen(false);
    action();
  };

  return (
    <PageHeaderTitle replacesTitle>
      <div className="relative min-w-0 max-w-[11rem]" ref={anchorRef}>
        <button
          type="button"
          className="inline-flex h-9 max-w-full min-w-0 items-center gap-1.5 rounded-[var(--control-radius)] px-2 text-sm font-semibold text-foreground transition-colors hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring aria-expanded:bg-muted"
          aria-haspopup="menu"
          aria-expanded={open}
          aria-label={t("favorites.shelfMenuLabel", { list: current?.label ?? t("favorites.lists") })}
          onClick={() => setOpen((value) => !value)}
        >
          {current ? (
            <>
              <current.icon className="h-4 w-4 shrink-0 text-primary" aria-hidden="true" />
              <span className="min-w-0 truncate">{current.label}</span>
            </>
          ) : (
            <Skeleton className="h-4 w-20" />
          )}
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
        </button>
        <AnchoredPopover
          open={open}
          anchorRef={anchorRef}
          onOpenChange={setOpen}
          bottomCollisionPadding={168}
          className="w-max min-w-48 max-w-[min(18rem,calc(100vw-1.5rem))] p-1 text-sm"
        >
          <div role="menu" aria-label={t("favorites.lists")}>
            {items.map((item) => (
              <button
                key={item.key}
                type="button"
                role="menuitemradio"
                aria-checked={item.active}
                title={item.title}
                className={cn(shelfMenuItemClassName, item.active && "bg-primary/10 font-medium text-primary")}
                onClick={() => choose(item.onSelect)}
              >
                <span
                  className={cn(
                    "relative grid h-5 w-5 shrink-0 place-items-center",
                    !item.active && "text-muted-foreground",
                  )}
                >
                  <item.icon className="h-4 w-4" aria-hidden="true" />
                  {item.smart && <SmartListMark />}
                </span>
                <span className="min-w-0 flex-1 truncate">{item.label}</span>
                {Boolean(item.newCount) && <SmartListNewCount count={item.newCount ?? 0} />}
                {item.count !== null && (
                  <span className="shrink-0 text-xs tabular-nums text-muted-foreground">{item.count}</span>
                )}
                {item.active && <Check className="h-4 w-4 shrink-0" aria-hidden="true" />}
              </button>
            ))}
            {navigation.listsLoading && <ShelfSkeletonRows />}
            <div role="separator" className="mx-2 my-1 h-px bg-border" />
            <button
              type="button"
              role="menuitem"
              className={shelfMenuItemClassName}
              disabled={navigation.listsLoading}
              onClick={() => choose(navigation.onAddList)}
            >
              <Plus className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
              {t("favorites.addList")}
            </button>
            <button
              type="button"
              role="menuitem"
              className={shelfMenuItemClassName}
              disabled={navigation.listsLoading}
              onClick={() => choose(navigation.onEditLists)}
            >
              <Pencil className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
              {t("favorites.editLists")}
            </button>
          </div>
        </AnchoredPopover>
      </div>
      {worksTotal !== null && (
        <p className="min-w-0 shrink-0 truncate text-xs text-muted-foreground">
          {t("library.resultCount", { value: numberFormat(resolvedLocale).format(worksTotal) })}
        </p>
      )}
    </PageHeaderTitle>
  );
}
