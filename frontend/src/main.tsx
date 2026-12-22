import React from "react";
import ReactDOM from "react-dom/client";
// Before App, so the startup language is requested ahead of the current page's chunks.
import { renderInStartupLocale } from "@/i18n/startup";
import { App } from "@/app/App";
import { MobileServerGate } from "@/app/MobileServerGate";
import { ToastProvider } from "@/components/ui/toast";
import { PWAServiceWorker } from "@/app/PWAServiceWorker";
import { initializeStoredTheme } from "@/app/theme";
import { trackChunkLoadErrors } from "@/lib/chunkLoadError";
import { trackFocusOrigin } from "@/lib/shortcutFocus";
import { LocaleProvider } from "@/i18n/LocaleProvider";
import "./styles.css";

initializeStoredTheme();
trackChunkLoadErrors();
trackFocusOrigin();

renderInStartupLocale(() => {
  ReactDOM.createRoot(document.getElementById("root")!).render(
    <React.StrictMode>
      <LocaleProvider>
        <ToastProvider>
          <MobileServerGate>
            <PWAServiceWorker />
            <App />
          </MobileServerGate>
        </ToastProvider>
      </LocaleProvider>
    </React.StrictMode>,
  );
});
