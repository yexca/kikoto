import { deviceKey, localStore } from "@/lib/clientStorage";

export type ThemeMode = "light" | "dark" | "system";
export type ThemePreset = "anthropic" | "openai" | "apple" | "google-md";
/**
 * An accent. Each preset offers Original plus the accents its design source
 * publishes; every preset also offers Custom, a hue the preset turns into its
 * own accent.
 */
export type ThemePalette = "original" | "green" | "blue" | "purple" | "pink" | "orange" | "custom";

type ResolvedThemeMode = Exclude<ThemeMode, "system">;
/** HSL channels in the form styles.css uses for `--primary`. */
type ThemeAccent = Record<ResolvedThemeMode, string>;
/** The tokens a custom hue sets in one mode, as HSL channels. */
export type CustomAccentTokens = { primary: string; foreground: string; ring: string };

export const DEFAULT_THEME_PRESET: ThemePreset = "anthropic";
export const DEFAULT_THEME_PALETTE: ThemePalette = "original";
/**
 * Each preset's accents in display order, taken from the design source the
 * preset follows (see the Visual Direction section of docs/development/design.md).
 * The `--primary` values in styles.css match these, so a swatch shows the color
 * the theme applies.
 */
export const THEME_PRESET_OPTIONS = [
  {
    value: "anthropic",
    label: "Anthropic",
    accents: {
      original: { light: "15 57% 43%", dark: "19 76% 70%" },
      blue: { light: "210 49% 42%", dark: "210 55% 70%" },
      green: { light: "86 22% 36%", dark: "86 25% 64%" },
    },
    themeColor: { light: "#f7f3ed", dark: "#1a1715" },
  },
  {
    value: "openai",
    label: "OpenAI",
    accents: {
      original: { light: "160 84% 28%", dark: "160 55% 60%" },
      blue: { light: "209 100% 50%", dark: "209 100% 50%" },
      purple: { light: "264 91% 64%", dark: "264 91% 64%" },
      orange: { light: "21 94% 46%", dark: "21 94% 46%" },
    },
    themeColor: { light: "#fafafa", dark: "#141414" },
  },
  {
    value: "apple",
    label: "Apple",
    accents: {
      original: { light: "208 100% 50%", dark: "206 100% 50%" },
      purple: { light: "293 74% 53%", dark: "293 88% 58%" },
      pink: { light: "349 100% 59%", dark: "348 100% 61%" },
      orange: { light: "28 100% 58%", dark: "28 100% 59%" },
    },
    themeColor: { light: "#f2f2f7", dark: "#111112" },
  },
  {
    value: "google-md",
    label: "Google MD",
    accents: {
      original: { light: "212 100% 38%", dark: "221 100% 84%" },
      green: { light: "143 100% 22%", dark: "129 60% 66%" },
      purple: { light: "273 73% 49%", dark: "273 100% 86%" },
      orange: { light: "28 100% 30%", dark: "23 100% 77%" },
    },
    themeColor: { light: "#f8fafd", dark: "#121316" },
  },
] as const satisfies ReadonlyArray<{
  value: ThemePreset;
  label: string;
  accents: { original: ThemeAccent } & Partial<Record<ThemePalette, ThemeAccent>>;
  themeColor: Record<ResolvedThemeMode, string>;
}>;
const THEME_PALETTE_LABELS: Record<ThemePalette, string> = {
  original: "Original",
  green: "Green",
  blue: "Blue",
  purple: "Purple",
  pink: "Pink",
  orange: "Orange",
  custom: "Custom",
};
const THEME_PALETTES = Object.keys(THEME_PALETTE_LABELS) as ThemePalette[];

/**
 * How a preset turns a custom hue into its accent in one mode, following the
 * rule its own accents use. The accent keeps the preset's saturation and
 * lightness, and moves its lightness away from the text on it only as far as
 * that text needs to reach `minContrast`.
 */
type CustomAccentRule = {
  saturation: number;
  lightness: number;
  /** Text on the accent: white, or a dark tone of the accent's own hue. */
  foreground: { saturation: number; lightness: number };
  minContrast: number;
  /** How much lighter the focus ring is than the accent. */
  ringLift: number;
};
const WHITE_TEXT = { saturation: 0, lightness: 100 };
const CUSTOM_ACCENT_RULES: Record<ThemePreset, Record<ResolvedThemeMode, CustomAccentRule>> = {
  // The brand's muted accents: white text in light mode, a dark tone in dark mode.
  anthropic: {
    light: { saturation: 52, lightness: 42, foreground: WHITE_TEXT, minContrast: 4.5, ringLift: 8 },
    dark: {
      saturation: 60,
      lightness: 70,
      foreground: { saturation: 42, lightness: 12 },
      minContrast: 4.5,
      ringLift: 0,
    },
  },
  // Solid accent roles: one value in both modes with white text.
  openai: {
    light: { saturation: 90, lightness: 48, foreground: WHITE_TEXT, minContrast: 4.5, ringLift: 0 },
    dark: { saturation: 90, lightness: 48, foreground: WHITE_TEXT, minContrast: 4.5, ringLift: 0 },
  },
  // Vivid system colors with white text, a little brighter in dark mode.
  apple: {
    light: { saturation: 100, lightness: 52, foreground: WHITE_TEXT, minContrast: 3, ringLift: 0 },
    dark: { saturation: 100, lightness: 56, foreground: WHITE_TEXT, minContrast: 3, ringLift: 0 },
  },
  // Material 3 tones: a dark tone with white text, a light tone with dark text.
  "google-md": {
    light: { saturation: 90, lightness: 38, foreground: WHITE_TEXT, minContrast: 4.5, ringLift: 10 },
    dark: {
      saturation: 90,
      lightness: 80,
      foreground: { saturation: 100, lightness: 18 },
      minContrast: 4.5,
      ringLift: 0,
    },
  },
};
/** The custom-accent properties styles.css reads while the Custom palette is selected. */
const CUSTOM_ACCENT_PROPERTIES = {
  light: {
    primary: "--custom-primary-light",
    foreground: "--custom-primary-foreground-light",
    ring: "--custom-ring-light",
  },
  dark: {
    primary: "--custom-primary-dark",
    foreground: "--custom-primary-foreground-dark",
    ring: "--custom-ring-dark",
  },
} as const satisfies Record<ResolvedThemeMode, Record<keyof CustomAccentTokens, string>>;
/** Stored values from the former shared palettes and the hue that replaces each. */
const FORMER_THEME_PALETTES = new Map<string, ThemePalette>([
  ["graphite", "original"],
  ["cobalt", "blue"],
  ["iris", "purple"],
]);

const THEME_STORAGE_KEY = deviceKey("kikoto:theme");
const THEME_PRESET_STORAGE_KEY = deviceKey("kikoto:theme-preset");
const THEME_PALETTE_STORAGE_KEY = deviceKey("kikoto:theme-palette");
const THEME_HUE_STORAGE_KEY = deviceKey("kikoto:theme-hue");
/**
 * The tokens of the selected hue for the selected preset, kept so
 * theme-bootstrap.js can apply the Custom palette before the first paint
 * without its own copy of the rules above.
 */
const THEME_CUSTOM_ACCENT_STORAGE_KEY = deviceKey("kikoto:theme-custom-accent");
export const THEME_CHANGE_EVENT = "kikoto:theme-change";
export const THEME_PRESET_CHANGE_EVENT = "kikoto:theme-preset-change";
export const THEME_PALETTE_CHANGE_EVENT = "kikoto:theme-palette-change";
export const THEME_HUE_CHANGE_EVENT = "kikoto:theme-hue-change";
const darkModeQuery = "(prefers-color-scheme: dark)";

export function getStoredThemeMode(): ThemeMode {
  const value = localStore.read(THEME_STORAGE_KEY);
  return value === "light" || value === "dark" || value === "system" ? value : "system";
}

export function storeThemeMode(mode: ThemeMode) {
  localStore.write(THEME_STORAGE_KEY, mode);
  window.dispatchEvent(new CustomEvent<ThemeMode>(THEME_CHANGE_EVENT, { detail: mode }));
}

export function getStoredThemePreset(): ThemePreset {
  const value = localStore.read(THEME_PRESET_STORAGE_KEY);
  if (value === "claude") return "anthropic";
  return isThemePreset(value) ? value : DEFAULT_THEME_PRESET;
}

export function storeThemePreset(preset: ThemePreset) {
  localStore.write(THEME_PRESET_STORAGE_KEY, preset);
  window.dispatchEvent(new CustomEvent<ThemePreset>(THEME_PRESET_CHANGE_EVENT, { detail: preset }));
}

export function getStoredThemePalette(): ThemePalette {
  const value = localStore.read(THEME_PALETTE_STORAGE_KEY);
  if (isThemePalette(value)) return value;
  return FORMER_THEME_PALETTES.get(value ?? "") ?? DEFAULT_THEME_PALETTE;
}

export function storeThemePalette(palette: ThemePalette) {
  localStore.write(THEME_PALETTE_STORAGE_KEY, palette);
  window.dispatchEvent(new CustomEvent<ThemePalette>(THEME_PALETTE_CHANGE_EVENT, { detail: palette }));
}

/** The chosen custom hue, or null before one is chosen. */
export function getStoredThemeHue(): number | null {
  const value = localStore.read(THEME_HUE_STORAGE_KEY);
  if (value === null || !/^\d{1,3}$/.test(value)) return null;
  const hue = Number(value);
  return hue < 360 ? hue : null;
}

export function storeThemeHue(hue: number) {
  const normalized = normalizeHue(hue);
  localStore.write(THEME_HUE_STORAGE_KEY, String(normalized));
  window.dispatchEvent(new CustomEvent<number>(THEME_HUE_CHANGE_EVENT, { detail: normalized }));
}

export function systemPrefersDark() {
  return window.matchMedia(darkModeQuery).matches;
}

export function resolvedThemeMode(mode: ThemeMode): ResolvedThemeMode {
  return mode === "system" ? (systemPrefersDark() ? "dark" : "light") : mode;
}

export function applyThemeMode(mode: ThemeMode) {
  const resolved = resolvedThemeMode(mode);
  document.documentElement.classList.toggle("dark", resolved === "dark");
  updateThemeColor(resolved, getStoredThemePreset());
}

export function applyThemePreset(preset: ThemePreset) {
  document.documentElement.dataset.themePreset = preset;
  delete document.documentElement.dataset.themeAccent;
  updateThemeColor(resolvedThemeMode(getStoredThemeMode()), preset);
}

export function applyThemePalette(palette: ThemePalette) {
  document.documentElement.dataset.themePalette = palette;
  delete document.documentElement.dataset.themeAccent;
}

/**
 * Sets the custom-accent properties the Custom palette reads, for both modes,
 * so a mode change needs no script. `hue` null uses the preset's Original hue.
 */
export function applyThemeHue(preset: ThemePreset, hue: number | null) {
  const accent = customAccent(preset, hue ?? originalHue(preset));
  const style = document.documentElement.style;
  for (const mode of ["light", "dark"] as const) {
    for (const token of ["primary", "foreground", "ring"] as const) {
      style.setProperty(CUSTOM_ACCENT_PROPERTIES[mode][token], accent[mode][token]);
    }
  }
  localStore.write(THEME_CUSTOM_ACCENT_STORAGE_KEY, JSON.stringify({ preset, ...accent }));
}

export function initializeStoredTheme() {
  const preset = getStoredThemePreset();
  applyThemePreset(preset);
  applyThemeHue(preset, getStoredThemeHue());
  applyThemePalette(getStoredThemePalette());
  applyThemeMode(getStoredThemeMode());
}

export function watchSystemTheme(onChange: () => void) {
  const media = window.matchMedia(darkModeQuery);
  media.addEventListener("change", onChange);
  return () => media.removeEventListener("change", onChange);
}

export function themeColorFor(preset: ThemePreset, mode: ResolvedThemeMode) {
  return THEME_PRESET_OPTIONS.find((option) => option.value === preset)?.themeColor[mode] ?? "#f7f3ed";
}

export function themePresetLabel(preset: ThemePreset) {
  return THEME_PRESET_OPTIONS.find((option) => option.value === preset)?.label ?? "Anthropic";
}

export function themePaletteLabel(palette: ThemePalette) {
  return THEME_PALETTE_LABELS[palette];
}

/** The palettes a preset offers, Original first, with each one's light and dark accent. */
export function themePaletteOptions(preset: ThemePreset): Array<{ value: ThemePalette; accent: ThemeAccent }> {
  const accents: Partial<Record<ThemePalette, ThemeAccent>> = presetOption(preset).accents;
  return (Object.keys(accents) as ThemePalette[]).map((value) => ({ value, accent: accents[value]! }));
}

/**
 * The palette a preset shows. A stored hue the preset does not offer falls back
 * to Original, so switching back to a preset that offers it restores it.
 */
export function resolveThemePalette(preset: ThemePreset, palette: ThemePalette): ThemePalette {
  return palette === "custom" || palette in presetOption(preset).accents ? palette : "original";
}

/** The hue of a preset's Original accent in light mode, where Custom starts. */
export function originalHue(preset: ThemePreset) {
  return Number.parseInt(presetOption(preset).accents.original.light, 10);
}

/** The accent a preset makes of `hue` in each mode, by its custom-accent rule. */
export function customAccent(preset: ThemePreset, hue: number): Record<ResolvedThemeMode, CustomAccentTokens> {
  const rules = CUSTOM_ACCENT_RULES[preset] ?? CUSTOM_ACCENT_RULES[DEFAULT_THEME_PRESET];
  const h = normalizeHue(hue);
  return { light: customAccentTokens(h, rules.light), dark: customAccentTokens(h, rules.dark) };
}

/** The WCAG contrast ratio of two colors given as HSL channels, such as `"15 57% 43%"`. */
export function hslContrast(first: string, second: string) {
  const a = relativeLuminance(parseHslChannels(first));
  const b = relativeLuminance(parseHslChannels(second));
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
}

function customAccentTokens(hue: number, rule: CustomAccentRule): CustomAccentTokens {
  const foreground = hslChannels(hue, rule.foreground.saturation, rule.foreground.lightness);
  // White text darkens the accent; dark text lightens it. Lightness moves luminance
  // one way only, so the first step that reaches the contrast is the nearest.
  const step = rule.foreground.lightness >= 50 ? -1 : 1;
  let lightness = rule.lightness;
  while (
    lightness > 0 &&
    lightness < 100 &&
    hslContrast(hslChannels(hue, rule.saturation, lightness), foreground) < rule.minContrast
  ) {
    lightness += step;
  }
  return {
    primary: hslChannels(hue, rule.saturation, lightness),
    foreground,
    ring: hslChannels(hue, rule.saturation, Math.min(100, lightness + rule.ringLift)),
  };
}

function hslChannels(hue: number, saturation: number, lightness: number) {
  return `${hue} ${saturation}% ${lightness}%`;
}

function parseHslChannels(value: string): [number, number, number] {
  const [hue = 0, saturation = 0, lightness = 0] = value
    .trim()
    .split(/\s+/)
    .map((part) => Number.parseFloat(part));
  return [hue, saturation / 100, lightness / 100];
}

function relativeLuminance([hue, saturation, lightness]: [number, number, number]) {
  const chroma = saturation * Math.min(lightness, 1 - lightness);
  const channel = (offset: number) => {
    const k = (offset + hue / 30) % 12;
    const value = lightness - chroma * Math.max(-1, Math.min(k - 3, 9 - k, 1));
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(0) + 0.7152 * channel(8) + 0.0722 * channel(4);
}

function normalizeHue(hue: number) {
  const rounded = Math.round(Number.isFinite(hue) ? hue : 0) % 360;
  return rounded < 0 ? rounded + 360 : rounded;
}

function presetOption(preset: ThemePreset) {
  return THEME_PRESET_OPTIONS.find((option) => option.value === preset) ?? THEME_PRESET_OPTIONS[0];
}

function isThemePreset(value: string | null): value is ThemePreset {
  return value === "anthropic" || value === "openai" || value === "apple" || value === "google-md";
}

function isThemePalette(value: string | null): value is ThemePalette {
  return (THEME_PALETTES as readonly (string | null)[]).includes(value);
}

function updateThemeColor(mode: ResolvedThemeMode, preset: ThemePreset) {
  document
    .querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    ?.setAttribute("content", themeColorFor(preset, mode));
}
