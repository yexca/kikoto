import { AlertTriangle, CheckCircle2 } from "lucide-react";
import { useState, type Ref } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/input";
import { conflictResolutions } from "@/features/work-detail/folder-edit/folderEditModel";
import {
  remoteFetchConflictItems,
  remoteFetchItemDecision,
} from "@/features/work-detail/workflows/remoteFetchWorkspaceModel";
import type {
  RemoteFetchFileDecision,
  RemoteFetchResolution,
  RemoteWorkSavePlan,
  RemoteWorkSavePlanItem,
} from "@/lib/api";
import { targetConflictText } from "@/lib/remoteFetchPlan";
import { cn } from "@/lib/tailwindClassNames";

/** How many conflicts show before the rest wait behind a button, so the file list stays in reach. */
const SHOWN_CONFLICTS = 3;

const resolutionLabels: Record<Exclude<RemoteFetchResolution, "auto">, string> = {
  keep_local: "remoteFetch.keepLocal",
  replace: "remoteFetch.replaceSelected",
  keep_both: "remoteFetch.keepBoth",
  rename: "remoteFetch.renameIncoming",
  exclude: "remoteFetch.exclude",
};

/** The files that cannot take their place in the folder, each with the ways to settle it. */
export function RemoteFetchConflictReview({
  plan,
  planCurrent,
  decisions,
  disabled,
  ref,
  onDecisionChange,
}: {
  plan: RemoteWorkSavePlan | null;
  planCurrent: boolean;
  decisions: Record<string, RemoteFetchFileDecision>;
  disabled: boolean;
  ref?: Ref<HTMLElement>;
  onDecisionChange: (decision: RemoteFetchFileDecision) => void;
}) {
  const { t } = useTranslation();
  const [showAll, setShowAll] = useState(false);
  const conflicts = remoteFetchConflictItems(plan, decisions, planCurrent);
  if (conflicts.length === 0) return null;
  const open = conflicts.filter((conflict) => conflict.open).length;
  const title = open > 0 ? t("remoteFetch.conflictsOpen", { count: open }) : t("remoteFetch.conflictsSettled");
  const shown = showAll ? conflicts : conflicts.slice(0, SHOWN_CONFLICTS);
  return (
    <section
      ref={ref}
      tabIndex={-1}
      aria-label={title}
      className={cn("rounded-lg border focus:outline-none", open > 0 && "border-error-border bg-error-surface/40")}
    >
      <p
        className={cn("flex items-center gap-2 px-3 py-2.5 text-sm font-semibold", open > 0 && "text-error-foreground")}
      >
        {open > 0 ? (
          <AlertTriangle className="h-4 w-4 shrink-0 text-error" aria-hidden="true" />
        ) : (
          <CheckCircle2 className="h-4 w-4 shrink-0 text-success" aria-hidden="true" />
        )}
        {title}
      </p>
      <ul>
        {shown.map(({ item }) => (
          <ConflictItem
            key={item.itemKey}
            item={item}
            decision={remoteFetchItemDecision(decisions, item)}
            disabled={disabled}
            onDecisionChange={onDecisionChange}
          />
        ))}
      </ul>
      {shown.length < conflicts.length && (
        <Button variant="ghost" className="h-11 w-full" onClick={() => setShowAll(true)}>
          {t("remoteFetch.showAllConflicts", { count: conflicts.length })}
        </Button>
      )}
    </section>
  );
}

function ConflictItem({
  item,
  decision,
  disabled,
  onDecisionChange,
}: {
  item: RemoteWorkSavePlanItem;
  decision: RemoteFetchFileDecision;
  disabled: boolean;
  onDecisionChange: (decision: RemoteFetchFileDecision) => void;
}) {
  const { t } = useTranslation();
  const reason = targetConflictText(item);
  const resolutions = [...conflictResolutions(item), "exclude" as const].filter((value) => value !== "auto");
  return (
    <li className="space-y-2 border-t px-3 py-2.5">
      <div>
        <p className="break-words text-sm">{item.path}</p>
        {reason && <p className="mt-0.5 text-xs text-muted-foreground">{reason}</p>}
      </div>
      <div
        role="radiogroup"
        aria-label={`${t("remoteFetch.conflictAction")}: ${item.path}`}
        className="flex flex-wrap gap-2"
      >
        {resolutions.map((resolution) => (
          <label
            key={resolution}
            className={cn(
              "relative inline-flex h-9 cursor-pointer items-center rounded-full border px-3 text-xs transition-colors focus-within:ring-2 focus-within:ring-ring",
              decision.resolution === resolution ? "border-primary bg-primary/10 font-medium" : "bg-background",
              disabled && "cursor-default opacity-60",
            )}
          >
            <input
              type="radio"
              name={`fetch-conflict-${item.itemKey}`}
              className="absolute inset-x-0 -inset-y-1 cursor-pointer appearance-none opacity-0 disabled:cursor-default"
              checked={decision.resolution === resolution}
              disabled={disabled}
              onChange={() => onDecisionChange({ ...decision, resolution })}
            />
            {t(resolutionLabels[resolution])}
          </label>
        ))}
      </div>
      {decision.resolution === "rename" && (
        // A path is longer than a phone is wide, and the name to change stands at its end.
        <Textarea
          rows={2}
          className="min-h-0 w-full resize-none break-all"
          aria-label={t("remoteFetch.targetPath")}
          value={decision.targetPath}
          disabled={disabled}
          onChange={(event) => onDecisionChange({ ...decision, targetPath: event.target.value.replace(/\n/g, "") })}
        />
      )}
    </li>
  );
}
