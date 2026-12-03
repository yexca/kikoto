import type { CSSProperties } from "react";
import { useTranslation } from "react-i18next";

import {
  customAccent,
  originalHue,
  resolveThemePalette,
  themePaletteOptions,
  type ThemePalette,
  type ThemePreset,
} from "@/app/theme";
import { cx } from "@/lib/classNames";

const swatchButtonClassName =
  "flex h-[var(--control-height)] min-w-0 items-center justify-center rounded-[var(--control-radius)] border px-2 transition-[color,background-color,border-color,box-shadow,transform] hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring active:scale-[var(--press-scale)] motion-reduce:active:scale-100";
const swatchDotClassName = "h-4 w-4 shrink-0 rounded-full border border-black/15 shadow-sm dark:border-white/15";

/**
 * The selected preset's Original and its alternate accents, each swatch in the
 * current mode's color, then Custom, whose hue slider shows what the preset
 * makes of each hue.
 */
export function ThemePalettePicker({
  preset,
  value,
  hue,
  onChange,
  onHueChange,
}: {
  preset: ThemePreset;
  value: ThemePalette;
  /** The chosen custom hue, or null to start from the preset's Original. */
  hue: number | null;
  onChange: (palette: ThemePalette) => void;
  onHueChange: (hue: number) => void;
}) {
  const { t } = useTranslation();
  const selectedPalette = resolveThemePalette(preset, value);
  const options = themePaletteOptions(preset);
  const customSelected = selectedPalette === "custom";
  const shownHue = hue ?? originalHue(preset);
  const customLabel = t("appearance.palette.custom");

  return (
    <div className="grid gap-3" style={hueStops(preset)}>
      <div
        className="grid gap-2"
        style={{ gridTemplateColumns: `repeat(${options.length + 1}, minmax(0, 1fr))` }}
        aria-label={t("appearance.themeColor")}
      >
        {options.map((option) => {
          const selected = selectedPalette === option.value;
          const label = t(`appearance.palette.${option.value}`);
          return (
            <button
              key={option.value}
              type="button"
              className={swatchClassName(selected)}
              aria-label={label}
              aria-pressed={selected}
              title={label}
              onClick={() => onChange(option.value)}
            >
              <span
                className={cx(swatchDotClassName, "bg-[hsl(var(--swatch-light))] dark:bg-[hsl(var(--swatch-dark))]")}
                style={{ "--swatch-light": option.accent.light, "--swatch-dark": option.accent.dark } as CSSProperties}
                aria-hidden="true"
              />
            </button>
          );
        })}
        <button
          type="button"
          className={swatchClassName(customSelected)}
          aria-label={customLabel}
          aria-pressed={customSelected}
          title={customLabel}
          onClick={() => onChange("custom")}
        >
          <span className={cx(swatchDotClassName, "theme-hue-wheel")} aria-hidden="true" />
        </button>
      </div>
      {customSelected ? (
        <input
          type="range"
          className="theme-hue-range h-5 w-full cursor-pointer"
          min={0}
          max={359}
          step={1}
          value={shownHue}
          aria-label={t("appearance.hue")}
          aria-valuetext={`${shownHue}°`}
          onChange={(event) => onHueChange(Number(event.currentTarget.value))}
        />
      ) : null}
    </div>
  );
}

function swatchClassName(selected: boolean) {
  return cx(
    swatchButtonClassName,
    selected
      ? "border-primary bg-primary/10 text-primary ring-1 ring-primary/20"
      : "bg-background text-muted-foreground hover:text-foreground",
  );
}

/** Color stops of the preset's accent around the hue circle, for the Custom swatch and slider. */
function hueStops(preset: ThemePreset) {
  const light: string[] = [];
  const dark: string[] = [];
  for (let hue = 0; hue <= 360; hue += 30) {
    const accent = customAccent(preset, hue);
    light.push(`hsl(${accent.light.primary})`);
    dark.push(`hsl(${accent.dark.primary})`);
  }
  return { "--hue-stops-light": light.join(", "), "--hue-stops-dark": dark.join(", ") } as CSSProperties;
}
