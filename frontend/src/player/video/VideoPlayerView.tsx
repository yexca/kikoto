import { type ReactNode, type RefObject, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { ActionMenu, type ActionMenuItem, type ActionMenuSubject } from "@/components/ui/action-menu";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";

import { VideoPlayerDetails } from "./VideoPlayerDetails";
import type { VideoSound } from "./useVideoSound";
import { useVideoPlayerFrame } from "./VideoPlayerFrame";
import { type VideoPlayerAction, VideoPlayerBar, VideoPlayerHeader } from "./VideoPlayerHeader";
import { type VideoPlaylist, VideoPlaylistButton } from "./VideoPlaylist";
import { VideoResumedNotice } from "./VideoResumedNotice";
import { VideoShortcutsButton } from "./VideoShortcutsButton";
import { VideoStage, type VideoStageHandle, type VideoStageProps } from "./VideoStage";

/** Secondary actions behind a More button, each of which opens a dialog over the player. */
export type VideoPlayerMore = { label: string; subject: ActionMenuSubject; items: ActionMenuItem[] };

/**
 * One video in a full-screen player, laid out by the space it has. Where the
 * picture takes the whole player, a header with the title and actions lies
 * over it and fades with its controls. On a phone held upright the picture
 * keeps its own shape under a bar with close and a handle, and the title, the actions with
 * their names, and the folder's videos stand below it. The stage keeps its
 * place in both, so turning the phone or entering fullscreen never restarts
 * the video. A video that continues from a saved position says so at the foot
 * of the player and offers the beginning.
 */
export function VideoPlayerView({
  stage,
  sound,
  playable,
  title,
  meta,
  index,
  total,
  actions,
  more,
  playlist,
  resumedFrom,
  audioTrack,
  onPrevious,
  onNext,
  onPosition,
  children,
  ...stageProps
}: {
  stage: RefObject<VideoStageHandle | null>;
  /** What moves the video's sound to and from the global player. */
  sound: VideoSound;
  title: string;
  meta?: string;
  /** The video's zero-based place in the list it steps through, or null while it is unknown. */
  index: number | null;
  total: number;
  actions: readonly VideoPlayerAction[];
  more?: VideoPlayerMore;
  playlist?: VideoPlaylist;
  /** The saved position the video continues from; null when it starts from the beginning or failed. */
  resumedFrom: number | null;
  /** Null at either end of the list. */
  onPrevious: (() => void) | null;
  onNext: (() => void) | null;
  children?: ReactNode;
} & Omit<VideoStageProps, "ref" | "header" | "steps" | "notice" | "onPlay" | "onPlaying">) {
  const { t } = useTranslation();
  const { root, stacked, keys, leaveFullscreen } = useVideoPlayerFrame();
  const phone = useMobileNavigationLayout();
  const several = total > 1;
  const position = several && index !== null ? t("videoPlayback.position", { current: index + 1, total }) : undefined;

  const [started, setStarted] = useState(false);
  const [noticeLeft, setNoticeLeft] = useState(false);
  const notice = resumedFrom !== null && !noticeLeft && (
    <VideoResumedNotice
      position={resumedFrom}
      playing={started}
      onStartOver={() => {
        setNoticeLeft(true);
        stage.current?.seekTo(0);
        stage.current?.play();
      }}
      onDismiss={() => setNoticeLeft(true)}
    />
  );

  // The stage's shortcuts work anywhere in the player, except where a focused control keeps the key.
  useEffect(() => {
    if (!playable) return;
    keys.current = {
      capture: (event) => stage.current?.handleKeyDownCapture(event),
      bubble: (event) => stage.current?.handleKeyDown(event),
    };
    return () => {
      keys.current = null;
    };
  }, [keys, playable, stage]);

  // A button that stepped to this video, started it over, or changed its source may have left with what it
  // changed, and the focus with it; the player takes it, so the shortcuts keep working.
  const noticed = Boolean(notice);
  useEffect(() => {
    if (root && document.activeElement?.contains(root)) root.focus({ preventScroll: true });
  }, [noticed, playable, root]);

  const moreMenu = more && (
    <ActionMenu
      sheet={phone}
      quiet
      label={more.label}
      buttonLabel={more.label}
      buttonLabelClassName="hidden"
      triggerClassName="h-11 w-11"
      align="end"
      subject={more.subject}
      container={root}
      items={more.items.map((item) => ({
        ...item,
        // A dialog over the player does not show over a fullscreen element.
        onSelect: () => {
          leaveFullscreen();
          item.onSelect();
        },
      }))}
    />
  );

  return (
    <>
      {stacked && <VideoPlayerBar position={position}>{moreMenu}</VideoPlayerBar>}
      <VideoStage
        {...stageProps}
        ref={stage}
        playable={playable}
        audioTrack={audioTrack}
        steps={several ? { onPrevious, onNext } : undefined}
        notice={stacked ? undefined : notice}
        onPlay={sound.onPlay}
        onPlaying={() => {
          setStarted(true);
          sound.onPlaying();
        }}
        onPosition={(report) => {
          onPosition?.(report);
          sound.onPosition(report);
        }}
        header={
          stacked ? null : (
            <VideoPlayerHeader title={title} position={position} actions={actions}>
              {!phone && <VideoShortcutsButton />}
              {playlist && <VideoPlaylistButton playlist={playlist} container={root} />}
              {moreMenu}
            </VideoPlayerHeader>
          )
        }
      >
        {children}
      </VideoStage>
      {stacked && (
        <VideoPlayerDetails title={title} meta={meta} actions={actions} audioTrack={audioTrack} playlist={playlist} />
      )}
      {stacked && notice && (
        <div className="pointer-events-none absolute inset-x-0 bottom-3 flex justify-center px-3">
          <div className="pointer-events-auto max-w-full">{notice}</div>
        </div>
      )}
    </>
  );
}
