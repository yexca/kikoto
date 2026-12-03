(() => {
  const storedMode = localStorage.getItem("kikoto:theme");
  const mode = storedMode === "light" || storedMode === "dark" || storedMode === "system" ? storedMode : "system";
  const storedPreset = localStorage.getItem("kikoto:theme-preset");
  const preset =
    storedPreset === "claude"
      ? "anthropic"
      : storedPreset === "anthropic" ||
          storedPreset === "openai" ||
          storedPreset === "apple" ||
          storedPreset === "google-md"
        ? storedPreset
        : "anthropic";
  const storedPalette = localStorage.getItem("kikoto:theme-palette");
  const formerPalettes = { graphite: "original", cobalt: "blue", iris: "purple" };
  const palettes = ["original", "green", "blue", "purple", "pink", "orange", "custom"];
  let palette = palettes.includes(storedPalette)
    ? storedPalette
    : Object.prototype.hasOwnProperty.call(formerPalettes, storedPalette)
      ? formerPalettes[storedPalette]
      : "original";
  // Custom uses the tokens theme.ts kept for this preset; without them it shows
  // Original until the app derives them.
  if (palette === "custom" && !applyCustomAccent()) palette = "original";
  const dark = mode === "dark" || (mode === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.classList.toggle("dark", dark);
  document.documentElement.dataset.themePreset = preset;
  document.documentElement.dataset.themePalette = palette;
  const themeColors = {
    anthropic: { light: "#f7f3ed", dark: "#1a1715" },
    openai: { light: "#fafafa", dark: "#141414" },
    apple: { light: "#f2f2f7", dark: "#111112" },
    "google-md": { light: "#f8fafd", dark: "#121316" },
  };
  document.querySelector('meta[name="theme-color"]').content = themeColors[preset][dark ? "dark" : "light"];

  function applyCustomAccent() {
    let accent;
    try {
      accent = JSON.parse(localStorage.getItem("kikoto:theme-custom-accent") || "null");
    } catch {
      return false;
    }
    if (!accent || accent.preset !== preset) return false;
    const channels = /^\d{1,3} \d{1,3}% \d{1,3}%$/;
    const properties = [];
    for (const colorMode of ["light", "dark"]) {
      const tokens = accent[colorMode];
      if (!tokens) return false;
      for (const [token, name] of [
        ["primary", `--custom-primary-${colorMode}`],
        ["foreground", `--custom-primary-foreground-${colorMode}`],
        ["ring", `--custom-ring-${colorMode}`],
      ]) {
        if (typeof tokens[token] !== "string" || !channels.test(tokens[token])) return false;
        properties.push([name, tokens[token]]);
      }
    }
    for (const [name, value] of properties) document.documentElement.style.setProperty(name, value);
    return true;
  }
})();
