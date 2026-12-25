import { ChevronLeft, ChevronRight, Search } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ActivityRunSummary } from "@/features/workflows/ActivityRunSummary";
import type { WorkflowRun } from "@/lib/api";
import { openMetadataIssues } from "@/lib/metadataMaintenance";
import { cn } from "@/lib/tailwindClassNames";

import { runFailureReason } from "../runFailure";

const searchDelayMs = 300;

/**
 * Whether a run that needs attention can be dismissed. Products reported
 * as not found may stay pending, as for a delisted work; candidates and
 * retryable metadata failures must be resolved first.
 */
export function canDismissRun(run: WorkflowRun) {
  return (
    (run.status === "failed" || run.status === "partial" || (run.pendingMetadata ?? 0) > 0) &&
    run.pendingCandidates === 0 &&
    !(run.pendingFailedMetadata ?? 0)
  );
}

/**
 * One run in a list: its summary, with why it failed, opens it. Its actions
 * sit beside the summary where the list is wide, and under it elsewhere.
 */
export function RunListItem({
  run,
  selected,
  onSelect,
  canSyncMetadata,
  explained = false,
  actions,
}: {
  run: WorkflowRun;
  selected: boolean;
  onSelect: (run: WorkflowRun) => void;
  canSyncMetadata: boolean;
  /** Says why the run waits, also when the reason of a failure is not known. */
  explained?: boolean;
  /** What else the list offers for the run, after its metadata issues. */
  actions?: ReactNode;
}) {
  const { t } = useTranslation();
  const pendingMetadata = run.pendingMetadata ?? 0;
  const opensIssues = pendingMetadata > 0 && canSyncMetadata;
  const waits = [
    explained && run.pendingCandidates > 0 && t("runFailure.review", { count: run.pendingCandidates }),
    pendingMetadata > 0 && t("workflowActivity.metadataCount", { count: pendingMetadata }),
  ].filter(Boolean);
  const reason = runFailureReason(run, t) || (explained && waits.length === 0 ? t("runFailure.seeDetails") : "");
  return (
    <li className={cn("@container/run relative", selected && "bg-primary/10")}>
      <div className="flex flex-col @xl/run:flex-row @xl/run:items-center">
        <button
          aria-current={selected ? "true" : undefined}
          className="min-w-0 flex-1 px-3 py-3 text-left transition-colors hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring active:bg-muted/70"
          onClick={() => onSelect(run)}
        >
          <ActivityRunSummary run={run} reason={[reason, ...waits].filter(Boolean).join(" · ")} />
        </button>
        {(opensIssues || actions) && (
          <div className="flex flex-wrap items-center gap-2 px-3 pb-3 pl-9 empty:hidden @xl/run:shrink-0 @xl/run:justify-end @xl/run:py-3 @xl/run:pl-0">
            {opensIssues && (
              <Button size="sm" variant="outline" onClick={() => openMetadataIssues(run.id)}>
                {t("metadataIssues.openIssues")}
              </Button>
            )}
            {actions}
          </div>
        )}
      </div>
    </li>
  );
}

/** A count beside a list's name, shown only when there is something in it. */
export function RunCount({ value, tone }: { value: number; tone: "info" | "warning" }) {
  if (value <= 0) return null;
  return (
    <span
      className={cn(
        "rounded-full px-1.5 text-2xs font-semibold tabular-nums leading-5",
        tone === "info" ? "bg-info-surface text-info-foreground" : "bg-warning-surface text-warning-foreground",
      )}
    >
      {value}
    </span>
  );
}

/** Search by workflow name, trigger reason, or the work, circle, or source a run acts on. */
export function RunSearch({ query, onQueryChange }: { query: string; onQueryChange: (query: string) => void }) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState(query);
  // An address change, such as Back, replaces what is typed.
  const [applied, setApplied] = useState(query);
  if (applied !== query) {
    setApplied(query);
    setDraft(query);
  }
  const submit = useRef(onQueryChange);
  submit.current = onQueryChange;
  useEffect(() => {
    if (draft.trim() === query) return;
    const timer = window.setTimeout(() => submit.current(draft), searchDelayMs);
    return () => window.clearTimeout(timer);
  }, [draft, query]);
  return (
    <div className="relative min-w-0 max-sm:flex-1">
      <Search
        className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
        aria-hidden
      />
      <Input
        type="search"
        fieldSize="sm"
        className="w-full pl-8 sm:w-48"
        aria-label={t("workflowActivity.search")}
        placeholder={t("workflowActivity.search")}
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
      />
    </div>
  );
}

export function Pager({ page, pages, onChange }: { page: number; pages: number; onChange: (page: number) => void }) {
  const { t } = useTranslation();
  return (
    <div className="flex items-center justify-between pt-1">
      <Button
        size="icon"
        variant="ghost"
        aria-label={t("workflowActivity.previous")}
        disabled={page === 1}
        onClick={() => onChange(page - 1)}
      >
        <ChevronLeft className="h-4 w-4" />
      </Button>
      <span className="text-xs tabular-nums text-muted-foreground">
        {page} / {pages}
      </span>
      <Button
        size="icon"
        variant="ghost"
        aria-label={t("workflowActivity.next")}
        disabled={page >= pages}
        onClick={() => onChange(page + 1)}
      >
        <ChevronRight className="h-4 w-4" />
      </Button>
    </div>
  );
}
