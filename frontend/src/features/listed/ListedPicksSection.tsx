import { IdCard, Loader2, Shuffle, Square } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogBody, DialogFooter, DialogHeader } from "@/components/ui/dialog";
import { toastFromError, useToast } from "@/components/ui/toast";
import { WorkCardContextStrip } from "@/components/work-card/WorkCardContext";
import { WorkSectionHeading } from "@/components/work-collection/WorkSectionHeading";
import { ForYouReasonLabel } from "@/features/for-you";
import { formatApproxDuration, OpenListCardFillProgress, OPENLIST_INDEX_POLL_MS } from "@/features/sources";
import { formatNumber } from "@/i18n/format";
import { useLocale } from "@/i18n/LocaleProvider";
import { api, type DLTreeDirectedFill, type DLTreePicks, type OpenListCards } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";
import { cn } from "@/lib/tailwindClassNames";

import { LISTED_PICK_COUNT } from "./listedModel";
import { ListedGrid, ListedSectionState, type ListedLayout } from "./ListedParts";
import { ListedWorkCard, patchListedItems, type ListedCardActions } from "./ListedWorkCard";

/**
 * A draw stays as drawn while the page is open in this tab, as For you's
 * does, so leaving the view and coming back shows the same works. Each
 * source filter keeps its own draw.
 */
const drawn = new Map<string, DLTreePicks>();

/**
 * Maybe like: a small draw from the listed works the library lacks, each
 * with the reason it was drawn, and Draw again, which leaves out the works
 * on show. For an account that manages sources, the server may offer a
 * card fill for the circles and voices the account likes; it starts only
 * after a confirmation that states its requests and time.
 */
export function ListedPicksSection({
  source,
  layout,
  actions,
  canFill,
}: {
  source: number | null;
  layout: ListedLayout;
  actions: ListedCardActions;
  /** The account may manage sources, outside Demo. */
  canFill: boolean;
}) {
  const { t } = useTranslation();
  const key = String(source ?? "");
  const [picks, setPicks] = useState<DLTreePicks | null>(() => drawn.get(key) ?? null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  const exclude = useRef<string[]>([]);
  // The attempt the last draw answered; a new one draws even when a kept draw exists.
  const drawnAttempt = useRef(0);

  useEffect(() => {
    const kept = drawn.get(key);
    if (kept && attempt === drawnAttempt.current) {
      setPicks(kept);
      return;
    }
    drawnAttempt.current = attempt;
    setLoading(true);
    setError(null);
    return startLoad(
      (signal) => api.getDLTreePicks({ source, count: LISTED_PICK_COUNT, exclude: exclude.current }, signal),
      {
        onSuccess: (next) => {
          drawn.set(key, next);
          setPicks(next);
          setLoading(false);
        },
        onError: (loadError) => {
          setError(loadError);
          setLoading(false);
        },
      },
    );
  }, [key, source, attempt]);

  const drawAgain = () => {
    exclude.current = picks?.items.map((item) => item.code) ?? [];
    setAttempt((value) => value + 1);
  };
  const retry = () => {
    exclude.current = [];
    setAttempt((value) => value + 1);
  };
  const items = picks?.items ?? [];

  return (
    <section id="listed-picks" className="min-w-0 scroll-mt-24" aria-labelledby="listed-picks-heading">
      <WorkSectionHeading
        id="listed-picks-heading"
        title={t("subscriptions.listed.sections.picks")}
        detail={picks?.coldStart ? t("subscriptions.listed.picks.coldStart") : undefined}
        action={
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={loading}
            aria-label={t("subscriptions.listed.picks.drawAgain")}
            title={t("subscriptions.listed.picks.drawAgain")}
            onClick={drawAgain}
          >
            <Shuffle className={cn("h-4 w-4", loading && "animate-pulse")} aria-hidden="true" />
          </Button>
        }
      />
      <ListedSectionState
        loading={loading}
        error={picks ? null : error}
        empty={items.length === 0}
        emptyText={t("subscriptions.listed.picks.empty")}
        onRetry={retry}
      />
      {items.length > 0 && (
        <div aria-busy={loading}>
          <ListedGrid layout={layout}>
            {items.map((item) => (
              <ListedWorkCard
                key={item.code}
                item={item}
                context={
                  <WorkCardContextStrip>
                    <ForYouReasonLabel reason={item.reason} />
                  </WorkCardContextStrip>
                }
                {...actions}
                onWorkChange={(workId, patch) =>
                  setPicks((current) => {
                    if (!current) return current;
                    const next = { ...current, items: patchListedItems(current.items, workId, patch) };
                    drawn.set(key, next);
                    return next;
                  })
                }
              />
            ))}
          </ListedGrid>
        </div>
      )}
      {canFill && picks?.directedFill && (picks.directedFill.codes > 0 || picks.directedFill.running) && (
        <ListedDirectedFill fill={picks.directedFill} />
      )}
    </section>
  );
}

/**
 * The directed fill's progress, read when the draw says one runs and again
 * every couple of seconds until an answer says it ended. `undefined` until
 * the first answer; null when no fill ran since the server started.
 */
function useDirectedFillProgress(drawnRunning: boolean) {
  const [cards, setCards] = useState<OpenListCards | null | undefined>(undefined);
  const [tick, setTick] = useState(0);
  const watching = cards === undefined ? drawnRunning : Boolean(cards?.running);
  useEffect(() => {
    if (!watching) return;
    return startLoad(
      (signal) => api.getDLTreePicksFill(signal),
      {
        onSuccess: setCards,
        onSettled: () => setTick((value) => value + 1),
      },
      tick > 0 ? { delayMs: OPENLIST_INDEX_POLL_MS } : undefined,
    );
  }, [watching, tick]);
  return [cards, setCards] as const;
}

/**
 * The offer to fill the cards of the listed works by the circles and voices
 * the account likes, so tags and ratings can count in later draws. Starting
 * asks first, stating the requests and about how long they take. While the
 * fill runs, also after a reload, it shows the fill's progress and Stop.
 */
function ListedDirectedFill({ fill }: { fill: DLTreeDirectedFill }) {
  const { t } = useTranslation();
  const toast = useToast();
  const { resolvedLocale } = useLocale();
  const [confirming, setConfirming] = useState(false);
  const [starting, setStarting] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [cards, setCards] = useDirectedFillProgress(Boolean(fill.running));
  const running = cards === undefined ? Boolean(fill.running) : Boolean(cards?.running);
  const start = async (cacheCovers: boolean) => {
    setConfirming(false);
    setStarting(true);
    try {
      setCards(await api.startDLTreePicksFill(cacheCovers));
      toast.success(t("subscriptions.listed.fill.started"));
    } catch (error) {
      toast.notify(toastFromError(error, t("openListIndex.cards.startFailed")));
    } finally {
      setStarting(false);
    }
  };
  const stop = async () => {
    setStopping(true);
    try {
      await api.stopDLTreePicksFill();
      setCards(await api.getDLTreePicksFill());
    } catch (error) {
      toast.notify(toastFromError(error, t("openListIndex.cards.stopFailed")));
    } finally {
      setStopping(false);
    }
  };
  if (!running && fill.codes === 0) return null;
  const time = formatApproxDuration(fill.seconds, resolvedLocale);
  return (
    <div className="mt-3 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 rounded-lg bg-muted/60 px-3 py-2 text-xs text-muted-foreground">
      <IdCard className="h-4 w-4 shrink-0 text-primary" aria-hidden="true" />
      <span className="min-w-0 flex-1">
        {running
          ? t("subscriptions.listed.fill.running")
          : t("subscriptions.listed.fill.offer", {
              count: fill.codes,
              works: formatNumber(fill.codes, resolvedLocale),
              entities: formatNumber(fill.entities, resolvedLocale),
            })}
      </span>
      {running && (
        <Button
          variant="outline"
          size="sm"
          className="h-7 shrink-0 px-2 text-xs"
          disabled={stopping}
          onClick={() => void stop()}
        >
          {stopping ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Square className="h-3.5 w-3.5" />}
          {t("openListIndex.stop")}
        </Button>
      )}
      {running && cards && (
        <div className="basis-full">
          <OpenListCardFillProgress cards={cards} />
        </div>
      )}
      {!running && (
        <Button
          variant="outline"
          size="sm"
          className="h-7 shrink-0 px-2 text-xs"
          disabled={starting}
          onClick={() => setConfirming(true)}
        >
          {starting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
          {t("subscriptions.listed.fill.button", { time })}
        </Button>
      )}
      {confirming && (
        <ListedDirectedFillDialog
          fill={fill}
          onClose={() => setConfirming(false)}
          onConfirm={(covers) => void start(covers)}
        />
      )}
    </div>
  );
}

/**
 * Says what the fill asks of DLsite before it starts, as the source card
 * fills do: the works, the most requests, and about how long, with covers
 * doubling the requests when they are cached too.
 */
function ListedDirectedFillDialog({
  fill,
  onClose,
  onConfirm,
}: {
  fill: DLTreeDirectedFill;
  onClose: () => void;
  onConfirm: (cacheCovers: boolean) => void;
}) {
  const { t } = useTranslation();
  const { resolvedLocale } = useLocale();
  const [cacheCovers, setCacheCovers] = useState(false);
  const requests = fill.requests + (cacheCovers ? fill.codes : 0);
  const seconds = fill.requests > 0 ? (fill.seconds / fill.requests) * requests : fill.seconds;
  return (
    <Dialog onClose={onClose} size="sm">
      <DialogHeader
        icon={<IdCard className="h-5 w-5" />}
        title={t("subscriptions.listed.fill.title")}
        onClose={onClose}
        closeLabel={t("common.close")}
      />
      <DialogBody className="grid gap-3 text-sm">
        <p>
          {t("openListIndex.cards.confirm.estimate", {
            count: fill.codes,
            works: formatNumber(fill.codes, resolvedLocale),
            requests: formatNumber(requests, resolvedLocale),
            time: formatApproxDuration(seconds, resolvedLocale),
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
