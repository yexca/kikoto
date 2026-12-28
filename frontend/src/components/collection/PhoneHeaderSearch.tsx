import { Search, X } from "lucide-react";
import { useEffect, useRef, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { useCollapsibleSearch } from "@/components/collection/CollapsibleSearch";
import { PageHeaderActions } from "@/components/pageHeader";
import { Button } from "@/components/ui/button";
import { numberFormat } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { dismissKeyboardOnEnter } from "@/lib/keyboard";
import { cn } from "@/lib/tailwindClassNames";

/**
 * A browse page's search on a phone: a button before the shell's header
 * actions that turns the header into the search field. The page renders the
 * field in its PageHeaderTitle, with `fillsHeader`, while the search is open.
 */
export function usePhoneHeaderSearch(query: string, onQueryChange: (value: string) => void) {
  const { open, toggle, fieldRef } = useCollapsibleSearch(query, onQueryChange);
  const buttonRef = useRef<HTMLButtonElement | null>(null);
  const restoreFocus = useRef(false);

  // Cancel leaves with the field, so focus returns to the button that opened it.
  useEffect(() => {
    if (open || !restoreFocus.current) return;
    restoreFocus.current = false;
    buttonRef.current?.focus();
  }, [open]);

  const cancel = () => {
    restoreFocus.current = true;
    toggle();
  };

  return { open, start: toggle, cancel, fieldRef, buttonRef };
}

type PhoneHeaderSearch = ReturnType<typeof usePhoneHeaderSearch>;

/** Opens the search from the phone header; it leaves while the field holds the header. */
export function PhoneHeaderSearchButton({ search }: { search: PhoneHeaderSearch }) {
  const { t } = useTranslation();
  if (search.open) return null;
  return (
    <PageHeaderActions>
      <Button
        ref={search.buttonRef}
        type="button"
        variant="quiet"
        size="icon"
        className="h-11 w-11 rounded-full"
        aria-label={t("collection.search")}
        title={t("collection.search")}
        onClick={search.start}
      >
        <Search className="h-4 w-4" aria-hidden="true" />
      </Button>
    </PageHeaderActions>
  );
}

/** A button inside the phone header's search field. */
export const phoneHeaderSearchFieldButtonClassName =
  "touch-target grid h-7 w-7 shrink-0 place-items-center rounded-[var(--badge-radius)] text-muted-foreground hover:text-foreground";

/** The search field that takes the phone header, ended by Cancel, which clears and closes it. */
export function PhoneHeaderSearchField({
  search,
  query,
  placeholder,
  label = placeholder,
  trailing,
  onQueryChange,
}: {
  search: PhoneHeaderSearch;
  query: string;
  placeholder: string;
  label?: string;
  /** Further actions inside the field, after the one that clears it. */
  trailing?: ReactNode;
  onQueryChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <div
        ref={search.fieldRef}
        className="search-field flex h-9 min-w-0 flex-1 items-center gap-1.5 rounded-[var(--control-radius)] border bg-card pl-2.5 pr-1"
      >
        <Search className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <input
          className="min-w-0 flex-1 text-ellipsis bg-transparent text-base outline-none placeholder:text-muted-foreground"
          type="search"
          enterKeyHint="search"
          value={query}
          onKeyDown={dismissKeyboardOnEnter}
          onChange={(event) => onQueryChange(event.target.value)}
          placeholder={placeholder}
          aria-label={label}
        />
        {query.trim() && (
          <button
            type="button"
            className={phoneHeaderSearchFieldButtonClassName}
            onClick={() => onQueryChange("")}
            aria-label={t("collection.clearSearch")}
          >
            <X className="h-4 w-4" />
          </button>
        )}
        {trailing}
      </div>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="-mr-2 h-11 shrink-0 px-2 text-sm text-primary hover:text-primary"
        onClick={search.cancel}
      >
        {t("common.cancel")}
      </Button>
    </>
  );
}

/** A bare result count beside a phone page title; assistive tech reads the full phrase. */
export function PhoneHeaderCount({
  value,
  describe,
}: {
  value: number | null;
  describe: (formattedValue: string) => string;
}) {
  const { resolvedLocale } = useLocale();
  if (value === null) return null;
  const count = numberFormat(resolvedLocale).format(value);
  return (
    // The paragraph is positioned so the screen-reader text cannot escape its clipping.
    <p className="relative shrink-0 text-sm tabular-nums text-muted-foreground">
      <span aria-hidden="true">{count}</span>
      <span className="sr-only">{describe(count)}</span>
    </p>
  );
}

/** Sets what the header names apart from the toolbar controls it moves in front of during a search. */
export function PhoneToolbarDivider({ className }: { className?: string }) {
  return <span aria-hidden="true" className={cn("h-4 w-px shrink-0 bg-border", className)} />;
}
