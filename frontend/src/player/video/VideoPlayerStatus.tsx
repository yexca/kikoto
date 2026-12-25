import { Loader2 } from "lucide-react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { Button } from "@/components/ui/button";

import { formatVideoDuration } from "./videoControlsModel";

/**
 * What a full-screen player shows over its stage: a failure with Retry, which
 * covers the stage; the spinner while the source is prepared; and the question
 * whether to continue from a saved position.
 */
export function VideoPlayerStatus({
  error,
  cause,
  loading,
  resumePosition,
  onRetry,
  onResume,
  onStartOver,
}: {
  error: string | null;
  /** The request that failed for want of a connection, which names that reason and tries again after an outage. */
  cause?: unknown;
  loading: boolean;
  /** A saved position to offer, or null when the player does not ask. */
  resumePosition: number | null;
  onRetry: () => void;
  onResume: () => void;
  onStartOver: () => void;
}) {
  const { t } = useTranslation();
  if (error) {
    return (
      <FailureNotice
        className="absolute inset-0 rounded-none border-0 bg-black"
        title={error}
        error={cause}
        onRetry={onRetry}
      />
    );
  }
  const prompt =
    resumePosition === null ? null : t("videoPlayback.resumePrompt", { time: formatVideoDuration(resumePosition) });
  return (
    <>
      {loading && (
        <Loader2
          className="absolute h-8 w-8 animate-spin text-muted-foreground"
          role="status"
          aria-label={t("videoPlayback.preparing")}
        />
      )}
      {prompt && (
        <div className="absolute inset-x-0 bottom-6 flex justify-center px-4">
          <div
            role="group"
            aria-label={prompt}
            className="flex flex-wrap items-center justify-center gap-3 rounded-lg border bg-background/90 px-4 py-3 shadow-xl backdrop-blur"
          >
            <span className="text-sm font-medium">{prompt}</span>
            <div className="flex gap-2">
              <Button autoFocus onClick={onResume}>
                {t("videoPlayback.resume")}
              </Button>
              <Button variant="outline" onClick={onStartOver}>
                {t("videoPlayback.startOver")}
              </Button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
