import { ListVideo, Play } from "lucide-react";
import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/tailwindClassNames";

export type VideoPlaylistItem = {
  key: string;
  title: string;
  /** A muted second line, such as the video's length. */
  detail?: string;
  /** A picture of the video; without one the row shows its number. */
  picture?: ReactNode;
};

/** The videos a player steps through. */
export type VideoPlaylist = {
  items: readonly VideoPlaylistItem[];
  current: string;
  onSelect: (key: string) => void;
  /** Reads the rest of a list whose later pages are not read yet. */
  more?: ReactNode;
};

/** The rows of a playlist, opened with the current video in view. */
export function VideoPlaylistRows({ items, current, onSelect, more }: VideoPlaylist) {
  const { t } = useTranslation();
  const currentRef = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    // Not returned: some browsers answer with a promise, which is no cleanup.
    currentRef.current?.scrollIntoView({ block: "nearest" });
  }, []);
  return (
    <>
      <ul aria-label={t("videoPlayback.playlist")}>
        {items.map((item, index) => {
          const playing = item.key === current;
          return (
            <li key={item.key}>
              <button
                ref={playing ? currentRef : undefined}
                type="button"
                aria-current={playing || undefined}
                className={cn(
                  "flex w-full items-center gap-3 rounded-lg p-1.5 text-left outline-none hover:bg-foreground/[0.06] focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
                  playing && "bg-foreground/10",
                )}
                onClick={() => {
                  if (!playing) onSelect(item.key);
                }}
              >
                {item.picture ?? (
                  <span
                    className="grid h-9 w-9 shrink-0 place-items-center rounded-md bg-foreground/10 text-sm tabular-nums text-muted-foreground"
                    aria-hidden="true"
                  >
                    {playing ? <Play className="h-4 w-4 text-primary" fill="currentColor" /> : index + 1}
                  </span>
                )}
                <span className="min-w-0 flex-1">
                  <span
                    className={cn(
                      "line-clamp-2 break-words text-sm leading-snug [overflow-wrap:anywhere]",
                      playing && "font-medium",
                    )}
                  >
                    {item.title}
                  </span>
                  <span className="block text-xs tabular-nums text-muted-foreground">
                    {[item.detail, playing && t("videoPlayback.nowPlaying")].filter(Boolean).join(" · ")}
                  </span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
      {more}
    </>
  );
}

/** The playlist behind a header button, for a layout where the picture takes the whole player. */
export function VideoPlaylistButton({ playlist, container }: { playlist: VideoPlaylist; container: Element | null }) {
  const { t } = useTranslation();
  const buttonRef = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const label = t("videoPlayback.playlist");
  return (
    <>
      <Button
        ref={buttonRef}
        variant="ghost"
        size="icon"
        className="h-11 w-11"
        aria-label={label}
        title={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
      >
        <ListVideo className="h-5 w-5" />
      </Button>
      <AnchoredPopover
        open={open}
        anchorRef={buttonRef}
        ariaLabel={label}
        align="end"
        onOpenChange={setOpen}
        container={container}
        className="w-[min(22rem,calc(100vw-1.5rem))] p-1.5"
        zIndex={70}
      >
        <VideoPlaylistRows {...playlist} />
      </AnchoredPopover>
    </>
  );
}
