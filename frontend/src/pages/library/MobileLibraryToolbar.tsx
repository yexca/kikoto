import { Plus } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import {
  PhoneHeaderCount,
  PhoneHeaderSearchButton,
  PhoneHeaderSearchField,
  phoneHeaderSearchFieldButtonClassName,
  PhoneToolbarDivider,
  usePhoneHeaderSearch,
} from "@/components/collection/PhoneHeaderSearch";
import { PageHeaderTitle } from "@/components/pageHeader";
import { usePageAtTop } from "@/hooks/usePageAtTop";
import { cn } from "@/lib/tailwindClassNames";

import { LibrarySourceMenu, type LibrarySourceProps } from "./LibraryPrimaryTabs";

/**
 * The phone Library controls. The app header names the source, which opens
 * the source menu, with the result count after it and Search before the
 * shell's actions. Search turns the header into the search field, which stays
 * open while the query holds text or search conditions; the source and count
 * move to the start of the toolbar row meanwhile, so a query can follow the
 * viewer to another source. The toolbar is one frameless row: the order and
 * the Quick mark filter as text, then Recently played, which steps aside for
 * the source while searching, and View as icons. The order's name truncates
 * before the source does and before the row overflows.
 */
export function MobileLibraryToolbar({
  source,
  searchQuery,
  onSearchChange,
  onAddClause,
  addClauseOpen,
  resultCount,
  resultControls,
  recentlyPlayed,
  viewMenu,
}: {
  source: LibrarySourceProps;
  searchQuery: string;
  onSearchChange: (value: string) => void;
  onAddClause: (anchor: HTMLElement) => void;
  addClauseOpen: boolean;
  resultCount: number | null;
  /** The order and, where the view offers it, the Quick mark filter. */
  resultControls: ReactNode;
  recentlyPlayed: ReactNode;
  viewMenu: ReactNode;
}) {
  const { t } = useTranslation();
  const atTop = usePageAtTop();
  const search = usePhoneHeaderSearch(searchQuery, onSearchChange);
  const count = <PhoneHeaderCount value={resultCount} describe={(value) => t("library.resultCount", { value })} />;

  return (
    <div
      className="mb-1 flex min-h-10 min-w-0 items-center justify-between gap-1 first:-mt-[var(--page-padding-y)]"
      data-toast-avoid
    >
      <PageHeaderTitle replacesTitle fillsHeader={search.open} flush={atTop}>
        {search.open ? (
          <PhoneHeaderSearchField
            search={search}
            query={searchQuery}
            placeholder={t("library.mobileSearchPlaceholder")}
            label={t("library.searchLibrary")}
            onQueryChange={onSearchChange}
            trailing={
              <button
                type="button"
                className={cn(
                  phoneHeaderSearchFieldButtonClassName,
                  addClauseOpen && "bg-primary/10 text-primary hover:text-primary",
                )}
                onClick={(event) => onAddClause(event.currentTarget)}
                aria-label={t("library.addSearchCondition")}
                aria-haspopup="dialog"
                aria-expanded={addClauseOpen}
              >
                <Plus className="h-4 w-4" />
              </button>
            }
          />
        ) : (
          <>
            <LibrarySourceMenu {...source} placement="header" />
            {/* The source name truncates before the count does. */}
            {count}
          </>
        )}
      </PageHeaderTitle>
      <PhoneHeaderSearchButton search={search} />
      {/* The first control's text and the last one's icon line up with the results' edges. */}
      <div className="-ml-2 flex min-w-0 flex-1 items-center gap-1">
        {search.open && (
          <>
            <LibrarySourceMenu {...source} placement="toolbar" />
            {count}
            <PhoneToolbarDivider className="ml-1.5" />
          </>
        )}
        {resultControls}
      </div>
      <div className="-mr-3 flex shrink-0 items-center">
        {!search.open && recentlyPlayed}
        {viewMenu}
      </div>
    </div>
  );
}
