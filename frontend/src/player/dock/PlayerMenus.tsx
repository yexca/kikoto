import { Check, X } from "lucide-react";
import type { TFunction } from "i18next";
import { useEffect, useId, useState, type RefObject } from "react";
import { useTranslation } from "react-i18next";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Button } from "@/components/ui/button";
import { filterChipClassName, segmentedItemClassName, segmentedListClassName } from "@/components/ui/segmented";
import { Switch } from "@/components/ui/switch";
import { useStableCallback } from "@/hooks/useStableCallback";
import { cn } from "@/lib/tailwindClassNames";
import { PLAYBACK_RATES, usePlayerTime, type usePlayer } from "@/player/PlayerProvider";
import { supportsCompatibilityPlayback } from "@/player/playerTrackMedia";
import type { PlaybackMode, PlaybackModeScope, PlayerTrack, PlayerTrackLocation } from "@/player/playerTypes";
import { parseSleepRewindDraft, SLEEP_REWIND_MINUTES_MAX, SLEEP_REWIND_MINUTES_MIN } from "@/player/sleepRewind";

import { formatSleepRemaining, validSleepMinutes } from "./playerFormat";

type PlayerState = ReturnType<typeof usePlayer>;

const menuSurface = "rounded-2xl border-border/70 p-1.5 shadow-2xl";
const menuRow =
  "flex min-h-10 w-full items-center gap-2.5 rounded-xl px-2.5 text-left text-sm transition-colors hover:bg-muted active:bg-muted disabled:opacity-40";

/** The sleep timer countdown; re-renders with the playback clock instead of its menu or button. */
export function SleepRemaining() {
  const { sleepRemainingSeconds } = usePlayerTime();
  return formatSleepRemaining(sleepRemainingSeconds);
}

export function SleepTimerMenu({
  open,
  anchorRef,
  onOpenChange,
  player,
  customOpen,
  onCustomOpenChange,
}: {
  open: boolean;
  anchorRef: RefObject<HTMLElement | null>;
  onOpenChange: (open: boolean) => void;
  player: PlayerState;
  customOpen: boolean;
  onCustomOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  const rewindInputId = useId();
  const [finishCurrentTrack, setFinishCurrentTrack] = useState(false);
  const [customMinutes, setCustomMinutes] = useState("90");
  const [rewindDraft, setRewindDraft] = useState(String(player.sleepRewindMinutes));
  const rewindDraftValid = parseSleepRewindDraft(rewindDraft) !== null;

  // Opening the menu starts from the running timer; later timer changes must not overwrite an edit in progress.
  const syncFromRunningTimer = useStableCallback(() => {
    setFinishCurrentTrack(Boolean(player.sleepTimer?.finishCurrentTrack));
    if (player.sleepTimer && !player.sleepTimer.waitingForTrackEnd) {
      setCustomMinutes(String(Math.max(1, Math.ceil((player.sleepTimer.deadline - Date.now()) / 60_000))));
    }
    setRewindDraft(String(player.sleepRewindMinutes));
    onCustomOpenChange(false);
  });

  useEffect(() => {
    if (open) syncFromRunningTimer();
  }, [open, syncFromRunningTimer]);

  const start = (minutes: number) => {
    player.setSleepTimerMinutes(minutes, finishCurrentTrack);
    onOpenChange(false);
  };

  return (
    <AnchoredPopover
      open={open}
      anchorRef={anchorRef}
      onOpenChange={onOpenChange}
      ariaLabel={t("player.sleepTimer")}
      className={cn("w-[min(14rem,calc(100vw-1.5rem))]", menuSurface)}
    >
      <div className="flex items-center justify-between px-2.5 pb-1.5 pt-1 text-xs font-semibold text-muted-foreground">
        <span>{t("player.sleepTimer")}</span>
        {player.sleepTimer && (
          <span className="tabular-nums text-primary">
            {player.sleepTimer.waitingForTrackEnd ? t("player.finishingTrack") : <SleepRemaining />}
          </span>
        )}
      </div>
      <label className={cn(menuRow, "cursor-pointer justify-between gap-3 py-1.5")}>
        <span className="min-w-0">
          <span className="block font-medium">{t("player.finishTrack")}</span>
          <span className="block text-xs text-muted-foreground">{t("player.afterTimerExpires")}</span>
        </span>
        <Switch
          checked={finishCurrentTrack}
          onCheckedChange={(enabled) => {
            setFinishCurrentTrack(enabled);
            if (player.sleepTimer) player.setSleepFinishCurrentTrack(enabled);
          }}
          aria-label={t("player.finishTrack")}
        />
      </label>
      <div className="flex min-h-10 w-full items-center justify-between gap-3 rounded-xl px-2.5 py-1.5 text-sm">
        <label htmlFor={rewindInputId} className="min-w-0">
          <span className="block font-medium">{t("player.sleepRewind")}</span>
          <span id={`${rewindInputId}-state`} className="block text-xs text-muted-foreground">
            {player.sleepRewindMinutes > 0
              ? t("player.sleepRewindActive", { count: player.sleepRewindMinutes })
              : t("player.sleepRewindOff")}
          </span>
        </label>
        <span
          className={cn(
            "flex h-9 w-[4.75rem] shrink-0 overflow-hidden rounded-xl border bg-background focus-within:ring-2 focus-within:ring-ring",
            !rewindDraftValid && "border-error-border",
          )}
        >
          <input
            id={rewindInputId}
            className="min-w-0 flex-1 bg-transparent px-2 text-right text-sm tabular-nums text-foreground outline-none"
            type="number"
            min={SLEEP_REWIND_MINUTES_MIN}
            max={SLEEP_REWIND_MINUTES_MAX}
            step={1}
            inputMode="numeric"
            value={rewindDraft}
            aria-label={t("player.sleepRewindMinutes")}
            aria-describedby={`${rewindInputId}-state`}
            aria-invalid={!rewindDraftValid}
            onChange={(event) => {
              const draft = event.currentTarget.value;
              setRewindDraft(draft);
              const minutes = parseSleepRewindDraft(draft);
              if (minutes !== null && minutes !== player.sleepRewindMinutes) player.setSleepRewindMinutes(minutes);
            }}
            onBlur={() => setRewindDraft(String(player.sleepRewindMinutes))}
          />
          <span className="flex items-center border-l bg-muted/60 px-2 text-xs text-muted-foreground">
            {t("player.minutesUnit")}
          </span>
        </span>
      </div>
      <div className="mx-2.5 my-1 h-px bg-border/70" />
      {[30, 60].map((minutes) => (
        <button key={minutes} type="button" className={menuRow} onClick={() => start(minutes)}>
          {t("player.minutesCount", { count: minutes })}
        </button>
      ))}
      <button
        type="button"
        className={menuRow}
        onClick={() => onCustomOpenChange(!customOpen)}
        aria-expanded={customOpen}
      >
        {t("player.custom")}
      </button>
      {customOpen && (
        <div className="flex items-end gap-2 px-2.5 py-2">
          <label className="min-w-0 flex-1 text-xs text-muted-foreground">
            {t("player.minutes")}
            <input
              className="mt-1 h-9 w-full rounded-xl border bg-background px-2.5 text-sm text-foreground outline-none focus:ring-2 focus:ring-ring"
              type="number"
              min={1}
              max={1440}
              step={1}
              inputMode="numeric"
              value={customMinutes}
              onChange={(event) => setCustomMinutes(event.currentTarget.value)}
              aria-label={t("player.customSleepMinutes")}
            />
          </label>
          <Button
            className="rounded-xl"
            size="sm"
            disabled={!validSleepMinutes(customMinutes)}
            onClick={() => start(Number(customMinutes))}
          >
            {t("player.setTimer")}
          </Button>
        </div>
      )}
      {player.sleepTimer && (
        <>
          <div className="mx-2.5 my-1 h-px bg-border/70" />
          <button
            type="button"
            className={cn(menuRow, "text-destructive")}
            onClick={() => {
              player.clearSleepTimer();
              onOpenChange(false);
            }}
          >
            <X className="h-4 w-4" /> {t("player.cancelTimer")}
          </button>
        </>
      )}
    </AnchoredPopover>
  );
}

const PLAYBACK_MODES: readonly PlaybackMode[] = ["auto", "compatible", "direct"];
const PLAYBACK_MODE_SCOPES: readonly PlaybackModeScope[] = ["track", "queue", "always"];

/** A row of mutually exclusive buttons, each pressed while chosen. */
function ChoiceRow<T extends string | number>({
  label,
  options,
  value,
  onChange,
  disabled = false,
  className,
}: {
  label: string;
  options: readonly { value: T; label: string }[];
  value: T;
  onChange: (value: T) => void;
  disabled?: boolean;
  className?: string;
}) {
  return (
    <div role="group" aria-label={label} className={segmentedListClassName(cn("grid w-full", className))}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          className={segmentedItemClassName(option.value === value, "h-9 justify-center px-1 tabular-nums")}
          aria-pressed={option.value === value}
          disabled={disabled}
          onClick={() => {
            if (option.value !== value) onChange(option.value);
          }}
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}

/**
 * The line under the playback mode that says what the mode leaves unsaid: how
 * the automatic choice plays the track, that a failure chose compatibility, a
 * source the mode does not reach, or what direct mode risks for a video file.
 */
function playbackModeStatus(player: PlayerState, track: PlayerTrack, t: TFunction) {
  if (!supportsCompatibilityPlayback(track)) return t("player.playbackModeFixed");
  if (player.playbackModeAfterFailure) return t("player.playbackModeAfterFailure");
  if (player.currentPlaybackMode === "direct" && track.kind === "video") return t("player.playbackModeDirectVideo");
  if (player.currentPlaybackMode !== "auto" || player.currentPlaybackDelivery === null) return null;
  return t(`player.playbackDelivery.${player.currentPlaybackDelivery}`);
}

export function MoreOptionsMenu({
  open,
  anchorRef,
  onOpenChange,
  player,
  track,
}: {
  open: boolean;
  anchorRef: RefObject<HTMLElement | null>;
  onOpenChange: (open: boolean) => void;
  player: PlayerState;
  track: PlayerTrack;
}) {
  const { t } = useTranslation();
  const speedId = useId();
  const modeId = useId();
  const modeAvailable = supportsCompatibilityPlayback(track);
  const status = playbackModeStatus(player, track, t);
  return (
    <AnchoredPopover
      open={open}
      anchorRef={anchorRef}
      onOpenChange={onOpenChange}
      floatingLayer
      ariaLabel={t("player.moreOptions")}
      className={cn("w-[min(19rem,calc(100vw-1.5rem))] p-3", menuSurface)}
    >
      <div className="space-y-4">
        <section aria-labelledby={speedId} className="space-y-2">
          <div className="flex items-center justify-between gap-2 px-1 text-xs font-semibold">
            <span id={speedId} className="text-muted-foreground">
              {t("player.playbackSpeed")}
            </span>
            <span className={cn("tabular-nums", player.playbackRate === 1 ? "text-muted-foreground" : "text-primary")}>
              {`${player.playbackRate}×`}
            </span>
          </div>
          <ChoiceRow
            label={t("player.playbackSpeed")}
            className="grid-cols-5"
            options={PLAYBACK_RATES.map((rate) => ({ value: rate, label: String(rate) }))}
            value={player.playbackRate}
            onChange={player.setPlaybackRate}
          />
        </section>
        <div className="h-px bg-border/70" />
        <section aria-labelledby={modeId} className="space-y-2">
          <div id={modeId} className="px-1 text-xs font-semibold text-muted-foreground">
            {t("player.playbackMode")}
          </div>
          <ChoiceRow
            label={t("player.playbackMode")}
            className="grid-cols-3"
            options={PLAYBACK_MODES.map((mode) => ({ value: mode, label: t(`player.playbackModes.${mode}`) }))}
            value={modeAvailable ? player.playbackMode : "auto"}
            disabled={!modeAvailable}
            onChange={(mode) => player.setPlaybackMode({ mode })}
          />
          {status && <p className="px-1 text-xs text-muted-foreground">{status}</p>}
          {modeAvailable && player.playbackMode !== "auto" && (
            <div className="space-y-1.5 pt-1">
              <div className="px-1 text-xs text-muted-foreground">{t("player.playbackModeAppliesTo")}</div>
              <div role="group" aria-label={t("player.playbackModeAppliesTo")} className="grid grid-cols-3 gap-1.5">
                {PLAYBACK_MODE_SCOPES.map((scope) => (
                  <button
                    key={scope}
                    type="button"
                    className={filterChipClassName(
                      player.playbackModeScope === scope,
                      "min-w-0 shrink justify-center truncate px-2",
                    )}
                    aria-pressed={player.playbackModeScope === scope}
                    onClick={() => player.setPlaybackMode({ scope })}
                  >
                    {t(`player.playbackModeScopes.${scope}`)}
                  </button>
                ))}
              </div>
            </div>
          )}
        </section>
      </div>
    </AnchoredPopover>
  );
}

export function locationLabel(
  location: Pick<PlayerTrackLocation, "sourceName" | "locationType"> | undefined,
  t: TFunction,
) {
  if (!location) return t("player.playbackSource");
  return (
    location.sourceName || t(`player.locationTypes.${location.locationType}`, { defaultValue: location.locationType })
  );
}

export function SourceMenu({
  open,
  anchorRef,
  onOpenChange,
  locations,
  currentLocationId,
  onSelect,
}: {
  open: boolean;
  anchorRef: RefObject<HTMLElement | null>;
  onOpenChange: (open: boolean) => void;
  locations: PlayerTrackLocation[];
  currentLocationId: number;
  onSelect: (locationId: number) => void;
}) {
  const { t } = useTranslation();
  return (
    <AnchoredPopover
      open={open}
      anchorRef={anchorRef}
      onOpenChange={onOpenChange}
      ariaLabel={t("player.chooseSource")}
      className={cn("w-max min-w-40 max-w-[min(16rem,calc(100vw-1.5rem))]", menuSurface)}
    >
      {locations.map((location) => {
        const selected = location.locationId === currentLocationId;
        return (
          <button
            key={`${location.locationId}:${location.locationType}`}
            type="button"
            className={cn(menuRow, "justify-between py-1.5")}
            aria-current={selected ? "true" : undefined}
            onClick={() => {
              onSelect(location.locationId);
              onOpenChange(false);
            }}
          >
            <span className="min-w-0">
              <span className="block truncate font-medium">{locationLabel(location, t)}</span>
              <span className="block text-xs text-muted-foreground">
                {t(`player.locationTypes.${location.locationType}`, { defaultValue: location.locationType })}
                {" · "}
                {t(`player.availability.${location.availability}`, { defaultValue: location.availability })}
              </span>
            </span>
            {selected && <Check className="h-4 w-4 shrink-0 text-primary" />}
          </button>
        );
      })}
    </AnchoredPopover>
  );
}
