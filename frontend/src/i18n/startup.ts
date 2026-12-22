import i18n, { ensureUiLocale, readAnonymousUiLocale, resolveUiLocale } from "@/i18n";

/** How long startup waits for a deferred language before opening in English. */
export const STARTUP_LOCALE_TIMEOUT_MS = 5000;

// Requested as soon as this module is evaluated. main.tsx imports it before
// App, whose own evaluation requests the current page's chunks: behind those,
// the language would wait for a free connection and hold back the first render.
const startupLocale = resolveUiLocale(readAnonymousUiLocale());
const startupLoad = startupLocale === "en" ? null : ensureUiLocale(startupLocale);

/**
 * Calls `render` once the startup language is ready. English renders
 * synchronously. A deferred language that fails or outlasts
 * `STARTUP_LOCALE_TIMEOUT_MS` renders in English, and LocaleProvider switches
 * to it if it still arrives.
 */
export function renderInStartupLocale(render: () => void) {
  if (!startupLoad) {
    render();
    return;
  }
  let rendered = false;
  const renderOnce = () => {
    if (rendered) return;
    rendered = true;
    globalThis.clearTimeout(timer);
    render();
  };
  const timer = globalThis.setTimeout(renderOnce, STARTUP_LOCALE_TIMEOUT_MS);
  void startupLoad
    .then(async () => {
      // After the timeout the language belongs to LocaleProvider, where the user may have chosen another.
      if (!rendered) await i18n.changeLanguage(startupLocale);
    })
    .then(renderOnce, renderOnce);
}
