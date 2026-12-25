import { useTranslation } from "react-i18next";

import { AppearanceGroup } from "@/app/AppearanceControls";
import { FailureNotice } from "@/components/failure/FailureNotice";
import { FloatingSelect } from "@/components/ui/floating-select";
import {
  dlsiteMetadataLanguageOptions,
  type DlsiteMetadataLanguage,
} from "@/features/maintenance/metadataLanguageModel";
import { UI_LOCALE_OPTIONS, type ResolvedUiLocale, type UiLocale } from "@/i18n";

/** The signed-in user's own metadata language; "origin" when the user has no preference. */
export type MetadataLanguageControl = {
  value: DlsiteMetadataLanguage | null;
  busy: boolean;
  error: unknown;
  onChange: (value: DlsiteMetadataLanguage) => void | Promise<void>;
};

export type LanguageControl = {
  /** The UI language in effect: the chosen one, or the system's until the user chooses. */
  activeLocale: ResolvedUiLocale;
  onLocaleChange: (locale: UiLocale) => void | Promise<void>;
  localeBusy: boolean;
  localeError: unknown;
  /** Absent for anonymous visitors, who see each work's original language. */
  metadataLanguage?: MetadataLanguageControl;
};

/** UI language and, for a signed-in user, the personal preferred metadata language. */
export function LanguageControls({
  activeLocale,
  onLocaleChange,
  localeBusy,
  localeError,
  metadataLanguage,
}: LanguageControl) {
  const { t } = useTranslation();
  return (
    <>
      <AppearanceGroup label={t("appearance.language")}>
        <FloatingSelect
          value={activeLocale}
          disabled={localeBusy}
          ariaBusy={localeBusy}
          ariaInvalid={Boolean(localeError)}
          ariaLabel={t("appearance.language")}
          onValueChange={(value) => void onLocaleChange(value as UiLocale)}
          className="disabled:cursor-wait"
          options={UI_LOCALE_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) }))}
        />
        {Boolean(localeError) && (
          <FailureNotice className="mt-2" size="line" title={t("appearance.saveFailed")} error={localeError} />
        )}
      </AppearanceGroup>
      {metadataLanguage && (
        <AppearanceGroup label={t("appearance.metadataLanguage")}>
          <FloatingSelect
            value={metadataLanguage.value ?? "origin"}
            disabled={metadataLanguage.busy || metadataLanguage.value === null}
            ariaBusy={metadataLanguage.busy || (metadataLanguage.value === null && !metadataLanguage.error)}
            ariaInvalid={Boolean(metadataLanguage.error)}
            ariaLabel={t("appearance.metadataLanguage")}
            onValueChange={(value) => void metadataLanguage.onChange(value as DlsiteMetadataLanguage)}
            className={metadataLanguage.busy ? "disabled:cursor-wait" : undefined}
            options={dlsiteMetadataLanguageOptions.map((option) => ({
              value: option.value,
              label: t(option.labelKey),
            }))}
          />
          {Boolean(metadataLanguage.error) && (
            <FailureNotice
              className="mt-2"
              size="line"
              title={t(
                metadataLanguage.value === null
                  ? "appearance.metadataLanguageLoadFailed"
                  : "appearance.metadataLanguageSaveFailed",
              )}
              error={metadataLanguage.error}
            />
          )}
        </AppearanceGroup>
      )}
    </>
  );
}
