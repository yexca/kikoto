import { FolderSearch, Loader2, Square } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { toastFromError, useToast } from "@/components/ui/toast";
import { formatDateTime, formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type FileSource, type OpenListIndexState, type OpenListIndexSummary } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import {
  openListIndexActive,
  openListIndexCanContinue,
  openListIndexLeft,
  openListIndexContinueLabel,
  openListIndexPhase,
  openListIndexStopReason,
  openListIndexSummaryOf,
} from "./openListIndexModel";
import { OpenListCardsSection, openListCardFillControls } from "./OpenListCards";
import { useOpenListIndexPoll } from "./useOpenListIndexPoll";

/**
 * An OpenList source's index on its card: how many works it holds and
 * whether every folder is listed, with the one run control the state calls
 * for, and below it the source's work cards. A run or card fill in progress
 * is read again until it ends, so the card follows it, unless `panelOpen`:
 * the open panel reads the same state and reports it.
 */
export function OpenListIndexStatus({
  source,
  readOnly,
  panelOpen = false,
  onSourceChanged,
}: {
  source: FileSource & { openListIndex: OpenListIndexSummary };
  readOnly: boolean;
  /** This source's index panel is open and follows its run. */
  panelOpen?: boolean;
  onSourceChanged: (source: FileSource) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const [requesting, setRequesting] = useState(false);
  const summary = source.openListIndex;
  const applyState = (state: OpenListIndexState) =>
    onSourceChanged({ ...source, openListIndex: openListIndexSummaryOf(state) });
  useOpenListIndexPoll(source.id, openListIndexActive(summary) && !panelOpen, applyState);

  const run = async (action: "continue" | "stop") => {
    setRequesting(true);
    try {
      applyState(
        action === "stop"
          ? await api.stopOpenListIndexRun(source.id)
          : await api.startOpenListIndexRun(source.id, { action: "continue" }),
      );
    } catch (error) {
      toast.notify(toastFromError(error, t("openListIndex.runFailed")));
    } finally {
      setRequesting(false);
    }
  };

  const canContinue = openListIndexCanContinue(summary);
  return (
    <div className="grid min-w-0 gap-1.5">
      <div className="flex min-w-0 items-center justify-between gap-2 pl-5 text-xs">
        <OpenListIndexSummaryLine summary={summary} className="min-w-0" />
        {summary.running ? (
          <Button
            variant="ghost"
            size="sm"
            className="h-7 shrink-0 px-2 text-xs"
            disabled={readOnly || requesting}
            onClick={() => void run("stop")}
          >
            {requesting ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Square className="h-3.5 w-3.5" />}
            {t("openListIndex.stop")}
          </Button>
        ) : (
          canContinue && (
            <Button
              variant="ghost"
              size="sm"
              className="h-7 shrink-0 px-2 text-xs"
              disabled={readOnly || requesting || !source.enabled}
              onClick={() => void run("continue")}
            >
              {requesting ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FolderSearch className="h-3.5 w-3.5" />}
              {t(`openListIndex.${openListIndexContinueLabel(summary)}`)}
            </Button>
          )
        )}
      </div>
      {summary.cards && summary.cards.codes > 0 && (
        <OpenListCardsSection
          controls={openListCardFillControls(source.id, applyState)}
          cards={summary.cards}
          readOnly={readOnly}
          compact
        />
      )}
    </div>
  );
}

/**
 * One line for an index: indexing, not indexed yet, incomplete with what is
 * left, or complete with when; a reason the last run stopped follows in the
 * warning color.
 */
export function OpenListIndexSummaryLine({
  summary,
  className,
}: {
  summary: OpenListIndexSummary;
  className?: string;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const phase = openListIndexPhase(summary);
  const works = formatNumber(summary.works, resolvedLocale);
  const stopReason = openListIndexStopReason(summary);
  let text: string;
  if (phase === "running") text = t("openListIndex.summary.running", { works });
  else if (phase === "none") text = t("openListIndex.summary.none");
  else if (phase === "complete")
    text = summary.lastCompleteAt
      ? t("openListIndex.summary.completeAt", {
          works,
          time: formatDateTime(summary.lastCompleteAt, resolvedLocale),
        })
      : t("openListIndex.summary.complete", { works });
  else text = t("openListIndex.summary.partial", { works, left: openListIndexLeft(summary, t) });
  return (
    <span className={cn("text-muted-foreground", className)}>
      {text}
      {stopReason && (
        <span className={cn(stopReason !== "canceled" && "text-warning-foreground")}>
          {" · "}
          {stopReason === "canceled"
            ? t("openListIndex.lastRunCanceled")
            : t("openListIndex.stoppedBecause", { reason: t(`openListIndex.errorKinds.${stopReason}`) })}
        </span>
      )}
    </span>
  );
}
