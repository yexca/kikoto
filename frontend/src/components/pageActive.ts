import { createContext, useContext } from "react";

const PageActiveContext = createContext(true);

/**
 * Cached browse pages stay mounted while hidden. Only a page whose surrounding
 * provider is active may claim what the shell shows for the visible page: the
 * app header and the browser tab's title.
 */
export const PageActiveProvider = PageActiveContext.Provider;

/** Whether the calling page is the visible one. */
export function usePageActive() {
  return useContext(PageActiveContext);
}
