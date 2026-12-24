import { intlLocaleFor, type ResolvedUiLocale } from "@/i18n";
import { parseServerTimestamp } from "@/lib/serverTimestamp";

// Intl formatter construction dominates per-call formatting cost, and card lists
// format several values per item on every render.
const numberFormats = new Map<string, Intl.NumberFormat>();
const dateTimeFormats = new Map<string, Intl.DateTimeFormat>();

export function numberFormat(locale: ResolvedUiLocale, options?: Intl.NumberFormatOptions) {
  const key = `${locale}|${options ? JSON.stringify(options) : ""}`;
  let format = numberFormats.get(key);
  if (!format) {
    format = new Intl.NumberFormat(intlLocaleFor(locale), options);
    numberFormats.set(key, format);
  }
  return format;
}

export function dateTimeFormat(locale: ResolvedUiLocale, options?: Intl.DateTimeFormatOptions) {
  const key = `${locale}|${options ? JSON.stringify(options) : ""}`;
  let format = dateTimeFormats.get(key);
  if (!format) {
    format = new Intl.DateTimeFormat(intlLocaleFor(locale), options);
    dateTimeFormats.set(key, format);
  }
  return format;
}

export function formatNumber(value: number, locale: ResolvedUiLocale) {
  return numberFormat(locale).format(value);
}

export function formatDateTime(value: string | number | Date, locale: ResolvedUiLocale) {
  const date =
    typeof value === "string" ? parseServerTimestamp(value) : value instanceof Date ? value : new Date(value);
  if (!date || Number.isNaN(date.getTime())) return "";
  return dateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(date);
}

/** A moment relative to now ("in 5 hr.", "2 hr. ago"), or its month and day when it is a week or more away. */
export function formatRelativeTime(date: Date, locale: string, now = Date.now()) {
  const seconds = Math.round((date.getTime() - now) / 1000);
  const format = new Intl.RelativeTimeFormat(locale, { numeric: "auto", style: "short" });
  const abs = Math.abs(seconds);
  if (abs < 45) return format.format(0, "second");
  if (abs < 45 * 60) return format.format(Math.round(seconds / 60), "minute");
  if (abs < 22 * 3600) return format.format(Math.round(seconds / 3600), "hour");
  if (abs < 7 * 86400) return format.format(Math.round(seconds / 86400), "day");
  return new Intl.DateTimeFormat(locale, { month: "short", day: "numeric" }).format(date);
}

export function formatCurrency(value: number, currency: string, locale: ResolvedUiLocale) {
  return numberFormat(locale, { style: "currency", currency }).format(value);
}

export function formatList(values: readonly string[], locale: ResolvedUiLocale) {
  return new Intl.ListFormat(intlLocaleFor(locale), { style: "long", type: "conjunction" }).format(values);
}
