import { useId, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import type { WorkflowRun } from "@/lib/api";

import { RunCount, RunListItem } from "./RunListParts";

/** How many entries Running and Next show before Show all. */
export const nowSectionLimit = 5;

/** One list of the page under a plain heading and a hairline, with its count beside the name it is known by. */
export function NowSection({
  title,
  count,
  tone,
  actions,
  children,
}: {
  title: string;
  count?: number;
  tone?: "info" | "warning";
  actions?: ReactNode;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="min-w-0">
      <div className="flex min-h-9 items-center justify-between gap-3 border-b pb-1.5">
        <h3 className="flex items-center gap-2 text-sm font-semibold">
          <span id={id}>{title}</span>
          {count !== undefined && tone && <RunCount value={count} tone={tone} />}
        </h3>
        {actions}
      </div>
      {children}
    </section>
  );
}

/** Show all or Show less under a section that holds more than it shows. */
export function ShowAllButton({
  expanded,
  total,
  onToggle,
}: {
  expanded: boolean;
  total: number;
  onToggle: (expanded: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <Button size="sm" variant="ghost" className="mt-1 text-muted-foreground" onClick={() => onToggle(!expanded)}>
      {expanded ? t("workflowPage.showLess") : t("workflowPage.showAll", { count: total })}
    </Button>
  );
}

/** Queued and running runs of every workflow, newest first. Nothing shows while none is active. */
export function RunningRuns({
  runs,
  total,
  selectedRunId,
  canSyncMetadata,
  onSelectRun,
}: {
  runs: WorkflowRun[];
  total: number;
  selectedRunId: number | null;
  canSyncMetadata: boolean;
  onSelectRun: (run: WorkflowRun) => void;
}) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  if (runs.length === 0) return null;
  const shown = expanded ? runs : runs.slice(0, nowSectionLimit);
  return (
    <NowSection title={t("workflowActivity.views.running")} count={total} tone="info">
      <ol className="divide-y">
        {shown.map((run) => (
          <RunListItem
            key={run.id}
            run={run}
            selected={run.id === selectedRunId}
            onSelect={onSelectRun}
            canSyncMetadata={canSyncMetadata}
          />
        ))}
      </ol>
      {nowSectionLimit < runs.length && <ShowAllButton expanded={expanded} total={total} onToggle={setExpanded} />}
    </NowSection>
  );
}
