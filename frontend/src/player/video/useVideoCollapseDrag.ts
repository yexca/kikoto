import { type PointerEvent as ReactPointerEvent, useRef, useState } from "react";

// The same distance and speed collapse the audio player's full view.
const COLLAPSE_DISTANCE = 96;
const COLLAPSE_VELOCITY = 0.55;
// A tap moves less than this, and a flick more than this however fast it is.
const DRAG_DEAD_ZONE = 6;
const FLICK_DISTANCE = 24;

/** Marks the parts of the player a downward drag may start on. */
export const videoCollapseZone = { "data-video-collapse-zone": "" };

type Drag = { pointerId: number; startX: number; startY: number; startedAt: number; moved: boolean };

/**
 * Lets a phone pull the video player down into the Compact bar, from its top
 * bar or the picture. A press that does not move stays a tap on what it hit,
 * and one that moves sideways or up first, or starts on a slider, drags
 * nothing. `offset` is how far the player has followed the finger.
 */
export function useVideoCollapseDrag(enabled: boolean, onCollapse: () => void) {
  const dragRef = useRef<Drag | null>(null);
  const [offset, setOffset] = useState(0);
  const end = () => {
    dragRef.current = null;
    setOffset(0);
  };

  return {
    offset: enabled ? offset : 0,
    handlers: {
      onPointerDown: (event: ReactPointerEvent<HTMLElement>) => {
        if (!enabled || !event.isPrimary || event.button !== 0) return;
        const target = event.target as HTMLElement;
        if (!target.closest("[data-video-collapse-zone]") || target.closest("input")) return;
        dragRef.current = {
          pointerId: event.pointerId,
          startX: event.clientX,
          startY: event.clientY,
          startedAt: performance.now(),
          moved: false,
        };
      },
      onPointerMove: (event: ReactPointerEvent<HTMLElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        const down = event.clientY - drag.startY;
        const across = Math.abs(event.clientX - drag.startX);
        if (!drag.moved) {
          if (Math.max(Math.abs(down), across) <= DRAG_DEAD_ZONE) return;
          if (down <= across) {
            dragRef.current = null;
            return;
          }
          drag.moved = true;
          // From here the press no longer reaches what it started on.
          event.currentTarget.setPointerCapture(event.pointerId);
        }
        setOffset(Math.max(0, down));
      },
      onPointerUp: (event: ReactPointerEvent<HTMLElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        const down = event.clientY - drag.startY;
        const flicked =
          down >= FLICK_DISTANCE && down / Math.max(1, performance.now() - drag.startedAt) >= COLLAPSE_VELOCITY;
        end();
        if (drag.moved && (down >= COLLAPSE_DISTANCE || flicked)) onCollapse();
      },
      onPointerCancel: end,
    },
  };
}
