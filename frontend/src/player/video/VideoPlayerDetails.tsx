import { AudioWaveform } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { MediaOverlayTitle } from "@/components/media-overlay";
import { cn } from "@/lib/tailwindClassNames";
import { GlyphButton } from "@/player/mediaControls";

import { useVideoPlayerFrame } from "./VideoPlayerFrame";
import type { VideoPlayerAction } from "./VideoPlayerHeader";
import { VideoMenuButton, VideoMenuOptions } from "./VideoMenu";
import { type VideoPlaylist, VideoPlaylistRows } from "./VideoPlaylist";
import { type VideoAudioTrackControl, videoAudioTrackOptions } from "./VideoSettingsMenu";

const chip =
  "h-10 max-w-full gap-2 bg-foreground/10 px-3.5 text-sm hover:bg-foreground/15 active:scale-95 data-[selected]:bg-foreground/10 [&>svg]:h-4 [&>svg]:w-4 [&>svg]:shrink-0";

/**
 * What a phone held upright shows under the picture: the video's title and
 * where it is from, its actions with their names, and the folder's videos,
 * which scroll on their own and open with the current one in view.
 */
export function VideoPlayerDetails({
  title,
  meta,
  actions,
  audioTrack,
  playlist,
}: {
  title: string;
  /** Where the video is from, and its size. */
  meta?: string;
  actions: readonly VideoPlayerAction[];
  audioTrack?: VideoAudioTrackControl;
  playlist?: VideoPlaylist;
}) {
  const { t } = useTranslation();
  const { root } = useVideoPlayerFrame();
  const [tracksOpen, setTracksOpen] = useState(false);
  const track = audioTrack?.options.find((option) => option.key === audioTrack.value);
  return (
    <div className="app-scroll flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain pt-3">
      <div className="shrink-0 px-4">
        <MediaOverlayTitle title={title} detail={meta} lines={2} />
        {(actions.length > 0 || audioTrack) && (
          <div className="mt-3 flex flex-wrap gap-2">
            {actions.map((action) => (
              <GlyphButton
                key={action.key}
                className={cn(chip, action.pressed && "text-primary")}
                aria-pressed={action.pressed}
                onClick={action.onSelect}
              >
                {action.icon}
                {action.label}
              </GlyphButton>
            ))}
            {audioTrack && (
              <VideoMenuButton
                label={t("videoPlayback.audioTrack")}
                trigger={
                  <>
                    <AudioWaveform aria-hidden="true" />
                    <span className="truncate">{track?.label ?? t("videoPlayback.audioTrack")}</span>
                  </>
                }
                className={chip}
                disabled={audioTrack.disabled}
                open={tracksOpen}
                onOpenChange={setTracksOpen}
                container={root}
              >
                {(close) => (
                  <VideoMenuOptions
                    options={videoAudioTrackOptions(audioTrack)}
                    onSelect={(key) => {
                      audioTrack.onChange(key);
                      close();
                    }}
                  />
                )}
              </VideoMenuButton>
            )}
          </div>
        )}
      </div>
      {playlist && (
        <>
          <h3 className="shrink-0 px-4 pb-1 pt-5 text-xs text-muted-foreground">{t("videoPlayback.playlist")}</h3>
          <div className="app-scroll min-h-40 flex-1 overflow-y-auto overscroll-contain px-2.5 pb-2">
            <VideoPlaylistRows {...playlist} />
          </div>
        </>
      )}
    </div>
  );
}
