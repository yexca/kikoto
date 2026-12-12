import { IdCard, Loader2, RotateCcw, Square } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { toastFromError, useToast } from "@/components/ui/toast";
import { formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, ApiError, type OpenListCardFillRequest, type OpenListCards, type OpenListIndexState } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import {
  formatApproxDuration,
  formatResumeTime,
  OPENLIST_CARD_FILL_ACTIVE,
  openListCardFillEstimate,
  openListCardsAction,
  openListCardsCovered,
  openListCardsPercent,
  openListCardsSettled,
} from "./openListCardsModel";

/**
 * A source's work cards under its index: how many codes a card covers, how
 * many DLsite does not list, how many failed, and the one control the state
 * calls for. A running fill shows its progress, its estimate, and when a
 * DLsite pause ends. `compact` fits a source card in Settings.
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
  const action = openListCardsAction(cards);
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
        </p>
        {!readOnly && action === "stop" && (
          <Button
            variant={compact ? "ghost" : "outline"}
            size="sm"
            className={buttonClass}
            disabled={stopping}
            onClick={() => void stop()}
          >
            {stopping ? <Loader2 className={cn(iconClass, "animate-spin")} /> : <Square className={iconClass} />}
            {t("openListIndex.stop")}
          </Button>
        )}
        {!readOnly && (action === "fill" || action === "retry") && (
          <OpenListCardFillButton
            sourceId={sourceId}
            count={action === "retry" ? cards.failed : cards.remaining}
            secondsPerRequest={cards.secondsPerRequest}
            retry={action === "retry"}
            variant={compact ? "ghost" : "outline"}
            className={buttonClass}
            iconClassName={iconClass}
            onState={onState}
          />
        )}
      </div>
      {cards.running && <OpenListCardFillProgress cards={cards} />}
    </section>
  );
}

function OpenListCardFillProgress({ cards }: { cards: OpenListCards }) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const settled = openListCardsSettled(cards);
  const status = cards.waiting
    ? t("openListIndex.cards.waiting")
    : cards.resumeInSeconds
      ? t("openListIndex.cards.pausedUntil", { time: formatResumeTime(cards.resumeInSeconds, resolvedLocale) })
      : cards.etaSeconds !== null
        ? t("openListIndex.cards.timeLeft", { time: formatApproxDuration(cards.etaSeconds, resolvedLocale) })
        : t("openListIndex.cards.running");
  const paused = !cards.waiting && Boolean(cards.resumeInSeconds);
  return (
    <div className="grid min-w-0 gap-1 text-xs">
      <div
        className="h-1.5 overflow-hidden rounded-full bg-muted"
        role="progressbar"
        aria-label={t("openListIndex.cards.label")}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(settled * 100)}
      >
        <div
          className="h-full rounded-full bg-info transition-[width] duration-300 motion-reduce:transition-none"
          style={{ width: `${Math.round(settled * 100)}%` }}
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
 * Starts a card fill after the administrator confirmed it: the whole index,
 * one folder's subtree with `path`, or the failed codes with `retry`.
 */
export function OpenListCardFillButton({
  sourceId,
  count,
  secondsPerRequest,
  path,
  retry = false,
  disabled = false,
  variant = "outline",
  className,
  iconClassName = "h-4 w-4",
  onState,
}: {
  sourceId: number;
  /** The codes the fill would ask DLsite about. */
  count: number;
  secondsPerRequest: number;
  path?: string;
  retry?: boolean;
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
  const start = async (cacheCovers: boolean) => {
    setConfirming(false);
    setStarting(true);
    const request: OpenListCardFillRequest = retry ? { retryFailed: true, cacheCovers } : { path, cacheCovers };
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
  const label = retry
    ? t("openListIndex.cards.retryFailed", { count, value: formatNumber(count, resolvedLocale) })
    : path
      ? t("openListIndex.cards.fillFolder")
      : t("openListIndex.cards.fillRemaining", { count, value: formatNumber(count, resolvedLocale) });
  const Icon = retry ? RotateCcw : IdCard;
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
          secondsPerRequest={secondsPerRequest}
          path={path}
          retry={retry}
          onClose={() => setConfirming(false)}
          onConfirm={(cacheCovers) => void start(cacheCovers)}
        />
      )}
    </>
  );
}

/** Says what a fill asks of DLsite before it starts, and whether covers are cached too. */
function OpenListCardFillDialog({
  count,
  secondsPerRequest,
  path,
  retry,
  onClose,
  onConfirm,
}: {
  count: number;
  secondsPerRequest: number;
  path?: string;
  retry: boolean;
  onClose: () => void;
  onConfirm: (cacheCovers: boolean) => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const [cacheCovers, setCacheCovers] = useState(false);
  const estimate = openListCardFillEstimate(count, secondsPerRequest, cacheCovers);
  return (
    <Dialog onClose={onClose} size="sm">
      <DialogHeader
        icon={<IdCard className="h-5 w-5" />}
        title={
          retry
            ? t("openListIndex.cards.confirm.retryTitle")
            : path
              ? t("openListIndex.cards.confirm.folderTitle")
              : t("openListIndex.cards.confirm.title")
        }
        description={path}
        onClose={onClose}
        closeLabel={t("common.close")}
      />
      <DialogBody className="grid gap-3 text-sm">
        <p>
          {t("openListIndex.cards.confirm.estimate", {
            count,
            works: formatNumber(count, resolvedLocale),
            requests: formatNumber(estimate.requests, resolvedLocale),
            time: formatApproxDuration(estimate.seconds, resolvedLocale),
          })}
        </p>
        <label className="flex items-start gap-2">
          <Checkbox checked={cacheCovers} onCheckedChange={setCacheCovers} className="mt-0.5" />
          <span>{t("openListIndex.cards.confirm.cacheCovers")}</span>
        </label>
      </DialogBody>
      <DialogFooter>
        <Button variant="outline" size="sm" onClick={onClose}>
          {t("content.cancel")}
        </Button>
        <Button size="sm" onClick={() => onConfirm(cacheCovers)}>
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
