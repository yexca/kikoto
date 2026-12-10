import type { ReactNode } from "react";
import { Monitor, Moon, Sun, type LucideIcon } from "lucide-react";
import { useTranslation } from "react-i18next";

import { ThemePalettePicker } from "@/app/ThemePalettePicker";
import { ThemePresetPicker } from "@/app/ThemePresetPicker";
import type { ThemeMode, ThemePalette, ThemePreset } from "@/app/theme";
import { segmentedItemClassName, segmentedListClassName } from "@/components/ui/segmented";

const modeOptions: ReadonlyArray<{ value: ThemeMode; icon: LucideIcon }> = [
  { value: "light", icon: Sun },
  { value: "dark", icon: Moon },
  { value: "system", icon: Monitor },
];

export type AppearanceControl = {
  mode: ThemeMode;
  preset: ThemePreset;
  palette: ThemePalette;
  /** The chosen custom hue, or null before one is chosen. */
  hue: number | null;
  onModeChange: (mode: ThemeMode) => void;
  onPresetChange: (preset: ThemePreset) => void;
  onPaletteChange: (palette: ThemePalette) => void;
  onHueChange: (hue: number) => void;
};

/**
 * Mode, style, and color; the header popover shows them under Appearance. The
 * account panel puts the mode on its Appearance row instead (`includeMode`
 * false) and expands style and color below it.
 */
export function AppearanceControls({
  mode,
  preset,
  palette,
  hue,
  onModeChange,
  onPresetChange,
  onPaletteChange,
  onHueChange,
  includeMode = true,
}: AppearanceControl & { includeMode?: boolean }) {
  const { t } = useTranslation();
  return (
    <>
      {includeMode && (
        <AppearanceGroup label={t("appearance.mode")}>
          <div role="radiogroup" aria-label={t("appearance.mode")} className={segmentedListClassName("w-full")}>
            {modeOptions.map(({ value, icon: Icon }) => (
              <button
                key={value}
                type="button"
                role="radio"
                aria-checked={mode === value}
                className={segmentedItemClassName(
                  mode === value,
                  "min-w-0 flex-auto justify-center gap-1 px-1.5 text-xs",
                )}
                onClick={() => onModeChange(value)}
              >
                <Icon className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span className="truncate">{t(`appearance.${value}`)}</span>
              </button>
            ))}
          </div>
        </AppearanceGroup>
      )}
      <AppearanceGroup label={t("appearance.style")}>
        <ThemePresetPicker value={preset} onChange={onPresetChange} />
      </AppearanceGroup>
      <AppearanceGroup label={t("appearance.color")}>
        <ThemePalettePicker
          preset={preset}
          value={palette}
          hue={hue}
          onChange={onPaletteChange}
          onHueChange={onHueChange}
        />
      </AppearanceGroup>
    </>
  );
}

/** Light, dark, and system as one icon-only switch that fits on a menu row. */
export function AppearanceModeSwitch({ mode, onModeChange }: Pick<AppearanceControl, "mode" | "onModeChange">) {
  const { t } = useTranslation();
  return (
    <div role="radiogroup" aria-label={t("appearance.mode")} className={segmentedListClassName("gap-0.5 p-0.5")}>
      {modeOptions.map(({ value, icon: Icon }) => {
        const label = t(`appearance.${value}`);
        return (
          <button
            key={value}
            type="button"
            role="radio"
            aria-checked={mode === value}
            aria-label={label}
            title={label}
            className={segmentedItemClassName(mode === value, "h-7 w-8 justify-center px-0")}
            onClick={() => onModeChange(value)}
          >
            <Icon className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        );
      })}
    </div>
  );
}

export function AppearanceGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="border-b p-3 last:border-b-0" role="group" aria-label={label}>
      <div className="mb-2 text-xs font-medium text-muted-foreground">{label}</div>
      {children}
    </div>
  );
}
