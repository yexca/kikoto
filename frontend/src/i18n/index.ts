import i18n from "i18next";
import { initReactI18next } from "react-i18next";

import { englishResource } from "@/i18n/resources";
import { accountKey, deviceKey, localStore } from "@/lib/clientStorage";

export type UiLocale = "auto" | "en" | "zh-Hans" | "zh-Hant" | "ja" | "ko";
export type ResolvedUiLocale = Exclude<UiLocale, "auto">;

/** The languages a user can choose; "auto", following the system, is only the state before a choice. */
export const UI_LOCALE_OPTIONS: readonly { value: ResolvedUiLocale; labelKey: string }[] = [
  { value: "en", labelKey: "languageOptions.en" },
  { value: "zh-Hans", labelKey: "languageOptions.zhHans" },
  { value: "zh-Hant", labelKey: "languageOptions.zhHant" },
  { value: "ja", labelKey: "languageOptions.ja" },
  { value: "ko", labelKey: "languageOptions.ko" },
];

export const DEFAULT_UI_LOCALE: UiLocale = "auto";
const ANONYMOUS_LOCALE_KEY = "kikoto:ui-locale";

type LocaleResourceMap = Record<string, { translation: object }>;
type DeferredLocale = Exclude<ResolvedUiLocale, "en">;

const deferredLocaleLoaders: Record<DeferredLocale, () => Promise<LocaleResourceMap>> = {
  "zh-Hans": () => import("@/i18n/resources/zh-Hans").then(({ zhHansResource }) => zhHansResource),
  "zh-Hant": () => import("@/i18n/resources/zh-Hant").then(({ zhHantResource }) => zhHantResource),
  ja: () => import("@/i18n/resources/ja").then(({ japaneseResource }) => japaneseResource),
  ko: () => import("@/i18n/resources/ko").then(({ koreanResource }) => koreanResource),
};

const deferredLocaleLoads = new Map<DeferredLocale, Promise<void>>();

void i18n.use(initReactI18next).init({
  resources: englishResource,
  lng: "en",
  fallbackLng: "en",
  supportedLngs: ["en", "zh-Hans", "zh-Hant", "ja", "ko"],
  defaultNS: "translation",
  interpolation: { escapeValue: false },
  returnNull: false,
  returnEmptyString: false,
  initAsync: false,
});

// The document names the language on screen, which stays the previous one while a deferred language loads.
i18n.on("languageChanged", (language) => {
  if (typeof document !== "undefined") document.documentElement.lang = language;
});

export default i18n;

export async function ensureUiLocale(locale: ResolvedUiLocale): Promise<void> {
  if (locale === "en" || i18n.hasResourceBundle(locale, "translation")) return;

  const existing = deferredLocaleLoads.get(locale);
  if (existing) return existing;

  const load = deferredLocaleLoaders[locale]()
    .then((resourceMap) => {
      const resource = resourceMap[locale];
      if (!resource) throw new Error(`Missing translation resource for ${locale}`);
      i18n.addResourceBundle(locale, "translation", resource.translation, true, true);
    })
    .catch((error) => {
      deferredLocaleLoads.delete(locale);
      throw error;
    });
  deferredLocaleLoads.set(locale, load);
  return load;
}

export function isUiLocale(value: unknown): value is UiLocale {
  return (
    value === "auto" || value === "en" || value === "zh-Hans" || value === "zh-Hant" || value === "ja" || value === "ko"
  );
}

export function normalizeUiLocale(value: unknown): UiLocale {
  return isUiLocale(value) ? value : DEFAULT_UI_LOCALE;
}

export function preferredSystemLanguages(): string[] {
  if (typeof navigator === "undefined") return ["en"];
  const languages = Array.isArray(navigator.languages) ? navigator.languages : [];
  return [...languages, navigator.language].filter(
    (value): value is string => typeof value === "string" && value.trim() !== "",
  );
}

export function resolveUiLocale(preference: UiLocale, languages = preferredSystemLanguages()): ResolvedUiLocale {
  if (preference !== "auto") return preference;
  for (const language of languages) {
    const normalized = language.toLowerCase().replace(/_/g, "-");
    if (normalized === "en" || normalized.startsWith("en-")) return "en";
    if (
      normalized.includes("hant") ||
      ["zh-tw", "zh-hk", "zh-mo"].some((tag) => normalized === tag || normalized.startsWith(`${tag}-`))
    ) {
      return "zh-Hant";
    }
    if (normalized === "zh" || normalized.startsWith("zh-")) return "zh-Hans";
    if (normalized === "ja" || normalized.startsWith("ja-")) return "ja";
    if (normalized === "ko" || normalized.startsWith("ko-")) return "ko";
  }
  return "en";
}

/** The language on screen, for code outside React that already reads its copy from `i18n`. */
export function currentUiLocale(): ResolvedUiLocale {
  const language = i18n.resolvedLanguage;
  return isUiLocale(language) && language !== "auto" ? language : "en";
}

export function intlLocaleFor(locale: ResolvedUiLocale): string {
  switch (locale) {
    case "zh-Hans":
      return "zh-CN";
    case "zh-Hant":
      return "zh-TW";
    case "ja":
      return "ja-JP";
    case "ko":
      return "ko-KR";
    default:
      return "en-US";
  }
}

/** The locale chosen before sign-in, kept for the server's anonymous principal. */
function anonymousLocaleStorageKey() {
  if (typeof window === "undefined") return deviceKey(ANONYMOUS_LOCALE_KEY);
  return accountKey(ANONYMOUS_LOCALE_KEY, null);
}

export function readAnonymousUiLocale(): UiLocale {
  return normalizeUiLocale(localStore.read(anonymousLocaleStorageKey()));
}

export function writeAnonymousUiLocale(value: UiLocale) {
  localStore.write(anonymousLocaleStorageKey(), value);
}
