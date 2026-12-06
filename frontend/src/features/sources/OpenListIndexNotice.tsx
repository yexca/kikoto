import { FolderSearch, FolderTree, Loader2 } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import type { OpenListIndexSummary } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import { openListIndexLeft, openListIndexPhase } from "./openListIndexModel";

/**
 * What a source tab says about an index that does not cover the whole
 * source yet, so a missing work is never read as absent from the source.
 * A complete index says nothing. `onOpenIndex` is given only to a viewer who
 * manages sources.
 */
export function OpenListIndexNotice({
  summary,
  onOpenIndex,
}: {
  summary: OpenListIndexSummary;
  onOpenIndex?: () => void;
}) {
  const { t } = useTranslation();
  if (summary.status === "complete") return null;
  const phase = openListIndexPhase(summary);
  const left = openListIndexLeft(summary, t);
  const text =
    phase === "running"
      ? t("openListIndex.notice.running")
      : phase === "none"
        ? t("openListIndex.notice.none")
        : t("openListIndex.notice.partial", { left });
  return (
    <div
      role="status"
      className={cn(
        "flex flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-md border px-3 py-2 text-sm",
        phase === "running"
          ? "border-info-border bg-info-surface text-info-foreground"
          : "border-warning-border bg-warning-surface text-warning-foreground",
      )}
    >
      <span className="flex min-w-0 items-center gap-2">
        {phase === "running" ? (
          <Loader2 className="h-4 w-4 shrink-0 animate-spin" aria-hidden="true" />
        ) : (
          <FolderSearch className="h-4 w-4 shrink-0" aria-hidden="true" />
        )}
        <span className="min-w-0">{text}</span>
      </span>
      {onOpenIndex && <OpenIndexButton onOpenIndex={onOpenIndex} />}
    </div>
  );
}

/** A source tab with nothing indexed yet: an empty state rather than a failure. */
export function OpenListIndexEmptyState({
  summary,
  onOpenIndex,
}: {
  summary: OpenListIndexSummary;
  onOpenIndex?: () => void;
}) {
  const { t } = useTranslation();
  const running = summary.running;
  return (
    <Card>
      <CardContent className="flex flex-col items-center gap-3 px-5 py-8 text-center">
        <span className="grid h-10 w-10 place-items-center rounded-full bg-muted text-muted-foreground">
          {running ? <Loader2 className="h-5 w-5 animate-spin" /> : <FolderTree className="h-5 w-5" />}
        </span>
        <p className="max-w-sm text-sm text-muted-foreground">
          {running ? t("openListIndex.notice.running") : t("openListIndex.notice.none")}
        </p>
        {onOpenIndex && <OpenIndexButton onOpenIndex={onOpenIndex} />}
      </CardContent>
    </Card>
  );
}

function OpenIndexButton({ onOpenIndex }: { onOpenIndex: () => void }) {
  const { t } = useTranslation();
  return (
    <Button variant="outline" size="sm" className="shrink-0" onClick={onOpenIndex}>
      <FolderTree className="h-4 w-4" />
      {t("openListIndex.open")}
    </Button>
  );
}
