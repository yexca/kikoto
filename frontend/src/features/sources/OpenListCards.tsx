import { IdCard, Loader2, RefreshCw, RotateCcw, SearchCheck, Square } from "lucide-react";
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { segmentedItemClassName, segmentedListClassName } from "@/components/ui/segmented";
import { toastFromError, useToast } from "@/components/ui/toast";
import { formatNumber, numberFormat } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import {
  api,
  ApiError,
  type OpenListCardCoverage,
  type OpenListCardFillRequest,
  type OpenListCards,
  type OpenListIndexState,
} from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import {
  formatApproxDuration,
  formatResumeTime,
  OPENLIST_CARD_FILL_ACTIVE,
  OPENLIST_CARD_REFRESH_AGES,
  openListCardFillEstimate,
  openListCardsActions,
  openListCardsCovered,
  openListCardsDefaultRefreshAge,
  openListCardsOlderThan,
  openListCardsPercent,
  openListCardsProgress,
} from "./openListCardsModel";

/**
 * A source's work cards under its index: how many codes a card covers, how
 * many DLsite does not list, how many failed, why the last fill stopped early,
 * and the controls the state calls for: Fill and Retry, or Stop, and a refresh of
 * old cards or a recheck of the codes not found. A running fill shows its
 * progress, its estimate, and when a DLsite pause ends. `compact` fits a
 * source card in Settings.
 */
export function OpenListCardsSection({
  sourceId,
  cards,
  readOnly,
  compact = false,
  onState,
}: {
  sourceId: number;
  cards: OpenListCards;
  /** Demo and viewers who cannot manage sources see the cards without controls. */
  readOnly: boolean;
  compact?: boolean;
  onState: (state: OpenListIndexState) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { resolvedLocale } = useLocale();
  const [stopping, setStopping] = useState(false);
  const number = (value: number) => formatNumber(value, resolvedLocale);
  const actions = openListCardsActions(cards);
  const parts = [
    t("openListIndex.cards.coverage", { covered: number(openListCardsCovered(cards)), total: number(cards.codes) }),
  ];
  if (cards.notFound > 0) parts.push(t("openListIndex.cards.notFound", { count: cards.notFound }));
  const stop = async () => {
    setStopping(true);
    try {
      onState(await api.stopOpenListCardFill(sourceId));
    } catch (error) {
      toast.notify(toastFromError(error, t("openListIndex.cards.stopFailed")));
    } finally {
      setStopping(false);
    }
  };
  const buttonClass = compact ? "h-7 shrink-0 px-2 text-xs" : "shrink-0";
  const iconClass = compact ? "h-3.5 w-3.5" : "h-4 w-4";
  const variant = compact ? "ghost" : "outline";
  const stopReason = !cards.running ? cards.stopReason : null;
  const canRefresh = !readOnly && !cards.running && cards.found > 0;
  const canRecheck = !readOnly && !cards.running && cards.notFound > 0;
  return (
    <section className={cn("grid min-w-0 gap-1.5", compact && "pl-5")} aria-label={t("openListIndex.cards.label")}>
      <div className={cn("flex min-w-0 items-center justify-between gap-2", compact ? "text-xs" : "text-sm")}>
        <p className="min-w-0 text-muted-foreground">
          <span className="font-medium text-foreground">{t("openListIndex.cards.label")}</span>
          {" · "}
          {parts.join(" · ")}
          {cards.failed > 0 && (
            <span className="text-warning-foreground">
              {" · "}
              {t("openListIndex.cards.failed", { count: cards.failed })}
            </span>
          )}
          {stopReason && (
            <span className={cn(stopReason !== "canceled" && "text-warning-foreground")}>
              {" · "}
              {t(`openListIndex.cards.stopped.${stopReason}`)}
            </span>
          )}
        </p>
        {!readOnly && actions.length > 0 && (
          <div className="flex shrink-0 flex-wrap justify-end gap-1">
            {actions.map((action) =>
              action === "stop" ? (
                <Button
                  key={action}
                  variant={variant}
                  size="sm"
                  className={buttonClass}
                  disabled={stopping}
                  onClick={() => void stop()}
                >
                  {stopping ? <Loader2 className={cn(iconClass, "animate-spin")} /> : <Square className={iconClass} />}
                  {t("openListIndex.stop")}
                </Button>
              ) : (
                <OpenListCardFillButton
                  key={action}
                  sourceId={sourceId}
                  count={action === "retry" ? cards.failed : cards.remaining}
                  secondsPerRequest={cards.secondsPerRequest}
                  mode={action}
                  variant={variant}
                  className={buttonClass}
                  iconClassName={iconClass}
                  onState={onState}
                />
              ),
            )}
          </div>
        )}
      </div>
      {(canRefresh || canRecheck) && (
        <div className="flex min-w-0 flex-wrap gap-1">
          {canRefresh && (
            <OpenListCardFillButton
              sourceId={sourceId}
              count={cards.found}
              coverage={cards}
              secondsPerRequest={cards.secondsPerRequest}
              mode="refresh"
              variant="ghost"
              className={cn(buttonClass, "text-muted-foreground")}
              iconClassName={iconClass}
              onState={onState}
            />
          )}
          {canRecheck && (
            <OpenListCardFillButton
              sourceId={sourceId}
              count={cards.notFound}
              secondsPerRequest={cards.secondsPerRequest}
              mode="recheck"
              variant="ghost"
              className={cn(buttonClass, "text-muted-foreground")}
              iconClassName={iconClass}
              onState={onState}
            />
          )}
        </div>
      )}
      {cards.running && <OpenListCardFillProgress cards={cards} />}
    </section>
  );
}

function OpenListCardFillProgress({ cards }: { cards: OpenListCards }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const progress = openListCardsProgress(cards);
  const running = cards.auto
    ? t("openListIndex.cards.runningAuto")
    : cards.kind === "refresh"
      ? t("openListIndex.cards.runningRefresh")
      : cards.kind === "recheck"
        ? t("openListIndex.cards.runningRecheck")
        : t("openListIndex.cards.running");
  const held = cards.waiting
    ? t("openListIndex.cards.waiting")
    : cards.resumeInSeconds
      ? t("openListIndex.cards.pausedUntil", { time: formatResumeTime(cards.resumeInSeconds, resolvedLocale) })
      : null;
  const timeLeft =
    cards.etaSeconds !== null
      ? t("openListIndex.cards.timeLeft", { time: formatApproxDuration(cards.etaSeconds, resolvedLocale) })
      : null;
  // An automatic fill always says it is one, also while it waits.
  const parts = held ? (cards.auto ? [running, held] : [held]) : [running, timeLeft];
  const status = parts.filter(Boolean).join(" · ");
  const paused = !cards.waiting && Boolean(cards.resumeInSeconds);
  return (
    <div className="grid min-w-0 gap-1 text-xs">
      <div
        className="h-1.5 overflow-hidden rounded-full bg-muted"
        role="progressbar"
        aria-label={t("openListIndex.cards.label")}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(progress * 100)}
      >
        <div
          className="h-full rounded-full bg-info transition-[width] duration-300 motion-reduce:transition-none"
          style={{ width: `${Math.round(progress * 100)}%` }}
        />
      </div>
      <p className={cn("tabular-nums", paused ? "text-warning-foreground" : "text-muted-foreground")}>
        {status}
        {cards.current && !paused && !cards.waiting && <span className="font-mono">{` · ${cards.current}`}</span>}
      </p>
    </div>
  );
}

/**
 * What a card fill button starts: the codes without a card, of the whole
 * index or of one folder's subtree with `path`; the failed codes; the found
 * cards older than an age the confirmation picks; or the codes not found.
 */
type OpenListCardFillMode = "fill" | "retry" | "refresh" | "recheck";

/** Starts a card fill after the administrator confirmed it. */
export function OpenListCardFillButton({
  sourceId,
  count,
  coverage,
  secondsPerRequest,
  path,
  mode = "fill",
  disabled = false,
  variant = "outline",
  className,
  iconClassName = "h-4 w-4",
  onState,
}: {
  sourceId: number;
  /** The codes the fill would ask DLsite about; for a refresh, every found card. */
  count: number;
  /** The coverage a refresh counts its old cards from. */
  coverage?: OpenListCardCoverage;
  secondsPerRequest: number;
  path?: string;
  mode?: OpenListCardFillMode;
  disabled?: boolean;
  variant?: "outline" | "ghost";
  className?: string;
  iconClassName?: string;
  onState: (state: OpenListIndexState) => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { resolvedLocale } = useLocale();
  const [confirming, setConfirming] = useState(false);
  const [starting, setStarting] = useState(false);
  const start = async (request: OpenListCardFillRequest) => {
    setConfirming(false);
    setStarting(true);
    try {
      onState(await api.startOpenListCardFill(sourceId, request));
    } catch (error) {
      toast.notify(toastFromError(error, t("openListIndex.cards.startFailed")));
      // A fill started meanwhile: show it.
      if (error instanceof ApiError && error.code === OPENLIST_CARD_FILL_ACTIVE) {
        try {
          onState(await api.getOpenListIndex(sourceId));
        } catch {
          // What is shown stays.
        }
      }
    } finally {
      setStarting(false);
    }
  };
  const value = formatNumber(count, resolvedLocale);
  const label =
    mode === "retry"
      ? t("openListIndex.cards.retryFailed", { count, value })
      : mode === "refresh"
        ? t("openListIndex.cards.refresh")
        : mode === "recheck"
          ? t("openListIndex.cards.recheck", { count, value })
          : path
            ? t("openListIndex.cards.fillFolder")
            : t("openListIndex.cards.fillRemaining", { count, value });
  const Icon =
    mode === "retry" ? RotateCcw : mode === "refresh" ? RefreshCw : mode === "recheck" ? SearchCheck : IdCard;
  return (
    <>
      <Button
        variant={variant}
        size="sm"
        className={className}
        disabled={disabled || starting || count === 0}
        onClick={() => setConfirming(true)}
      >
        {starting ? <Loader2 className={cn(iconClassName, "animate-spin")} /> : <Icon className={iconClassName} />}
        {label}
      </Button>
      {confirming && (
        <OpenListCardFillDialog
          count={count}
          coverage={coverage}
          secondsPerRequest={secondsPerRequest}
          path={path}
          mode={mode}
          onClose={() => setConfirming(false)}
          onConfirm={(request) => void start(request)}
        />
      )}
    </>
  );
}

/**
 * Says what a fill asks of DLsite before it starts, and whether covers are
 * cached too. A refresh first picks how old a card must be.
 */
function OpenListCardFillDialog({
  count,
  coverage,
  secondsPerRequest,
  path,
  mode,
  onClose,
  onConfirm,
}: {
  count: number;
  coverage?: OpenListCardCoverage;
  secondsPerRequest: number;
  path?: string;
  mode: OpenListCardFillMode;
  onClose: () => void;
  onConfirm: (request: OpenListCardFillRequest) => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const ageLabelId = useId();
  const [cacheCovers, setCacheCovers] = useState(false);
  const [olderThanDays, setOlderThanDays] = useState(() => (coverage ? openListCardsDefaultRefreshAge(coverage) : 90));
  const asked = mode === "refresh" && coverage ? openListCardsOlderThan(coverage, olderThanDays) : count;
  const estimate = openListCardFillEstimate(asked, secondsPerRequest, cacheCovers);
  const days = (value: number) =>
    numberFormat(resolvedLocale, { style: "unit", unit: "day", unitDisplay: "long" }).format(value);
  const title = {
    fill: path ? t("openListIndex.cards.confirm.folderTitle") : t("openListIndex.cards.confirm.title"),
    retry: t("openListIndex.cards.confirm.retryTitle"),
    refresh: t("openListIndex.cards.confirm.refreshTitle"),
    recheck: t("openListIndex.cards.confirm.recheckTitle"),
  }[mode];
  const request = (): OpenListCardFillRequest => {
    switch (mode) {
      case "retry":
        return { retryFailed: true, cacheCovers };
      case "refresh":
        return { mode: "refresh", olderThanDays, cacheCovers };
      case "recheck":
        return { mode: "recheck", cacheCovers };
      default:
        return path ? { path, cacheCovers } : { cacheCovers };
    }
  };
  const Icon = mode === "refresh" ? RefreshCw : mode === "recheck" ? SearchCheck : IdCard;
  return (
    <Dialog onClose={onClose} size="sm">
      <DialogHeader
        icon={<Icon className="h-5 w-5" />}
        title={title}
        description={path}
        onClose={onClose}
        closeLabel={t("common.close")}
      />
      <DialogBody className="grid gap-3 text-sm">
        {mode === "refresh" && (
          <div className="grid gap-1.5">
            <span id={ageLabelId} className="text-muted-foreground">
              {t("openListIndex.cards.confirm.olderThan")}
            </span>
            <div role="radiogroup" aria-labelledby={ageLabelId} className={segmentedListClassName()}>
              {OPENLIST_CARD_REFRESH_AGES.map((age) => (
                <button
                  key={age}
                  type="button"
                  role="radio"
                  aria-checked={olderThanDays === age}
                  className={segmentedItemClassName(olderThanDays === age, "h-7 px-2.5 text-xs")}
                  onClick={() => setOlderThanDays(age)}
                >
                  {days(age)}
                </button>
              ))}
            </div>
          </div>
        )}
        <p>
          {t("openListIndex.cards.confirm.estimate", {
            count: asked,
            works: formatNumber(asked, resolvedLocale),
            requests: formatNumber(estimate.requests, resolvedLocale),
            time: formatApproxDuration(estimate.seconds, resolvedLocale),
          })}
        </p>
        {(mode === "refresh" || mode === "recheck") && (
          <p className="text-muted-foreground">{t("openListIndex.cards.confirm.keepsCards")}</p>
        )}
        <label className="flex items-start gap-2">
          <Checkbox checked={cacheCovers} onCheckedChange={setCacheCovers} className="mt-0.5" />
          <span>{t("openListIndex.cards.confirm.cacheCovers")}</span>
        </label>
      </DialogBody>
      <DialogFooter>
        <Button variant="outline" size="sm" onClick={onClose}>
          {t("content.cancel")}
        </Button>
        <Button size="sm" disabled={asked === 0} onClick={() => onConfirm(request())}>
          {t("openListIndex.cards.confirm.start")}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}

/**
 * A source tab's share of works with a card, such as "Cards 79%". It opens
 * the index panel for a viewer who manages sources.
 */
export function OpenListCardsBadge({ cards, onOpen }: { cards: OpenListCards; onOpen?: () => void }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  if (cards.codes === 0) return null;
  const percent = openListCardsPercent(cards);
  const text = t("openListIndex.cards.badge", { percent });
  const label = t("openListIndex.cards.badgeLabel", {
    covered: formatNumber(openListCardsCovered(cards), resolvedLocale),
    total: formatNumber(cards.codes, resolvedLocale),
  });
  const className =
    "inline-flex h-6 shrink-0 items-center gap-1 rounded-full border px-2 text-xs tabular-nums text-muted-foreground";
  const icon = cards.running ? (
    <Loader2 className="h-3 w-3 animate-spin" aria-hidden="true" />
  ) : (
    <IdCard className="h-3 w-3" aria-hidden="true" />
  );
  if (!onOpen)
    return (
      <span className={className} title={label}>
        {icon}
        {text}
      </span>
    );
  return (
    <button
      type="button"
      className={cn(
        className,
        "transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
      )}
      aria-label={label}
      title={label}
      onClick={onOpen}
    >
      {icon}
      {text}
    </button>
  );
}
