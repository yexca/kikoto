import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { useStableCallback } from "@/hooks/useStableCallback";
import { api, type FileSource, type OpenListCards } from "@/lib/api";
import { startLoad } from "@/lib/effectScope";

import { OPENLIST_INDEX_POLL_MS } from "./openListIndexModel";
import { OpenListCardsSection, type CardFillControls } from "./OpenListCards";

/**
 * A DLTree source's work cards on its Settings card, in the same section an
 * OpenList index shows: how many listed codes a card covers, the running
 * fill, and the bounded runs, Refresh older cards, Recheck, and Retry. It
 * never offers a fill of every listed code, which would ask DLsite about the
 * whole mirror. While a fill runs, the sources are read again until it ends.
 */
export function DLTreeCardsStatus({
  source,
  cards,
  readOnly,
  onSourceChanged,
}: {
  source: FileSource;
  cards: OpenListCards;
  readOnly: boolean;
  onSourceChanged: (source: FileSource) => void;
}) {
  const { t } = useTranslation();
  useDLTreeCardsPoll(source.id, cards.running, onSourceChanged);
  const controls: CardFillControls = {
    start: async (request) =>
      onSourceChanged(
        await api.startDLTreeCardFill(source.id, {
          cacheCovers: request.cacheCovers,
          ...(request.mode === "refresh" || request.mode === "recheck" ? { mode: request.mode } : {}),
          ...(request.olderThanDays ? { olderThanDays: request.olderThanDays } : {}),
          ...(request.retryFailed ? { retryFailed: true } : {}),
        }),
      ),
    stop: async () => onSourceChanged(await api.stopDLTreeCardFill(source.id)),
    reload: async () => {
      const next = (await api.listFileSources()).find((item) => item.id === source.id);
      if (next) onSourceChanged(next);
    },
  };
  return (
    <OpenListCardsSection
      controls={controls}
      cards={cards}
      readOnly={readOnly}
      compact
      fillRemaining={false}
      setChangedText={t("sourceSetup.dltreeCardsAddressChanged")}
    />
  );
}

/** Reads the sources every couple of seconds while the source's card fill runs, until an answer says it ended. */
function useDLTreeCardsPoll(sourceId: number, running: boolean, onSource: (source: FileSource) => void) {
  const [tick, setTick] = useState(0);
  const apply = useStableCallback(onSource);
  useEffect(() => {
    if (!running) return;
    return startLoad(
      async (signal) => {
        const sources = await api.listFileSources();
        if (signal.aborted) return null;
        return sources.find((item) => item.id === sourceId) ?? null;
      },
      {
        onSuccess: (next) => {
          if (next) apply(next);
        },
        onSettled: () => setTick((value) => value + 1),
      },
      { delayMs: OPENLIST_INDEX_POLL_MS },
    );
  }, [sourceId, running, tick, apply]);
}
