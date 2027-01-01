import { useCallback, useLayoutEffect, useState } from "react";

import type { ForYouColumn } from "@/lib/forYouApi";

import { worksInRow, type WorksInRow } from "./forYouModel";

type MeasuredRow = WorksInRow & { draw: string; canMoveLeft: boolean; canMoveRight: boolean };

// Where each column's row was left, for the works it showed then. Opening a
// work unmounts the page, and coming back shows the same draw.
const leftPositions = new Map<ForYouColumn, { draw: string; left: number }>();

/**
 * A column's list of works as a row that moves sideways: which works are in
 * view and whether there are more on either side. `draw` names the works; a new
 * draw starts at the first one. A list that is a grid has every work in view and
 * nowhere to move.
 */
export function useWorksRow(works: HTMLElement | null, column: ForYouColumn, draw: string) {
  const [measured, setMeasured] = useState<MeasuredRow | null>(null);
  useLayoutEffect(() => {
    if (!works) return;
    const kept = leftPositions.get(column);
    works.scrollTo({ left: kept?.draw === draw ? kept.left : 0, behavior: "instant" });
    const measure = () => {
      // A fractional width can leave the ends a pixel short of the exact position.
      const next: MeasuredRow = {
        ...worksInRow(
          works.getBoundingClientRect(),
          Array.from(works.children, (work) => work.getBoundingClientRect()),
        ),
        draw,
        canMoveLeft: works.scrollLeft > 1,
        canMoveRight: works.scrollLeft + works.clientWidth < works.scrollWidth - 1,
      };
      setMeasured((current) => (current && sameRow(current, next) ? current : next));
    };
    const moved = () => {
      leftPositions.set(column, { draw, left: works.scrollLeft });
      measure();
    };
    measure();
    works.addEventListener("scroll", moved, { passive: true });
    const observer = new ResizeObserver(measure);
    observer.observe(works);
    return () => {
      works.removeEventListener("scroll", moved);
      observer.disconnect();
    };
  }, [column, draw, works]);

  // The list snaps to whole cards, so its width moves it by the works in view.
  const moveLeft = useCallback(() => works?.scrollBy({ left: -works.clientWidth }), [works]);
  const moveRight = useCallback(() => works?.scrollBy({ left: works.clientWidth }), [works]);

  // What was measured for the works before these says nothing about them.
  const row = works && measured?.draw === draw ? measured : null;
  return {
    inView: row,
    canMoveLeft: row?.canMoveLeft ?? false,
    canMoveRight: row?.canMoveRight ?? false,
    moveLeft,
    moveRight,
  };
}

function sameRow(a: MeasuredRow, b: MeasuredRow) {
  return (
    a.draw === b.draw &&
    a.first === b.first &&
    a.last === b.last &&
    a.canMoveLeft === b.canMoveLeft &&
    a.canMoveRight === b.canMoveRight
  );
}
