import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

import "@/i18n";
import { AppearanceControls } from "@/app/AppearanceControls";

describe("AppearanceControls", () => {
  it("labels mode, style, and color as separate appearance groups without language choices", () => {
    const rendered = renderToStaticMarkup(
      <AppearanceControls
        mode="system"
        preset="anthropic"
        palette="original"
        hue={null}
        onModeChange={vi.fn()}
        onPresetChange={vi.fn()}
        onPaletteChange={vi.fn()}
        onHueChange={vi.fn()}
      />,
    );

    const groups = [...rendered.matchAll(/role="group" aria-label="([^"]+)"/g)].map((match) => match[1]);
    expect(groups).toEqual(["Mode", "Style", "Color"]);
    expect(rendered).not.toContain("UI language");
    expect(rendered).not.toContain('role="combobox"');
  });

  it("offers each mode as a tab and marks the current one", () => {
    const rendered = renderToStaticMarkup(
      <AppearanceControls
        mode="dark"
        preset="anthropic"
        palette="original"
        hue={null}
        onModeChange={vi.fn()}
        onPresetChange={vi.fn()}
        onPaletteChange={vi.fn()}
        onHueChange={vi.fn()}
      />,
    );

    const modes = [
      ...rendered.matchAll(/role="radio" aria-checked="(true|false)"[^>]*>.*?<span[^>]*>([^<]+)<\/span>/g),
    ].map((match) => [match[2], match[1]]);
    expect(modes).toEqual([
      ["Light", "false"],
      ["Dark", "true"],
      ["System", "false"],
    ]);
  });

  it("offers a hue slider only while Custom is the color", () => {
    const render = (palette: "original" | "custom") =>
      renderToStaticMarkup(
        <AppearanceControls
          mode="light"
          preset="apple"
          palette={palette}
          hue={140}
          onModeChange={vi.fn()}
          onPresetChange={vi.fn()}
          onPaletteChange={vi.fn()}
          onHueChange={vi.fn()}
        />,
      );

    expect(render("original")).toContain('aria-label="Custom" aria-pressed="false"');
    expect(render("original")).not.toContain('type="range"');
    const custom = render("custom");
    expect(custom).toContain('aria-label="Custom" aria-pressed="true"');
    const slider = /<input type="range"[^>]*>/.exec(custom)?.[0] ?? "";
    expect(slider).toContain('aria-label="Hue"');
    expect(slider).toContain('value="140"');
  });
});
