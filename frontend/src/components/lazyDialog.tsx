import { type ComponentType, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { toastFromError, useToast } from "@/components/ui/toast";
import { useStableCallback } from "@/hooks/useStableCallback";
import { isChunkLoadError, reloadApp } from "@/lib/chunkLoadError";
import { startLoad } from "@/lib/effectScope";
import { preloadableComponent } from "@/lib/preloadableComponent";
import { reportUnansweredRequest } from "@/lib/serverReachability";

/**
 * A dialog whose chunk loads on demand. Render `Dialog` while the dialog is
 * open, exactly as the dialog itself. It mounts the dialog once its chunk is
 * ready, and at once when the chunk already loaded, so the open transition,
 * initial focus, and focus return are those of a statically imported dialog.
 *
 * A chunk that fails to load calls `close` with a toast instead of reaching
 * the page error boundary, so the page and playback stay. Opening the dialog
 * again retries it; after an update removed the chunk only a reload helps,
 * which the toast offers. A failed `preload` stays silent.
 */
export function lazyDialog<Props extends object>(
  load: () => Promise<ComponentType<Props>>,
  close: (props: Props) => void,
) {
  const dialog = preloadableComponent(load);

  function LazyDialog(props: Props) {
    const { t } = useTranslation();
    const toast = useToast();
    const [ready, setReady] = useState(dialog.isLoaded);
    const closeAfterLoadFailure = useStableCallback((error: unknown) => {
      if (isChunkLoadError(error)) {
        // The server is out of reach, or it no longer has the chunk. Asking it
        // holds the notice, which an outage makes moot.
        reportUnansweredRequest();
        toast.notify({
          kind: "error",
          message: t("failure.openDialog"),
          detail: t("notFound.staleVersionMessage"),
          actionLabel: t("notFound.reloadApp"),
          onAction: reloadApp,
          afterOutage: "drop",
        });
      } else {
        toast.notify(toastFromError(error, t("failure.openDialog")));
      }
      close(props);
    });

    useEffect(() => {
      if (ready) return;
      return startLoad(() => dialog.preload(), {
        onSuccess: () => setReady(true),
        onError: closeAfterLoadFailure,
      });
    }, [closeAfterLoadFailure, ready]);

    return ready ? <dialog.Component {...props} /> : null;
  }

  return { Dialog: LazyDialog, preload: () => void dialog.preload().catch(() => {}) };
}
