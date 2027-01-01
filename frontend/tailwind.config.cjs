/** @type {import('tailwindcss').Config} */
module.exports = {
  darkMode: ["class"],
  future: {
    hoverOnlyWhenSupported: true,
  },
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        border: "hsl(var(--border) / <alpha-value>)",
        input: "hsl(var(--input) / <alpha-value>)",
        ring: "hsl(var(--ring) / <alpha-value>)",
        background: "hsl(var(--background) / <alpha-value>)",
        foreground: "hsl(var(--foreground) / <alpha-value>)",
        primary: {
          DEFAULT: "hsl(var(--primary) / <alpha-value>)",
          foreground: "hsl(var(--primary-foreground) / <alpha-value>)",
        },
        secondary: {
          DEFAULT: "hsl(var(--secondary) / <alpha-value>)",
          foreground: "hsl(var(--secondary-foreground) / <alpha-value>)",
        },
        muted: {
          DEFAULT: "hsl(var(--muted) / <alpha-value>)",
          foreground: "hsl(var(--muted-foreground) / <alpha-value>)",
        },
        accent: {
          DEFAULT: "hsl(var(--accent) / <alpha-value>)",
          foreground: "hsl(var(--accent-foreground) / <alpha-value>)",
        },
        destructive: {
          DEFAULT: "hsl(var(--destructive) / <alpha-value>)",
          foreground: "hsl(var(--destructive-foreground) / <alpha-value>)",
        },
        success: {
          DEFAULT: "hsl(var(--success) / <alpha-value>)",
          foreground: "hsl(var(--success-foreground) / <alpha-value>)",
          surface: "hsl(var(--success) / calc(<alpha-value> * 0.12))",
          border: "hsl(var(--success-border) / <alpha-value>)",
        },
        warning: {
          DEFAULT: "hsl(var(--warning) / <alpha-value>)",
          foreground: "hsl(var(--warning-foreground) / <alpha-value>)",
          surface: "hsl(var(--warning) / calc(<alpha-value> * 0.12))",
          border: "hsl(var(--warning-border) / <alpha-value>)",
        },
        // Info is a strength of the primary color, so notices, running work, and pending edits
        // follow the preset and palette. Its text leans toward the foreground, which keeps a light
        // accent readable on a light page and a dark accent readable on a dark one.
        info: {
          DEFAULT: "hsl(var(--primary) / <alpha-value>)",
          foreground:
            "color-mix(in oklab, hsl(var(--primary) / <alpha-value>) 62%, hsl(var(--foreground) / <alpha-value>))",
          surface: "hsl(var(--primary) / calc(<alpha-value> * 0.08))",
          border: "hsl(var(--primary) / calc(<alpha-value> * 0.35))",
        },
        error: {
          DEFAULT: "hsl(var(--error) / <alpha-value>)",
          foreground: "hsl(var(--error-foreground) / <alpha-value>)",
          surface: "hsl(var(--error) / calc(<alpha-value> * 0.12))",
          border: "hsl(var(--error-border) / <alpha-value>)",
        },
        // What a file workspace pane may do: the edited folder, another local folder, a read-only
        // remote. Each is a strength of the primary color, from full for the edited folder to faint
        // for a remote, so the places follow the preset and palette.
        place: Object.fromEntries(
          [
            ["target", { band: 1, surface: 0.08, border: 0.4, text: "--primary" }],
            ["local", { band: 0.5, surface: 0.045, border: 0.26, text: "--primary" }],
            ["remote", { band: 0.22, surface: 0.025, border: 0.18, text: "--muted-foreground" }],
          ].map(([role, strength]) => [
            role,
            {
              DEFAULT: `hsl(var(--primary) / calc(<alpha-value> * ${strength.band}))`,
              foreground: `hsl(var(${strength.text}) / <alpha-value>)`,
              surface: `hsl(var(--primary) / calc(<alpha-value> * ${strength.surface}))`,
              border: `hsl(var(--primary) / calc(<alpha-value> * ${strength.border}))`,
            },
          ]),
        ),
        card: {
          DEFAULT: "hsl(var(--card) / <alpha-value>)",
          foreground: "hsl(var(--card-foreground) / <alpha-value>)",
        },
        // The darkening behind dialogs, and behind controls laid over video.
        scrim: "hsl(var(--scrim) / <alpha-value>)",
        // Translucent highlights for the frosted player surfaces.
        "glass-border": "var(--glass-border)",
        "glass-border-strong": "var(--glass-border-strong)",
        "glass-fill": "var(--glass-fill)",
        "glass-fill-strong": "var(--glass-fill-strong)",
        "glass-hover": "var(--glass-hover)",
        "glass-active": "var(--glass-active)",
        popover: {
          DEFAULT: "hsl(var(--popover) / <alpha-value>)",
          foreground: "hsl(var(--popover-foreground) / <alpha-value>)",
        },
      },
      borderRadius: {
        lg: "var(--radius)",
        md: "calc(var(--radius) - 2px)",
        sm: "calc(var(--radius) - 4px)",
      },
      boxShadow: {
        sm: "var(--shadow-sm)",
        DEFAULT: "var(--shadow-md)",
        md: "var(--shadow-md)",
        lg: "var(--shadow-lg)",
        xl: "var(--shadow-xl)",
        "2xl": "var(--shadow-2xl)",
      },
      transitionDuration: {
        DEFAULT: "calc(150ms * var(--motion-scale))",
        100: "calc(100ms * var(--motion-scale))",
        150: "calc(150ms * var(--motion-scale))",
        200: "calc(200ms * var(--motion-scale))",
        300: "calc(300ms * var(--motion-scale))",
        500: "calc(500ms * var(--motion-scale))",
      },
      fontSize: {
        "2xs": "0.6875rem",
        "3xs": "0.625rem",
      },
      // Shared stacking scale. Values match the historical page-local layers so
      // existing stacking order is preserved while call sites use names.
      zIndex: {
        overlay: "50",
        "overlay-nested": "60",
        sheet: "70",
        "overlay-top": "80",
        toast: "80",
        system: "90",
      },
      opacity: {
        15: "0.15",
        35: "0.35",
        45: "0.45",
        55: "0.55",
        62: "0.62",
        72: "0.72",
        78: "0.78",
        82: "0.82",
      },
    },
  },
  plugins: [require("tailwindcss-animate")],
};
