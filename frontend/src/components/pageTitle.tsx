import { createContext, useContext, useId, useLayoutEffect } from "react";

import { usePageActive } from "@/components/pageActive";

const APP_NAME = "Kikoto";

type PageTitleClaim = { id: string; name: string | null };

// The section names the browser tab, unless a page in it claims the title for
// what it shows; the latest claim wins. Neither exists before the shell
// mounts, as on setup and login, so the tab then shows the app's name alone.
let sectionName: string | null = null;
let claims: readonly PageTitleClaim[] = [];

function applyTitle() {
  const claim = claims[claims.length - 1];
  const name = claim ? claim.name : sectionName;
  document.title = name ? `${name} · ${APP_NAME}` : APP_NAME;
}

/** Names the tab after the current section, or after no page while `name` is null. Mounted by the app shell. */
export function SectionTitle({ name }: { name: string | null }) {
  useLayoutEffect(() => {
    sectionName = name;
    applyTitle();
    return () => {
      sectionName = null;
      applyTitle();
    };
  }, [name]);
  return null;
}

const PageTitleHeldContext = createContext(false);

/** While its value is true, the page still shows what it is leaving, and its name stays out of the tab. */
export const PageTitleHeldProvider = PageTitleHeldContext.Provider;

/**
 * Names the browser tab after what the calling page shows, while it is the
 * visible page. A name still loading is undefined and leaves the section's
 * name; null shows the app's name alone, as for an address without a page.
 */
export function usePageTitle(name: string | null | undefined) {
  const id = useId();
  const active = usePageActive();
  const held = useContext(PageTitleHeldContext);
  const claimed = active && !held ? name : undefined;
  useLayoutEffect(() => {
    if (claimed === undefined) return;
    claims = [...claims, { id, name: claimed }];
    applyTitle();
    return () => {
      claims = claims.filter((claim) => claim.id !== id);
      applyTitle();
    };
  }, [claimed, id]);
}
