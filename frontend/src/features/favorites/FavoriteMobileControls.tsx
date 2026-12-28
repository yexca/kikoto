import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import {
  PhoneHeaderCount,
  PhoneHeaderSearchButton,
  PhoneHeaderSearchField,
  PhoneToolbarDivider,
  usePhoneHeaderSearch,
} from "@/components/collection/PhoneHeaderSearch";
import { PageHeaderTitle } from "@/components/pageHeader";
import { usePageAtTop } from "@/hooks/usePageAtTop";
import { cn } from "@/lib/tailwindClassNames";
import { FavoriteShelfMenu, type FavoriteShelfNavigation } from "./FavoriteShelfNavigator";

/**
 * The phone shelf controls. The app header names the open shelf, which opens
 * the shelf menu, with its works count after it and Search before the shell's
 * actions. Search turns the header into the search field; the shelf and count
 * move to the start of the toolbar row meanwhile, so a query can follow the
 * viewer to another shelf. The toolbar is one frameless row: the order and
 * the filter as text, then View. The order's name truncates before the row
 * overflows.
 */
export function FavoriteMobileControls({
  navigation,
  worksTotal,
  query,
  onQueryChange,
  sort,
  filter,
  viewMenu,
  joinsHeader,
}: {
  navigation: FavoriteShelfNavigation;
  /** The open shelf's works count, once it is known. */
  worksTotal: number | null;
  query: string;
  onQueryChange: (value: string) => void;
  sort: ReactNode;
  filter: ReactNode;
  viewMenu: ReactNode;
  /** Set when nothing sits between the header and this row. */
  joinsHeader: boolean;
}) {
  const { t } = useTranslation();
  const atTop = usePageAtTop();
  const search = usePhoneHeaderSearch(query, onQueryChange);
  const count = <PhoneHeaderCount value={worksTotal} describe={(value) => t("library.resultCount", { value })} />;

  return (
    <div
      className={cn(
        "mb-1 flex min-h-10 min-w-0 items-center justify-between gap-1",
        joinsHeader && "-mt-[var(--page-padding-y)]",
      )}
      data-toast-avoid
    >
      <PageHeaderTitle replacesTitle fillsHeader={search.open} flush={atTop}>
        {search.open ? (
          <PhoneHeaderSearchField
            search={search}
            query={query}
            placeholder={t("library.mobileSearchPlaceholder")}
            label={t("library.searchPlaceholder")}
            onQueryChange={onQueryChange}
          />
        ) : (
          <>
            <FavoriteShelfMenu navigation={navigation} placement="header" />
            {/* The shelf's name truncates before the count does. */}
            {count}
          </>
        )}
      </PageHeaderTitle>
      <PhoneHeaderSearchButton search={search} />
      {/* The first control's text and the last one's icon line up with the works' edges. */}
      <div className="-ml-2 flex min-w-0 flex-1 items-center gap-1">
        {search.open && (
          <>
            <FavoriteShelfMenu navigation={navigation} placement="toolbar" />
            {count}
            <PhoneToolbarDivider className="ml-1.5" />
          </>
        )}
        {sort}
        {filter}
      </div>
      <div className="-mr-3 shrink-0">{viewMenu}</div>
    </div>
  );
}
