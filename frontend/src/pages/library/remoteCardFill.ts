// While the server fills a page's cards, the page is read again: every few
// seconds while cards keep arriving, less and less often while none do, and
// not at all once none has arrived for a while, when the page offers a retry.
// A large page that keeps filling is never cut off, and a stuck one costs only
// a few reads.
const cardRefreshBaseMs = 4_000;
const cardRefreshMaxMs = 20_000;
const cardStallMs = 120_000;
// A pause that has just ended is read again soon, but never in a tight loop.
const cardPauseMinWaitMs = 2_000;
const cardPauseMarginMs = 1_000;

/** How the card fill of one page has gone since the page was shown. */
export type CardFillProgress = {
  /** The page: its source, page number, and query. */
  key: string;
  /** The fewest pending cards the page has reported. */
  lowestPending: number;
  /** When that number last fell, or the page was first shown. */
  progressAt: number;
};

/**
 * The progress after the page reported `pending` cards at `now`. Only a new
 * low counts as progress, so pending cards that leave and rejoin the queue
 * never keep a page reading itself forever.
 */
export function trackCardFill(
  previous: CardFillProgress | null,
  key: string,
  pending: number,
  now: number,
): CardFillProgress {
  if (!previous || previous.key !== key || pending < previous.lowestPending) {
    return { key, lowestPending: pending, progressAt: now };
  }
  return previous;
}

/** How long to wait before reading the page again, or null once the fill has stalled. */
export function cardRefreshDelay(progress: CardFillProgress, now: number): number | null {
  const idle = Math.max(0, now - progress.progressAt);
  if (idle >= cardStallMs) return null;
  return Math.min(cardRefreshMaxMs, Math.max(cardRefreshBaseMs, idle / 4));
}

/**
 * How long to wait before asking again for cards the provider pause holds
 * until `retryAt`. `askedBefore` means a read after this pause already
 * failed, so the page keeps trying only at the slowest pace.
 */
export function cardPauseDelay(retryAt: number, now: number, askedBefore = false) {
  const wait = Math.max(cardPauseMinWaitMs, retryAt - now + cardPauseMarginMs);
  return askedBefore ? Math.max(wait, cardRefreshMaxMs) : wait;
}
