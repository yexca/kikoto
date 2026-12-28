import { CollectionFilterChips } from "@/components/collection/CollectionFilterChips";
import { PageSizePicker } from "@/components/collection/PageSizePicker";
import {
  PhoneHeaderCount,
  PhoneHeaderSearchButton,
  PhoneHeaderSearchField,
  PhoneToolbarDivider,
  usePhoneHeaderSearch,
} from "@/components/collection/PhoneHeaderSearch";
import type { CreatorListToolbarProps } from "@/components/creator/CreatorListToolbar";
import { PageHeaderTitle } from "@/components/pageHeader";
import { usePageAtTop } from "@/hooks/usePageAtTop";

/**
 * The phone controls of a creator list. The app header follows the page name
 * with how many creators the view lists, then Search before the shell's
 * actions. Search turns the header into the search field; the page name and
 * count move to the start of the toolbar row meanwhile. The toolbar is one
 * frameless row: the view chips, which scroll sideways, and page size.
 */
export function PhoneCreatorListToolbar<FilterValue extends string>({
  label,
  filtersLabel,
  resultCount,
  query,
  placeholder,
  filter,
  filterOptions,
  pageSize,
  pageSizeOptions,
  onQueryChange,
  onFilterChange,
  onPageSizeChange,
}: CreatorListToolbarProps<FilterValue> & {
  label: string;
  /** Null until the first load answers. */
  resultCount: number | null;
}) {
  const atTop = usePageAtTop();
  const search = usePhoneHeaderSearch(query, onQueryChange);
  const count = <PhoneHeaderCount value={resultCount} describe={(value) => `${value} ${label}`} />;

  return (
    <div className="mb-1 flex min-h-10 min-w-0 items-center gap-1" data-toast-avoid>
      <PageHeaderTitle replacesTitle={search.open} fillsHeader={search.open} flush={atTop}>
        {search.open ? (
          <PhoneHeaderSearchField
            search={search}
            query={query}
            placeholder={placeholder}
            onQueryChange={onQueryChange}
          />
        ) : (
          count
        )}
      </PageHeaderTitle>
      <PhoneHeaderSearchButton search={search} />
      {search.open && (
        <div className="flex shrink-0 items-center gap-1.5 text-sm font-medium">
          {/* The count's phrase names the page to assistive tech. */}
          <span aria-hidden="true">{label}</span>
          {count}
          <PhoneToolbarDivider className="ml-1" />
        </div>
      )}
      <CollectionFilterChips
        quiet
        label={filtersLabel}
        value={filter}
        options={filterOptions}
        onChange={onFilterChange}
        className={search.open ? "min-w-0 flex-1" : "-ml-4 min-w-0 flex-1 pl-4"}
      />
      {/* The icon lines up with the results' edge. */}
      <div className="-mr-3 shrink-0">
        <PageSizePicker quiet value={pageSize} options={pageSizeOptions} onChange={onPageSizeChange} />
      </div>
    </div>
  );
}
