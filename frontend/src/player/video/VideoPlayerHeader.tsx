import { X } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { MediaOverlayTitle } from "@/components/media-overlay";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/tailwindClassNames";

import { videoCollapseZone } from "./useVideoCollapseDrag";
import { useVideoPlayerFrame } from "./VideoPlayerFrame";

/** Something to do with the video that plays, such as playing its sound: an icon over the picture, a labeled button below it. */
export type VideoPlayerAction = {
  key: string;
  label: string;
  icon: ReactNode;
  /** Whether a toggle is on; absent for an action that is not one. */
  pressed?: boolean;
  onSelect: () => void;
};

export function VideoPlayerCloseButton() {
  const { t } = useTranslation();
  const { close } = useVideoPlayerFrame();
  return (
    <Button
      variant="ghost"
      size="icon"
      className="h-11 w-11"
      aria-label={t("videoPlayback.closePlayer")}
      onClick={close}
    >
      <X className="h-5 w-5" />
    </Button>
  );
}

/**
 * The bar above the picture of a phone held upright: close, a handle that
 * collapses the video into the Compact bar as pulling the player down does,
 * with the video's place in its list under it, and then `children`.
 */
export function VideoPlayerBar({ position, children }: { position?: string; children?: ReactNode }) {
  const { t } = useTranslation();
  const { collapse } = useVideoPlayerFrame();
  return (
    <div {...videoCollapseZone} className="flex shrink-0 touch-pan-x touch-pinch-zoom items-center gap-1 px-2">
      <VideoPlayerCloseButton />
      <div className="relative flex h-11 min-w-0 flex-1 flex-col items-center justify-center gap-1.5">
        <button
          type="button"
          className="absolute inset-0 rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
          aria-label={t("player.collapse")}
          title={t("player.collapse")}
          onClick={collapse}
        />
        <span aria-hidden="true" className="pointer-events-none h-[5px] w-9 rounded-full bg-foreground/30" />
        {position && (
          <p className="pointer-events-none max-w-full truncate text-xs leading-none tabular-nums text-muted-foreground">
            {position}
          </p>
        )}
      </div>
      {children ?? <span className="w-11" />}
    </div>
  );
}

/**
 * The header over the picture of a full-screen video player: close, the title
 * with the video's place in its list (selecting a long title shows all of it),
 * the caller's actions as icons, and then `children`. It fades with the
 * controls, except while there is nothing to play.
 */
export function VideoPlayerHeader({
  title,
  position,
  actions,
  children,
}: {
  title: string;
  /** The video's place in the list it steps through; absent while it is unknown or the video is alone. */
  position?: string;
  actions: readonly VideoPlayerAction[];
  children?: ReactNode;
}) {
  const { fullscreen } = useVideoPlayerFrame();
  return (
    <div
      className={cn(
        "flex items-center gap-1 px-2 py-2 sm:gap-2 sm:px-4",
        // Outside fullscreen the overlay keeps clear of the screen's cutouts itself.
        fullscreen &&
          "pl-[max(0.5rem,var(--safe-area-left))] pr-[max(0.5rem,var(--safe-area-right))] pt-[max(0.5rem,var(--safe-area-top))]",
      )}
    >
      <VideoPlayerCloseButton />
      <MediaOverlayTitle title={title} detail={position} />
      {actions.map((action) => (
        <Button
          key={action.key}
          variant="ghost"
          size="icon"
          className="h-11 w-11 [&>svg]:h-5 [&>svg]:w-5"
          aria-label={action.label}
          aria-pressed={action.pressed}
          title={action.label}
          onClick={action.onSelect}
        >
          {action.icon}
        </Button>
      ))}
      {children}
    </div>
  );
}
