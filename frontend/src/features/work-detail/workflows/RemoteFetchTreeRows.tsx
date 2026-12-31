import { ChevronDown, ChevronRight, Folder } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Checkbox } from "@/components/ui/checkbox";
import { formatBytes } from "@/features/work-detail/media/mediaTreeModel";
import { cn } from "@/lib/tailwindClassNames";

/**
 * A folder of a Fetch selection tree. With `touch` its name opens it and every
 * target is 44px high; otherwise a small chevron before the checkbox does.
 */
export function FetchSelectionFolderRow({
  name,
  title,
  depth,
  open,
  empty,
  selected,
  total,
  disabled,
  touch,
  onToggleOpen,
  onToggle,
}: {
  name: string;
  title: string;
  depth: number;
  open: boolean;
  empty: boolean;
  selected: number;
  total: number;
  disabled: boolean;
  touch: boolean;
  onToggleOpen: () => void;
  onToggle: () => void;
}) {
  const { t } = useTranslation();
  const checkbox = (
    <Checkbox
      className={cn(touch && "touch-target")}
      checked={total > 0 && selected === total}
      indeterminate={selected > 0 && selected < total}
      disabled={disabled || total === 0}
      onCheckedChange={onToggle}
      aria-label={t("remoteFetch.select", { name })}
    />
  );
  const count = (
    <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
      {selected}/{total}
    </span>
  );
  if (touch) {
    return (
      <div className="flex min-h-11 items-center gap-1" style={{ paddingLeft: depth * 16 + 8 }}>
        {checkbox}
        <button
          type="button"
          className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-md px-2 text-left text-sm transition-colors active:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
          disabled={empty}
          aria-expanded={open}
          onClick={onToggleOpen}
        >
          <Folder className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span className="min-w-0 flex-1 truncate">{name}</span>
          {count}
          <ChevronDown
            className={cn(
              "h-4 w-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
              open && "rotate-180",
            )}
            aria-hidden="true"
          />
        </button>
      </div>
    );
  }
  return (
    <div
      className="flex min-h-8 items-center gap-2 rounded-md px-2 text-sm hover:bg-muted/70"
      style={{ paddingLeft: depth * 14 + 8 }}
    >
      <button
        type="button"
        className="rounded p-0.5 text-muted-foreground hover:bg-background"
        disabled={empty}
        onClick={onToggleOpen}
        title={open ? t("remoteFetch.collapse") : t("remoteFetch.expand")}
        aria-label={open ? t("remoteFetch.collapse") : t("remoteFetch.expand")}
      >
        {open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
      </button>
      {checkbox}
      <Folder className="h-4 w-4 text-muted-foreground" />
      <span className="min-w-0 flex-1 truncate" title={title}>
        {name}
      </span>
      {count}
    </div>
  );
}

/** A file of a Fetch selection tree; the whole row selects it. */
export function FetchSelectionFileRow({
  name,
  title,
  depth,
  icon,
  sizeBytes,
  mark,
  checked,
  disabled,
  touch,
  onCheckedChange,
}: {
  name: string;
  title: string;
  depth: number;
  icon: ReactNode;
  sizeBytes: number | null;
  /** What the plan says about the file, such as a conflict. */
  mark?: ReactNode;
  checked: boolean;
  disabled: boolean;
  touch: boolean;
  onCheckedChange: (checked: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <label
      className={cn(
        "flex cursor-pointer items-center rounded-md text-sm",
        touch ? "min-h-11 gap-2 pr-2 active:bg-muted" : "min-h-8 gap-2 px-2 hover:bg-muted/70",
      )}
      style={{ paddingLeft: touch ? depth * 16 + 8 : depth * 14 + 8 }}
    >
      {!touch && <span className="w-[18px] shrink-0" />}
      <Checkbox
        className={cn(touch && "mr-1")}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onCheckedChange}
        aria-label={t("remoteFetch.select", { name })}
      />
      {icon}
      <span className={cn("min-w-0 flex-1", touch ? "line-clamp-2 break-words py-1" : "truncate")} title={title}>
        {name}
      </span>
      {mark}
      <span className="w-16 shrink-0 text-right text-xs tabular-nums text-muted-foreground">
        {sizeBytes === null ? "" : formatBytes(sizeBytes)}
      </span>
    </label>
  );
}
