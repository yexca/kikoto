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
 * How far a running fill is, from 0 to 1: a fill by the codes it settled, and
 * a refresh, recheck, or retry, which settle nothing new, and an automatic
 * fill, which asks only for new codes, by the codes it asked about of all it
 * asks about.
 */
export function openListCardsProgress(cards: OpenListCards) {
  if (cards.left === null || ((cards.kind === "fill" || cards.kind === "") && !cards.auto)) {
    return openListCardsSettled(cards);
  }
  const total = cards.done + cards.left;
  return total > 0 ? cards.done / total : 1;
}

/** The ages, in days, a refresh offers, as the server counts them. */
export const OPENLIST_CARD_REFRESH_AGES = [30, 90, 180, 365] as const;

/** The cards a refresh of found cards older than `days` asks about. */
export function openListCardsOlderThan(coverage: OpenListCardCoverage, days: number) {
  return coverage.foundOlderThan[String(days)] ?? 0;
}

/** The age a refresh starts with: 90 days, or 30 when no card is that old. */
export function openListCardsDefaultRefreshAge(coverage: OpenListCardCoverage) {
  return openListCardsOlderThan(coverage, 90) > 0 ? 90 : 30;
}

/**
 * The controls the cards call for: Stop alone while a fill runs; otherwise
 * Fill while codes without a card are left, and Retry while failed codes
 * exist. Failed codes need not be among the codes left: a failed refresh or
 * recheck still holds its card, so both can be offered together.
 */
export function openListCardsActions(cards: OpenListCards): Array<"stop" | "fill" | "retry"> {
  if (cards.running) return ["stop"];
  const actions: Array<"fill" | "retry"> = [];
  if (cards.remaining > 0) actions.push("fill");
  if (cards.failed > 0) actions.push("retry");
  return actions;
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
