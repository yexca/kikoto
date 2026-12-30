import { Bookmark, Check, Loader2, Plus, X } from "lucide-react";
import { useCallback, useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Badge } from "@/components/ui/badge";
import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { MobileSheet, MobileSheetBody, MobileSheetHeader } from "@/components/ui/mobile-sheet";
import { useTokenDraftHandlers } from "@/components/ui/token-input";
import {
  addUserTags,
  buildUserTagEditorOptions,
  maxUserTagNameLength,
  normalizeUserTagName,
  toggleUserTag,
  userTagKey,
  type UserTagEditorOption,
} from "@/components/userTagEditorModel";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";
import { api, type UserTagScope, type UserTagSuggestion } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { isImeKey } from "@/lib/keyboard";
import { cn } from "@/lib/tailwindClassNames";
import { USER_TAGS_CHANGED_EVENT, type UserTagsChangedDetail } from "@/lib/userTagEvents";

export type UserTag = {
  id: number;
  name: string;
  color?: string;
};

type UserTagRowProps = {
  tags: UserTag[];
  scope: UserTagScope;
  /** Receives the complete tag set. Callers report their own failures. */
  onSave: (tags: string[]) => Promise<void> | void;
  className?: string;
  compact?: boolean;
  /** "chip" renders rounded personal-tag chips that sit inline after other chips. */
  variant?: "badge" | "chip";
  /** Accessible name for the tag list; defaults to the generic tag title. */
  listLabel?: string;
  /** Makes each tag a button that opens a search for that tag. */
  onTagOpen?: (name: string) => void;
  /** Content placed after the tags, before the editor trigger. */
  after?: ReactNode;
  /** Shown in place of the tags while none are selected. */
  placeholder?: ReactNode;
  /** Classes for the editor trigger's wrapper, e.g. to pin it to the end of a scrolling row. */
  triggerClassName?: string;
};

/** What a surrounding row may add to the tags without owning their editor state. */
export type UserTagRowLayout = Pick<UserTagRowProps, "after" | "placeholder" | "triggerClassName">;

// Last loaded vocabulary per scope, so a reopened editor lists suggestions
// immediately while it refreshes. Tag management invalidates a changed scope.
const suggestionCache = new Map<UserTagScope, UserTagSuggestion[]>();
if (typeof window !== "undefined") {
  window.addEventListener(USER_TAGS_CHANGED_EVENT, (event) => {
    const scope = (event as CustomEvent<UserTagsChangedDetail>).detail?.scope;
    if (scope) suggestionCache.delete(scope);
  });
}

export function UserTagRow({
  tags,
  scope,
  onSave,
  className = "",
  compact = false,
  variant = "badge",
  listLabel,
  onTagOpen,
  after,
  placeholder,
  triggerClassName,
}: UserTagRowProps) {
  const { t } = useTranslation();
  const mobile = useMobileNavigationLayout();
  const anchorRef = useRef<HTMLSpanElement | null>(null);
  const [open, setOpen] = useState(false);
  const [session, setSession] = useState(0);
  // Each toggle applies at once. Saves run one at a time and coalesce to the
  // latest set, so fast toggles cannot land out of order. The optimistic set
  // clears once the queue drains and the caller's tags take over again, which
  // also reverts a failed save.
  const [optimistic, setOptimistic] = useState<string[] | null>(null);
  const optimisticRef = useRef<string[] | null>(null);
  const pendingRef = useRef<string[] | null>(null);
  const savingRef = useRef(false);
  const onSaveRef = useRef(onSave);
  useEffect(() => {
    onSaveRef.current = onSave;
  }, [onSave]);

  const savedNames = useMemo(() => tags.map((tag) => tag.name), [tags]);
  const selected = optimistic ?? savedNames;

  const flush = useCallback(async () => {
    if (savingRef.current) return;
    savingRef.current = true;
    try {
      while (pendingRef.current) {
        const next = pendingRef.current;
        pendingRef.current = null;
        try {
          await onSaveRef.current(next);
        } catch {
          // The caller already reported the failure; the next queued set still applies.
        }
      }
    } finally {
      savingRef.current = false;
      optimisticRef.current = null;
      setOptimistic(null);
    }
  }, []);

  const apply = (next: string[]) => {
    optimisticRef.current = next;
    setOptimistic(next);
    pendingRef.current = next;
    void flush();
  };

  // An edit builds on the newest queued set, else on the set this render shows.
  // Between a save settling and the next render that is still the optimistic
  // set, while `savedNames` predates the save and would drop its tags.
  const currentNames = () => optimisticRef.current ?? selected;

  const toggle = (name: string) => apply(toggleUserTag(currentNames(), name));

  const add = (names: string[]) => {
    const current = currentNames();
    const next = addUserTags(current, names);
    if (next !== current) apply(next);
  };

  const openEditor = () => {
    setSession((current) => current + 1);
    setOpen(true);
  };

  const title = t("tags.edit");
  const editor = (
    <UserTagEditor
      key={session}
      scope={scope}
      selected={selected}
      saving={optimistic !== null}
      onToggle={toggle}
      onAdd={add}
    />
  );

  const visibleTags = compact ? selected.slice(0, 4) : selected;
  const hiddenCount = selected.length - visibleTags.length;

  return (
    <div className={`flex min-w-0 flex-wrap items-center gap-1 ${className}`}>
      {selected.length > 0 && (
        <ul className="contents" aria-label={listLabel ?? t("tags.title")}>
          {visibleTags.map((name) => {
            const tag =
              variant === "chip" ? (
                <span
                  className={cn(
                    "inline-flex h-[26px] max-w-40 items-center gap-1 rounded-full border border-primary/40 bg-primary/10 px-2.5 text-xs font-medium text-primary",
                    onTagOpen && "transition-colors group-hover:border-primary group-hover:bg-primary/15",
                  )}
                  title={name}
                >
                  <Bookmark className="h-3 w-3 shrink-0 fill-current" aria-hidden="true" />
                  <span className="truncate">{name}</span>
                </span>
              ) : (
                <Badge
                  variant="outline"
                  className={cn(
                    "max-w-32 truncate",
                    onTagOpen && "group-hover:border-primary group-hover:text-primary",
                  )}
                  title={name}
                >
                  {name}
                </Badge>
              );
            return (
              <li key={name.toLowerCase()} className="contents">
                {onTagOpen ? (
                  <button
                    type="button"
                    className="group min-w-0 rounded-full"
                    onClick={(event) => {
                      event.stopPropagation();
                      onTagOpen(name);
                    }}
                  >
                    {tag}
                  </button>
                ) : (
                  tag
                )}
              </li>
            );
          })}
          {hiddenCount > 0 && (
            <li className="contents">
              <Badge variant="secondary">+{hiddenCount}</Badge>
            </li>
          )}
        </ul>
      )}
      {selected.length === 0 && placeholder}
      {after}
      <span ref={anchorRef} className={cn("inline-flex", triggerClassName)}>
        <Button
          type="button"
          variant={selected.length > 0 && variant !== "chip" ? "ghost" : "outline"}
          size="icon"
          className={cn(
            variant === "chip" ? "h-[26px] w-[26px] rounded-full" : "h-7 w-7",
            selected.length > 0 && variant !== "chip" ? "text-muted-foreground" : "border-dashed text-muted-foreground",
            variant === "chip" && "border hover:border-primary hover:text-primary",
          )}
          aria-label={selected.length > 0 ? title : t("tags.add")}
          title={selected.length > 0 ? title : t("tags.add")}
          aria-haspopup="dialog"
          aria-expanded={open}
          onClick={(event) => {
            event.stopPropagation();
            if (open) setOpen(false);
            else openEditor();
          }}
        >
          <Plus className="h-3.5 w-3.5" />
        </Button>
      </span>
      {mobile ? (
        <MobileSheet open={open} onOpenChange={setOpen} ariaLabel={title}>
          <MobileSheetHeader>
            <h2 className="text-base font-semibold">{title}</h2>
            <Button variant="ghost" size="icon" aria-label={t("common.close")} onClick={() => setOpen(false)}>
              <X className="h-4 w-4" />
            </Button>
          </MobileSheetHeader>
          <MobileSheetBody className="p-0">{editor}</MobileSheetBody>
        </MobileSheet>
      ) : (
        <AnchoredPopover
          open={open}
          anchorRef={anchorRef}
          ariaLabel={title}
          align="start"
          onOpenChange={setOpen}
          className="w-72 overflow-hidden p-0"
        >
          {editor}
        </AnchoredPopover>
      )}
    </div>
  );
}

function UserTagEditor({
  scope,
  selected,
  saving,
  onToggle,
  onAdd,
}: {
  scope: UserTagScope;
  selected: string[];
  saving: boolean;
  onToggle: (name: string) => void;
  /** Adds a comma-separated list at once; names already selected stay selected. */
  onAdd: (names: string[]) => void;
}) {
  const { t } = useTranslation();
  const listId = useId();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(-1);
  // Tags the entity had on open, then tags created here, keep their rows in place.
  const [pinned, setPinned] = useState(() => selected);
  const [suggestions, setSuggestions] = useState<UserTagSuggestion[] | null>(() => suggestionCache.get(scope) ?? null);
  const [suggestionsError, setSuggestionsError] = useState<unknown>(null);

  // The popover stays invisible until it is positioned, which defeats autoFocus.
  useEffect(() => {
    const timer = window.setTimeout(() => inputRef.current?.focus({ preventScroll: true }));
    return () => window.clearTimeout(timer);
  }, []);

  useEffect(
    () =>
      startLoad((signal) => api.listUserTags(scope, signal), {
        onSuccess: (result) => {
          suggestionCache.set(scope, result.tags);
          setSuggestions(result.tags);
        },
        onError: setSuggestionsError,
      }),
    [scope],
  );

  const options = useMemo(
    () => buildUserTagEditorOptions({ query, selected, pinned, suggestions: suggestions ?? [] }),
    [pinned, query, selected, suggestions],
  );
  const active = activeIndex >= 0 && activeIndex < options.length ? activeIndex : -1;

  const updateQuery = (value: string) => {
    setQuery(value);
    setActiveIndex(value.trim() ? 0 : -1);
  };

  const choose = (option: UserTagEditorOption) => {
    if (option.kind === "create") setPinned((current) => [...current, option.name]);
    onToggle(option.name);
    if (query) updateQuery("");
    inputRef.current?.focus();
  };

  // A typed or pasted list reuses an existing tag's spelling, and pins the new ones like a create row.
  const addNames = (names: string[]) => {
    const known = new Map(
      [...selected, ...pinned, ...(suggestions ?? []).map((tag) => tag.name)].map((name) => [userTagKey(name), name]),
    );
    const resolved = names.map(normalizeUserTagName).map((name) => known.get(userTagKey(name)) ?? name);
    const created = resolved.filter((name) => !known.has(userTagKey(name)));
    if (created.length > 0) setPinned((current) => addUserTags(current, created));
    onAdd(resolved);
  };
  const draftHandlers = useTokenDraftHandlers({ onCommit: addNames, onDraftChange: updateQuery });

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    // Enter confirms an IME candidate before it ever means "choose this tag".
    if (isImeKey(event)) return;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      if (options.length === 0) return;
      const step = event.key === "ArrowDown" ? 1 : -1;
      setActiveIndex(
        active < 0 ? (step > 0 ? 0 : options.length - 1) : (active + step + options.length) % options.length,
      );
      return;
    }
    if (event.key === "Enter") {
      event.preventDefault();
      if (active >= 0) choose(options[active]);
    }
  };

  const optionId = (index: number) => `${listId}-option-${index}`;
  const loading = suggestions === null && suggestionsError === null;

  return (
    <div className="flex min-h-0 flex-col" onClick={(event) => event.stopPropagation()}>
      <div className="relative border-b p-2">
        <Input
          ref={inputRef}
          fieldSize="sm"
          className="w-full pr-8"
          value={query}
          maxLength={maxUserTagNameLength}
          placeholder={t("tags.searchPlaceholder")}
          aria-label={t("tags.searchPlaceholder")}
          role="combobox"
          aria-expanded="true"
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={active >= 0 ? optionId(active) : undefined}
          {...draftHandlers}
          onKeyDown={handleKeyDown}
        />
        {saving && (
          <Loader2
            className="absolute right-4 top-1/2 h-3.5 w-3.5 -translate-y-1/2 animate-spin text-muted-foreground"
            aria-hidden="true"
          />
        )}
      </div>
      <div
        id={listId}
        role="listbox"
        aria-multiselectable="true"
        aria-label={t("tags.title")}
        className="app-scrollbar max-h-72 overflow-y-auto p-1"
      >
        {options.map((option, index) => {
          const isSelected = option.kind === "tag" && option.selected;
          return (
            <div
              key={option.kind === "create" ? "create" : option.name.toLowerCase()}
              id={optionId(index)}
              role="option"
              aria-selected={isSelected}
              className={cn(
                "flex min-h-9 cursor-pointer select-none items-center gap-2 rounded-md px-2 text-sm",
                index === active && "bg-muted",
              )}
              // Keep focus in the input so typing can continue after a click.
              onMouseDown={(event) => event.preventDefault()}
              onMouseMove={() => {
                if (index !== active) setActiveIndex(index);
              }}
              onClick={() => choose(option)}
            >
              {option.kind === "create" ? (
                <>
                  <Plus className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                  <span className="min-w-0 flex-1 truncate">{t("tags.create", { name: option.name })}</span>
                </>
              ) : (
                <>
                  <span
                    className={cn(
                      "grid h-4 w-4 shrink-0 place-items-center rounded-[4px] border",
                      isSelected ? "border-primary bg-primary text-primary-foreground" : "border-input",
                    )}
                    aria-hidden="true"
                  >
                    {isSelected && <Check className="h-3 w-3" strokeWidth={3} />}
                  </span>
                  <span className="min-w-0 flex-1 truncate" title={option.name}>
                    {option.name}
                  </span>
                  {option.usageCount ? (
                    <span className="shrink-0 text-2xs tabular-nums text-muted-foreground" aria-hidden="true">
                      {option.usageCount}
                    </span>
                  ) : null}
                </>
              )}
            </div>
          );
        })}
        {options.length === 0 &&
          (loading ? (
            <div className="grid place-items-center py-4 text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            </div>
          ) : (
            <p className="px-2 py-4 text-center text-xs text-muted-foreground">{t("tags.empty")}</p>
          ))}
      </div>
      {suggestionsError !== null && (
        <div className="border-t p-2">
          <FailureNotice size="line" title={t("tags.suggestionsFailed")} error={suggestionsError} />
        </div>
      )}
    </div>
  );
}
