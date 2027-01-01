import { CircleAlert, Clock, Loader2, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import type { RemoteCardMetadata } from "@/lib/api";

/**
 * What a source tab says while the server still fills the cards of the page
 * shown, so a card that shows only its folder name is read as on its way or
 * failed rather than as all there is. `stalled` means no card arrived for a
 * while, so the page stopped asking while cards were still pending. Nothing shows once every card is filled.
 */
export function RemoteCardMetadataNotice({
  state,
  stalled,
  onRetry,
}: {
  state: RemoteCardMetadata | undefined;
  stalled: boolean;
  onRetry: () => void;
}) {
  const { t, i18n } = useTranslation();
  if (!state || (state.pending === 0 && state.failed === 0)) return null;
  const working = state.pending > 0;
  const paused = !working && state.retryAt !== undefined;
  const text = working
    ? t("library.cardMetadataPending", { count: state.pending })
    : paused
      ? t("library.cardMetadataPaused", {
          count: state.failed,
          time: new Date(state.retryAt ?? 0).toLocaleTimeString(i18n.language, {
            hour: "2-digit",
            minute: "2-digit",
          }),
        })
      : t("library.cardMetadataFailed", { count: state.failed });
  const Icon = working ? Loader2 : paused ? Clock : CircleAlert;
  // While the provider limits requests the page asks again by itself when the pause ends.
  const retryable = working ? stalled : !paused;
  return (
    <Notice
      role="status"
      tone={working ? "info" : "warning"}
      icon={Icon}
      spin={working && !stalled}
      action={
        retryable && (
          <Button variant="outline" size="sm" className="shrink-0" onClick={onRetry}>
            <RefreshCw className="h-4 w-4" aria-hidden="true" />
            {t("library.retryRemoteSource")}
          </Button>
        )
      }
    >
      {text}
    </Notice>
  );
}
