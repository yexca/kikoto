import type { ResolvedUiLocale } from "@/i18n";
import { numberFormat } from "@/i18n/format";

export function formatPrice(value: number, currency: string | undefined, locale: ResolvedUiLocale) {
  try {
    return numberFormat(locale, {
      style: "currency",
      currency: currency || "JPY",
      maximumFractionDigits: 0,
    }).format(value);
  } catch {
    return `${formatStandardCount(value, locale)} ${currency || "JPY"}`;
  }
}

export function formatRating(value: number, locale: ResolvedUiLocale) {
  return numberFormat(locale, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  }).format(value);
}

export function formatStandardCount(value: number, locale: ResolvedUiLocale) {
  return numberFormat(locale).format(value);
}

export function formatCompactCount(value: number | null, locale: ResolvedUiLocale) {
  if (value === null || !Number.isFinite(value) || value < 0) return "--";
  return numberFormat(locale, {
    notation: value >= 10_000 ? "compact" : "standard",
    maximumFractionDigits: value >= 10_000 ? 1 : 0,
  }).format(Math.floor(value));
}

export function formatDiscount(price: number, regularPrice: number, locale: ResolvedUiLocale) {
  return numberFormat(locale, { style: "percent", maximumFractionDigits: 0 }).format(price / regularPrice - 1);
}
