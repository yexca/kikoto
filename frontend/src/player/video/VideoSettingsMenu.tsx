import { ChevronLeft, ChevronRight, Settings } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import type { VideoPlaybackInfo } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { isPlaybackMode } from "@/player/playerPersistence";

import { type VideoCompatibilityControl, videoCompatibilityOptions } from "./videoCompatibility";
import { VideoMenuButton, videoMenuItemClassName, type VideoMenuOption, VideoMenuOptions } from "./VideoMenu";
import { VIDEO_PLAYBACK_RATES } from "./videoShortcuts";

/** The choice between a video's audio tracks. */
export type VideoAudioTrackControl = {
  options: readonly { key: string; label: string }[];
  /** The key of the track that plays; empty while the server has not named it. */
  value: string;
  disabled: boolean;
  onChange: (key: string) => void;
};

export function videoAudioTrackOptions({ options, value, disabled }: VideoAudioTrackControl): VideoMenuOption[] {
  return options.map((option) => ({ ...option, checked: option.key === value, disabled }));
}

const compatibilityHints = {
  direct: "player.playbackDelivery.file",
  remux: "player.playbackDelivery.remux",
  transcode: "player.playbackDelivery.converted",
  afterFailure: "player.playbackModeAfterFailure",
} as const;

type Page = "audio" | "rate" | "mode";

type VideoSettings = {
  rate: number;
  onRateChange: (rate: number) => void;
  audioTrack?: VideoAudioTrackControl;
  /** The compatibility playback choice and the source it chose; absent where the server cannot convert the video. */
  compatibility?: VideoCompatibilityControl & { playback: VideoPlaybackInfo };
  /** The background playback switch; absent where the player cannot continue the sound. */
  backgroundPlayback?: { enabled: boolean; onChange: (enabled: boolean) => void };
};

/**
 * What a video rarely needs changed, behind one button: the audio track, the
 * speed, and the playback mode, each a row that names its present value and
 * opens its choices, and the background playback switch. A video that offers
 * the speed alone opens on its choices.
 */
export function VideoSettingsMenu({
  rate,
  onRateChange,
  audioTrack,
  compatibility,
  backgroundPlayback,
  open,
  onOpenChange,
  container,
}: VideoSettings & { open: boolean; onOpenChange: (open: boolean) => void; container: Element | null }) {
  const { t } = useTranslation();
  const [chosenPage, setPage] = useState<Page | null>(null);

  const pages: { key: Page; label: string; options: VideoMenuOption[]; onSelect: (key: string) => void }[] = [];
  if (audioTrack) {
    pages.push({
      key: "audio",
      label: t("videoPlayback.audioTrack"),
      options: videoAudioTrackOptions(audioTrack),
      onSelect: audioTrack.onChange,
    });
  }
  pages.push({
    key: "rate",
    label: t("player.playbackSpeed"),
    options: VIDEO_PLAYBACK_RATES.map((value) => ({
      key: String(value),
      label: `${value}×`,
      checked: Math.abs(value - rate) < 0.001,
    })),
    onSelect: (key) => onRateChange(Number(key)),
  });
  if (compatibility) {
    pages.push({
      key: "mode",
      label: t("player.playbackMode"),
      options: videoCompatibilityOptions(compatibility, compatibility.playback).map((option) => ({
        key: option.key,
        label: t(`player.playbackModes.${option.key}`),
        checked: option.checked,
        disabled: option.disabled,
        hint: option.hint ? t(compatibilityHints[option.hint]) : undefined,
      })),
      onSelect: (key) => {
        if (isPlaybackMode(key)) compatibility.onChange(key);
      },
    });
  }
  const only = pages.length === 1 && !backgroundPlayback ? pages[0] : undefined;
  const page = only ?? pages.find((candidate) => candidate.key === chosenPage);

  return (
    <VideoMenuButton
      label={t("videoPlayback.settings")}
      menuLabel={page?.label}
      trigger={<Settings className="h-5 w-5" />}
      selected={rate !== 1 || (compatibility !== undefined && compatibility.mode !== "auto")}
      menuClassName={page ? undefined : "min-w-60"}
      open={open}
      onOpenChange={(next) => {
        setPage(null);
        onOpenChange(next);
      }}
      container={container}
      page={page?.key}
    >
      {(close) =>
        page ? (
          <>
            {!only && (
              <button
                type="button"
                role="menuitem"
                tabIndex={-1}
                aria-label={t("videoPlayback.backToSettings")}
                className={cn(videoMenuItemClassName, "mb-1 items-center rounded-b-none border-b font-medium")}
                onClick={() => setPage(null)}
              >
                <ChevronLeft className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                {page.label}
              </button>
            )}
            <VideoMenuOptions
              options={page.options}
              onSelect={(key) => {
                page.onSelect(key);
                close();
              }}
            />
          </>
        ) : (
          <>
            {pages.map(({ key, label, options }) => (
              <button
                key={key}
                type="button"
                role="menuitem"
                aria-haspopup="menu"
                tabIndex={-1}
                className={cn(videoMenuItemClassName, "items-center justify-between gap-4")}
                onClick={() => setPage(key)}
              >
                <span className="shrink-0">{label}</span>
                <span className="flex min-w-0 items-center gap-1 text-muted-foreground">
                  <span className="truncate">{options.find((option) => option.checked)?.label}</span>
                  <ChevronRight className="h-4 w-4 shrink-0" aria-hidden="true" />
                </span>
              </button>
            ))}
            {backgroundPlayback && (
              <button
                type="button"
                role="menuitemcheckbox"
                aria-checked={backgroundPlayback.enabled}
                tabIndex={-1}
                className={cn(videoMenuItemClassName, "items-center justify-between gap-4")}
                onClick={() => backgroundPlayback.onChange(!backgroundPlayback.enabled)}
              >
                {t("videoPlayback.backgroundPlayback")}
                <span
                  aria-hidden="true"
                  className={cn(
                    "flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors",
                    backgroundPlayback.enabled ? "border-primary bg-primary" : "border-input bg-muted",
                  )}
                >
                  <span
                    className={cn(
                      "block h-4 w-4 rounded-full bg-background transition-transform",
                      backgroundPlayback.enabled ? "translate-x-4" : "translate-x-0.5",
                    )}
                  />
                </span>
              </button>
            )}
          </>
        )
      }
    </VideoMenuButton>
  );
}
