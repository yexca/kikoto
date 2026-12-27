import { useEffect, useState } from "react";

import { worksCountAsShown } from "./forYouModel";

// Every percent, so a list many screens tall still passes a step within the
// part of it that has to be visible.
const VISIBLE_STEPS = Array.from({ length: 101 }, (_, percent) => percent / 100);

/**
 * Whether enough of a column's list of works is in view to count as shown. The
 * window scrolls the page under fixed bars, whose sizes the stylesheet holds:
 * the list's scroll margin clears the bars at the top, and the page's scroll
 * padding clears the navigation and the player at the bottom. A list in a
 * hidden column is never in view.
 */
export function useWorksOnScreen(works: HTMLElement | null): boolean {
  const [onScreen, setOnScreen] = useState(false);
  useEffect(() => {
    if (!works) return;
    let margin = "";
    let observer: IntersectionObserver | null = null;
    const observe = () => {
      const top = getComputedStyle(works).scrollMarginTop;
      const bottom = getComputedStyle(document.documentElement).scrollPaddingBottom;
      const next = `-${top} 0px -${bottom} 0px`;
      if (next === margin) return;
      margin = next;
      observer?.disconnect();
      observer = new IntersectionObserver(
        (entries) => {
          const { intersectionRect, boundingClientRect, rootBounds } = entries[entries.length - 1];
          const screen = rootBounds?.height ?? window.innerHeight;
          setOnScreen(worksCountAsShown(intersectionRect.height, boundingClientRect.height, screen));
        },
        { rootMargin: margin, threshold: VISIBLE_STEPS },
      );
      observer.observe(works);
    };
    observe();
    // The player, the outage bar, and the theme change the bars through the
    // root element, and the window's width through media queries.
    const bars = new MutationObserver(observe);
    bars.observe(document.documentElement, { attributes: true });
    window.addEventListener("resize", observe);
    return () => {
      observer?.disconnect();
      bars.disconnect();
      window.removeEventListener("resize", observe);
      setOnScreen(false);
    };
  }, [works]);
  return onScreen;
}
