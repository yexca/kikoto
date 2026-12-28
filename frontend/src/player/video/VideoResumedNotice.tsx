import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { useStableCallback } from "@/hooks/useStableCallback";

import { formatVideoDuration } from "./videoControlsModel";

const noticeMilliseconds = 8000;

/**
 * One line that says where playback continued from and offers the beginning
 * instead. It leaves some seconds after playback starts, but not while the
 * pointer or the focus is on it. The caller places it.
 */
export function VideoResumedNotice({
  position,
  playing,
  onStartOver,
  onDismiss,
}: {
  position: number;
  /** Playback has started, so the time the notice stays counts. */
  playing: boolean;
  onStartOver: () => void;
  onDismiss: () => void;
}) {
  const { t } = useTranslation();
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const dismiss = useStableCallback(onDismiss);
  const counting = playing && !hovered && !focused;
  useEffect(() => {
    if (!counting) return;
    const timer = window.setTimeout(dismiss, noticeMilliseconds);
    return () => window.clearTimeout(timer);
  }, [counting, dismiss]);
  const text = t("videoPlayback.resumedFrom", { time: formatVideoDuration(position) });
  return (
    <div
      role="group"
      aria-label={text}
      className="flex min-h-11 max-w-full flex-wrap items-center justify-center gap-x-1 rounded-[1.375rem] bg-muted pl-4 pr-1.5 text-sm tabular-nums"
      onPointerEnter={(event) => event.pointerType === "mouse" && setHovered(true)}
      onPointerLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
    >
      <span>{text}</span>
      <Button
        variant="ghost"
        className="h-9 rounded-full px-3 text-primary hover:bg-foreground/10 hover:text-primary"
        onClick={onStartOver}
      >
        {t("videoPlayback.startOver")}
      </Button>
    </div>
  );
}
