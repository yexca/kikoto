import { useTranslation } from "react-i18next";

import { NativeSelect } from "@/components/ui/input";
import { UI_LOCALE_OPTIONS, type UiLocale } from "@/i18n";
import { useLocale } from "@/i18n/LocaleProvider";

/**
 * Chooses the UI language where nobody is signed in and the header, which holds the choice otherwise, is not shown.
 * It is kept on this device; an account that never chose a language follows it.
 */
export function UiLanguageSelect({ className }: { className?: string }) {
  const { t } = useTranslation();
  const { resolvedLocale, setPreference } = useLocale();
  return (
    <NativeSelect
      aria-label={t("appearance.language")}
      className={className}
      value={resolvedLocale}
      onChange={(event) => setPreference(event.target.value as UiLocale)}
    >
      {UI_LOCALE_OPTIONS.map((option) => (
        <option key={option.value} value={option.value} lang={option.value}>
          {t(option.labelKey)}
        </option>
      ))}
    </NativeSelect>
  );
}
