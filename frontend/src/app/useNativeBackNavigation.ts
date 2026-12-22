import { App as CapacitorApp } from "@capacitor/app";
import type { TFunction } from "i18next";
import { useEffect, useRef } from "react";

import {
  closePlayerLayer,
  closeTopDocumentLayer,
  edgeSwipeStartsOnHorizontalGesture,
  handleNativeBack,
} from "@/app/nativeBack";
import { isMobileTabDetailLocation, navigateToMobileTabHome } from "@/app/workspaceNavigation";
import { useToast } from "@/components/ui/toast";
import { useStableCallback } from "@/hooks/useStableCallback";
import type { PageID } from "@/lib/appPages";
import { currentAppPage, isWorkDetailLocationOpen } from "@/lib/appRoutes";
import { currentInternalLocation, navigateInAppBack, workspaceSwitchHistoryState } from "@/lib/browserHistory";
import { createEffectScope } from "@/lib/effectScope";
import { addNativeEdgeBackListener } from "@/lib/nativeEdgeBack";
import { isNativeApp } from "@/lib/serverConfig";

/**
 * Handles back requests from a native shell: the Android back button and the
 * iOS edge swipe. The listeners are attached again whenever `setLoginOpen` or
 * `t` changes, so pass stable ones.
 */
export function useNativeBackNavigation({
  clientStorageScope,
  loginOpen,
  setLoginOpen,
  openPath,
  openMobilePage,
  t,
}: {
  clientStorageScope: string;
  loginOpen: boolean;
  setLoginOpen: (open: boolean) => void;
  openPath: (path: string, state?: unknown) => void;
  openMobilePage: (id: PageID) => void;
  t: TFunction;
}) {
  const toast = useToast();
  const exitBackDeadlineRef = useRef(0);

  // Back after every layer is closed: the destination's back stack, then its
  // list from a detail it has no stacked entry for, then Library. Only the
  // Android button takes the last step; a swipe never leaves the destination.
  const navigateNativeBack = useStableCallback((leaveDestination: boolean) => {
    if (navigateInAppBack()) return true;
    const current = currentAppPage();
    if (current === "not-found") {
      openPath("/", workspaceSwitchHistoryState({}));
      return true;
    }
    if (isWorkDetailLocationOpen() || isMobileTabDetailLocation(current, currentInternalLocation())) {
      navigateToMobileTabHome(current, clientStorageScope);
      return true;
    }
    if (!leaveDestination || current === "library") return false;
    openMobilePage("library");
    return true;
  });

  useEffect(() => {
    if (!isNativeApp()) return;
    const scope = createEffectScope();
    const goBack = (leaveDestination: boolean) => {
      return handleNativeBack({
        login: { open: loginOpen, close: () => setLoginOpen(false) },
        closeTopLayer: closeTopDocumentLayer,
        closePlayerLayer,
        navigateBack: () => navigateNativeBack(leaveDestination),
      });
    };
    CapacitorApp.addListener("backButton", async () => {
      if (scope.signal.aborted) return;
      const step = goBack(true);
      if (step === "history") exitBackDeadlineRef.current = 0;
      if (step !== "root") return;
      const now = Date.now();
      if (now < exitBackDeadlineRef.current) {
        await CapacitorApp.exitApp();
        return;
      }
      exitBackDeadlineRef.current = now + 2000;
      toast.info(t("app.pressBackAgain"));
      window.setTimeout(() => {
        if (Date.now() >= exitBackDeadlineRef.current) exitBackDeadlineRef.current = 0;
      }, 2100);
    }).catch(() => {});
    // An edge swipe follows the same order but never leaves the destination or
    // the app: at a destination's root it does nothing.
    scope.listen(
      () =>
        addNativeEdgeBackListener((swipe) => {
          if (scope.signal.aborted) return;
          const start = document.elementFromPoint(swipe.x, swipe.y);
          if (edgeSwipeStartsOnHorizontalGesture(start, (element) => getComputedStyle(element as Element).overflowX)) {
            return;
          }
          goBack(false);
        }),
      (remove) => remove(),
    );
    return () => {
      scope.cancel();
      void CapacitorApp.removeAllListeners();
    };
  }, [loginOpen, navigateNativeBack, setLoginOpen, t, toast]);
}
