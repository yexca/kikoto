import { useCallback, useEffect, useRef, useState } from "react";

import type { TimedLyricLine } from "@/lib/timedLyrics";
import { usePlayer, usePlayerTime } from "@/player/PlayerProvider";
import { onShowPlayer } from "@/player/playerEvents";
import { persistDockMode, restoreDockMode } from "@/player/playerPersistence";
import type { DockMode, PlayerTrack } from "@/player/playerTypes";
import { playerTrackArtist } from "@/player/playerTrackArtist";
import { usePlayerTrackTitle } from "@/player/playerTrackTitle";
import { useScreenLyrics, useScreenLyricsSync, type ScreenLyricsController } from "@/player/screenLyrics";

import { CompactPlayer } from "./CompactPlayer";
import { FullPlayer } from "./FullPlayer";
import { MiniPlayer } from "./MiniPlayer";
import { useActiveLyricIndex, usePlayerLyrics } from "./usePlayerLyrics";

const MOBILE_PLAYER_QUERY = "(max-width: 1023px)";

/**
 * Global player surface: a Mini bubble, a Compact bar, or the full Now Playing view.
 * The dock does not read the playback clock; the leaves that show it do.
 * While a video's sound plays, the full view offers the video, and the Compact
 * bar opens it where the video shrank into the bar.
 */
export function PlayerDock({
  onWatchVideo,
}: {
  /** Opens the current track's video; absent while no video can play. */
  onWatchVideo?: () => void;
}) {
  const player = usePlayer();
  const isMobile = useIsMobilePlayer();
  const [dockMode, setDockModeState] = useState<DockMode>(() => restoreDockMode(isMobile));
  const dockLayoutRef = useRef(isMobile);
  const track = player.currentTrack;
  const lyrics = usePlayerLyrics({
    track,
    preferenceOverrides: player.lyricsPreferenceOverrides,
    changeLyricsChoice: player.changeLyricsChoice,
    changeLyricsOffset: player.changeLyricsOffset,
  });
  const screenLyrics = useScreenLyrics();
  const screenLyricsSync = (
    <ScreenLyricsSync
      screenLyrics={screenLyrics}
      track={track}
      activeLyricsLocationId={lyrics.activeLyricsLocationId}
      lines={lyrics.parsedLyrics.lines}
      duration={player.duration}
      playing={player.isPlaying}
      playbackRate={player.playbackRate}
      onTogglePlay={player.togglePlay}
      onPrevious={player.previous}
      onNext={player.next}
      onSeekTo={player.seekTo}
    />
  );

  const setDockMode = useCallback(
    (mode: DockMode, options?: { persist?: boolean }) => {
      setDockModeState(mode);
      if (options?.persist !== false) persistDockMode(isMobile, mode);
    },
    [isMobile],
  );

  // A view a video asked for is not the listener's own choice, so it is not kept.
  useEffect(() => onShowPlayer((mode) => setDockMode(mode, { persist: false })), [setDockMode]);

  useEffect(() => {
    if (dockLayoutRef.current === isMobile) return;
    dockLayoutRef.current = isMobile;
    setDockModeState(restoreDockMode(isMobile));
  }, [isMobile]);

  useEffect(() => {
    document.documentElement.dataset.playerActive = track ? "true" : "false";
    document.documentElement.dataset.playerMode = track ? dockMode : "none";
    return () => {
      delete document.documentElement.dataset.playerActive;
      delete document.documentElement.dataset.playerMode;
    };
  }, [track, dockMode]);

  const watchVideo = track?.kind === "video" ? onWatchVideo : undefined;

  return (
    <>
      {screenLyricsSync}
      {!track ? null : dockMode === "mini" ? (
        <MiniPlayer player={player} track={track} isMobile={isMobile} onDockModeChange={setDockMode} />
      ) : dockMode === "compact" ? (
        <CompactPlayer
          player={player}
          track={track}
          isMobile={isMobile}
          onWatchVideo={player.opensVideo ? watchVideo : undefined}
          onDockModeChange={setDockMode}
        />
      ) : (
        <FullPlayer
          player={player}
          track={track}
          isMobile={isMobile}
          lyrics={lyrics}
          screenLyrics={screenLyrics}
          onWatchVideo={watchVideo}
          onDockModeChange={setDockMode}
        />
      )}
    </>
  );
}

/** Keeps an open screen-lyrics surface on the current line; re-renders with the playback clock. */
function ScreenLyricsSync({
  screenLyrics,
  track,
  activeLyricsLocationId,
  lines,
  duration,
  playing,
  playbackRate,
  onTogglePlay,
  onPrevious,
  onNext,
  onSeekTo,
}: {
  screenLyrics: ScreenLyricsController;
  track: PlayerTrack | null;
  activeLyricsLocationId: number | null;
  lines: TimedLyricLine[];
  duration: number;
  playing: boolean;
  playbackRate: number;
  onTogglePlay: () => void;
  onPrevious: () => void;
  onNext: () => void;
  onSeekTo: (seconds: number) => void;
}) {
  const { currentTime } = usePlayerTime();
  const activeIndex = useActiveLyricIndex(lines);
  const trackTitle = usePlayerTrackTitle();
  const portal = useScreenLyricsSync(
    screenLyrics,
    {
      // The offset is part of the key, so a native surface receives the moved lines.
      trackKey: `${track?.queueItemId ?? track?.locationId ?? ""}:${activeLyricsLocationId ?? ""}:${track?.lyricsOffsetMs ?? 0}`,
      title: track ? trackTitle(track) : "",
      subtitle: track ? playerTrackArtist(track) : "",
      lines,
      activeIndex,
      currentTime,
      duration,
      playing,
      playbackRate,
    },
    { onTogglePlay, onPrevious, onNext, onSeekTo },
  );
  return track ? portal : null;
}

function useIsMobilePlayer() {
  const [isMobile, setIsMobile] = useState(() => window.matchMedia(MOBILE_PLAYER_QUERY).matches);

  useEffect(() => {
    const media = window.matchMedia(MOBILE_PLAYER_QUERY);
    const update = () => setIsMobile(media.matches);
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);

  return isMobile;
}
