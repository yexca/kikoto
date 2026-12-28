import { Loader2 } from "lucide-react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";

/**
 * What a full-screen player shows over its stage: a failure with Retry, which
 * covers the stage, and the spinner while the source is prepared.
 */
export function VideoPlayerStatus({
  error,
  cause,
  loading,
  onRetry,
}: {
  error: string | null;
  /** The request that failed for want of a connection, which names that reason and tries again after an outage. */
  cause?: unknown;
  loading: boolean;
  onRetry: () => void;
}) {
  const { t } = useTranslation();
  if (error) {
    return (
      <FailureNotice
        className="absolute inset-0 rounded-none border-0 bg-black px-16"
        title={error}
        error={cause}
        onRetry={onRetry}
      />
    );
  }
  return (
    loading && (
      <Loader2
        className="absolute h-8 w-8 animate-spin text-muted-foreground"
        role="status"
        aria-label={t("videoPlayback.preparing")}
      />
    )
  );
}
