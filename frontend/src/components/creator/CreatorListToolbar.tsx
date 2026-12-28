import { Search, X } from "lucide-react";
import { useTranslation } from "react-i18next";

import { CollectionFilterChips } from "@/components/collection/CollectionFilterChips";
import type { CollectionFilterOption } from "@/components/collection/CollectionFilterPicker";
import { PageSizePicker } from "@/components/collection/PageSizePicker";
import { dismissKeyboardOnEnter } from "@/lib/keyboard";

export type CreatorListToolbarProps<FilterValue extends string> = {
  filtersLabel: string;
  query: string;
  placeholder: string;
  filter: FilterValue;
  filterOptions: readonly CollectionFilterOption<FilterValue>[];
  pageSize: number;
  pageSizeOptions: readonly number[];
  onQueryChange: (value: string) => void;
  onFilterChange: (value: FilterValue) => void;
  onPageSizeChange: (value: number) => void;
};

/** Search, view chips, and page size for a creator list, on one row from 1024px. */
export function CreatorListToolbar<FilterValue extends string>({
  filtersLabel,
  query,
  placeholder,
  filter,
  filterOptions,
  pageSize,
  pageSizeOptions,
  onQueryChange,
  onFilterChange,
  onPageSizeChange,
}: CreatorListToolbarProps<FilterValue>) {
  const { t } = useTranslation();

  return (
    <section className="flex flex-wrap items-center gap-x-3 gap-y-2.5" data-toast-avoid>
      <div className="search-field flex min-h-10 w-72 min-w-0 flex-none items-center gap-2 rounded-lg border bg-card px-3 text-sm xl:w-80">
        <Search className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <input
          className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground"
          value={query}
          onKeyDown={dismissKeyboardOnEnter}
          onChange={(event) => onQueryChange(event.target.value)}
          placeholder={placeholder}
          aria-label={placeholder}
        />
        {query.trim() && (
          <button
            type="button"
            className="rounded-sm text-muted-foreground hover:text-foreground"
            onClick={() => onQueryChange("")}
            aria-label={t("collection.clearSearch")}
            title={t("collection.clearSearch")}
          >
            <X className="h-4 w-4" />
          </button>
        )}
      </div>
      <CollectionFilterChips
        label={filtersLabel}
        value={filter}
        options={filterOptions}
        onChange={onFilterChange}
        className="min-w-0 flex-1"
      />
      <PageSizePicker value={pageSize} options={pageSizeOptions} onChange={onPageSizeChange} />
    </section>
  );
}
