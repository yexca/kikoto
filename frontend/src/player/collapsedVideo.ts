import type { CollapsedVideo, PlayerTrack, QueueSnapshot } from "./playerTypes";

/** Whether two tracks play files kept together: of one Record folder, or of one work. */
function keptTogether(left: PlayerTrack, right: PlayerTrack) {
  if (left.record || right.record) return left.record?.folderId === right.record?.folderId;
  return left.workCode === right.workCode;
}

/** Whether a queue a video made still holds only files kept together, so nothing was added from elsewhere. */
export function isOnlyFromVideo(queue: readonly PlayerTrack[]) {
  return queue.every((item) => keptTogether(item, queue[0]));
}

/**
 * What a video that shrinks into the Compact bar replaced. A video that
 * shrinks after another one keeps the queue from before both, so closing it
 * never brings back a queue that only a video made.
 */
export function nextCollapsedVideo(current: CollapsedVideo | null, replaced: QueueSnapshot | null): CollapsedVideo {
  return current ?? { before: replaced };
}
