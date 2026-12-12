import { dateTimeFormat, numberFormat } from "@/i18n/format";
import type { ResolvedUiLocale } from "@/i18n";
import type { OpenListCardCoverage, OpenListCards } from "@/lib/api";

/** The API error code of a card fill request while the source's fill runs. */
export const OPENLIST_CARD_FILL_ACTIVE = "card_fill_active";

/** Codes a card describes: a library work a provider describes, or a card DLsite found. */
export function openListCardsCovered(coverage: Pick<OpenListCardCoverage, "described" | "found">) {
  return coverage.described + coverage.found;
}

/** The covered share as a whole percent, rounded down so 100 means every code. */
export function openListCardsPercent(coverage: OpenListCardCoverage) {
  return coverage.codes > 0 ? Math.floor((openListCardsCovered(coverage) * 100) / coverage.codes) : 0;
}

/** The settled share, covered or known to be missing from DLsite, from 0 to 1. */
export function openListCardsSettled(coverage: OpenListCardCoverage) {
  return coverage.codes > 0 ? (coverage.codes - coverage.remaining) / coverage.codes : 1;
}

/**
 * The one control the cards call for: Stop while a fill runs, Fill while
 * codes other than the failed ones are left (a fill asks for those too), and
 * Retry while only failed codes are left.
 */
export function openListCardsAction(cards: OpenListCards): "stop" | "fill" | "retry" | null {
  if (cards.running) return "stop";
  if (cards.remaining > cards.failed) return "fill";
  return cards.failed > 0 ? "retry" : null;
}

/**
 * The most requests and about how long a fill of `count` codes takes: one
 * product request each, and one cover request each when covers are cached.
 */
export function openListCardFillEstimate(count: number, secondsPerRequest: number, cacheCovers: boolean) {
  const requests = count * (cacheCovers ? 2 : 1);
  return { requests, seconds: requests * secondsPerRequest };
}

/** A rough duration in the locale's words: minutes up to an hour and a half, hours after. */
export function formatApproxDuration(seconds: number, locale: ResolvedUiLocale) {
  const minutes = Math.max(1, Math.ceil(seconds / 60));
  if (minutes < 90) return numberFormat(locale, { style: "unit", unit: "minute", unitDisplay: "long" }).format(minutes);
  return numberFormat(locale, { style: "unit", unit: "hour", unitDisplay: "long", maximumFractionDigits: 1 }).format(
    Math.round(minutes / 6) / 10,
  );
}

/** The local clock time a pause of `seconds`, counted from `now`, ends at. */
export function formatResumeTime(seconds: number, locale: ResolvedUiLocale, now = Date.now()) {
  return dateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" }).format(new Date(now + seconds * 1000));
}
