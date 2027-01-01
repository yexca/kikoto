import { useState } from "react";

import { RecordMediaPlayer, type RecordMediaPlayerProps } from "./RecordMediaPlayer";

/**
 * The video the Record page's address names. One that shrinks leaves the
 * address at once, so Back, a reload, and the page behind it know the folder
 * alone, while its player stays mounted as it was until its sound plays in the
 * global player. Anything the address names after that gets a player of its own.
 */
export function RecordPageVideo({
  video,
  overlayOpen,
  onShrink,
  onReturn,
}: {
  video: RecordMediaPlayerProps | null;
  /** Whether the address names a video or a photo. */
  overlayOpen: boolean;
  /** Takes the video out of the address. */
  onShrink: () => void;
  /** Puts a video that came back before its player left into the address again. */
  onReturn: (id: number) => void;
}) {
  const [leaving, setLeaving] = useState<RecordMediaPlayerProps | null>(null);
  const [opening, setOpening] = useState(0);
  if (leaving && overlayOpen) {
    setLeaving(null);
    setOpening(opening + 1);
  }

  const shown = video ?? leaving;
  if (!shown) return null;
  return (
    <RecordMediaPlayer
      key={opening}
      {...shown}
      onAwayChange={(away) => {
        setLeaving(away ? shown : null);
        if (away) onShrink();
        else onReturn(shown.asset.id);
      }}
      onClose={() => {
        setLeaving(null);
        shown.onClose();
      }}
    />
  );
}
