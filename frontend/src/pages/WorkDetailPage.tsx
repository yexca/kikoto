import { Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { NotFoundPage } from "@/components/NotFoundPage";
import { PageTitleHeldProvider } from "@/components/pageTitle";
import {
  announceWorkDetailPlay,
  announceWorkDetailUserState,
  announceWorkDetailWorksChanged,
} from "@/lib/workDetailEvents";
import type { PageID } from "@/lib/appPages";
import { workDetailCodeFromLocation } from "@/lib/workDetailNavigation";
import { useAuth } from "@/auth/AuthProvider";
import { Skeleton } from "@/components/ui/skeleton";
import { toastFromError, useToast } from "@/components/ui/toast";
import { PersistedWorkDetailController, RemoteOnlyWorkDetailController } from "@/features/work-detail/lazyWorkDetail";
import { api, type LibrarySource, type ListeningStatus } from "@/lib/api";
import { NAVIGATION_EVENT, navigateToHistoryReturn } from "@/lib/browserHistory";
import { startLoad } from "@/lib/effectScope";
import {
  detailRemoteCodeFromLocation,
  detailSourceIntentFromLocation,
  detailTrackedSourceIDFromLocation,
  isRemoteOnlyWorkLocation,
  remoteTargetFromLocation,
} from "@/pages/library/libraryRoutes";
import { useLibraryWorkDetail } from "@/pages/library/useLibraryWorkDetail";
import { workLoadStatus, workRefusedByServer } from "@/pages/library/workLoadFailure";
import { OfflineWorkDetail } from "@/features/work-detail/offline/OfflineWorkDetail";
import { markDownloadUnavailable } from "@/features/work-detail/offline/useOfflineRemap";
import { useOfflineWork } from "@/hooks/useOfflineDownloads";
import { WorkLoadFailed } from "@/pages/library/WorkLoadFailed";

type WorkDetailRoute = { code: string | null; path: string; search: string };

function currentWorkDetailRoute(): WorkDetailRoute {
  const { pathname, search } = window.location;
  return { code: workDetailCodeFromLocation(pathname, search), path: pathname, search };
}

/**
 * The work detail page: a persisted work with its not-found and load-failure
 * states, or a work known only to a remote source. It belongs to the page it
 * was opened from, which supplies the location Back falls back to. One
 * instance serves every owner, so only the visible detail loads or follows
 * playback. Renders nothing while the location shows another page.
 */
export function WorkDetailPage({
  active,
  ownerPage,
  fallbackLocation,
  offline = false,
}: {
  active: boolean;
  ownerPage: PageID;
  fallbackLocation: string;
  /** Offline mode: a downloaded work opens from this device, and nothing is asked of the server. */
  offline?: boolean;
}) {
  const auth = useAuth();
  const toast = useToast();
  const { t } = useTranslation();
  const principalID = auth.user?.id ?? null;
  const [route, setRoute] = useState(currentWorkDetailRoute);
  const [sources, setSources] = useState<LibrarySource[]>([]);
  const sourcesLoaded = useRef(false);
  const [sourcesSettled, setSourcesSettled] = useState(false);

  useEffect(() => {
    const syncRoute = () => setRoute(currentWorkDetailRoute());
    window.addEventListener("popstate", syncRoute);
    window.addEventListener(NAVIGATION_EVENT, syncRoute);
    return () => {
      window.removeEventListener("popstate", syncRoute);
      window.removeEventListener(NAVIGATION_EVENT, syncRoute);
    };
  }, []);

  useEffect(() => {
    if (!active || offline || sourcesLoaded.current) return;
    return startLoad(
      (signal) => api.listLibrarySources(signal),
      {
        onSuccess: (items) => {
          sourcesLoaded.current = true;
          setSources(items);
          setSourcesSettled(true);
        },
        // A work still opens without its remote sources; the next visit asks again.
        onError: () => setSourcesSettled(true),
      },
      { reloadAfterOutage: true },
    );
  }, [active, offline]);

  const code = active ? route.code : null;
  const remoteOnly = code !== null && isRemoteOnlyWorkLocation(route.search);
  const remoteTarget = useMemo(
    () => (remoteOnly ? remoteTargetFromLocation(route.path, route.search, sources) : null),
    [remoteOnly, route.path, route.search, sources],
  );
  const resolveCode = useCallback(
    (resolvedCode: string | null) => setRoute((current) => ({ ...current, code: resolvedCode })),
    [],
  );
  const detail = useLibraryWorkDetail({
    principalID,
    selectedCode: remoteOnly || offline ? null : code,
    onCodeResolved: resolveCode,
  });
  // A downloaded work the server no longer has, or no longer shows this
  // account, keeps playing from this device with a mark on it.
  const downloaded = useOfflineWork(code);
  const serverRefused = workRefusedByServer(workLoadStatus(detail.loadError));
  const unavailableDownload = !offline && !remoteOnly && serverRefused && downloaded !== null;
  const downloadedCode = downloaded?.primaryCode ?? null;
  useEffect(() => {
    if (unavailableDownload && downloadedCode) void markDownloadUnavailable(downloadedCode);
  }, [downloadedCode, unavailableDownload]);

  if (code === null) return null;

  const back = () => navigateToHistoryReturn({ fallbackLocation });
  if (offline || unavailableDownload) return <OfflineWorkDetail primaryCode={downloadedCode ?? code} onBack={back} />;
  const openLibrary = () => {
    window.history.pushState({}, "", "/");
    window.dispatchEvent(new Event(NAVIGATION_EVENT));
  };
  const worksChanged = async () => announceWorkDetailWorksChanged();
  const updateUserState = async (
    workID: number,
    change: Parameters<typeof api.updateWorkUserState>[1],
    failed: string,
  ) => {
    try {
      const { listeningStatus, favorite, userRating } = await api.updateWorkUserState(workID, change);
      const patch = { listeningStatus, favorite, userRating };
      detail.patchWork(workID, patch);
      announceWorkDetailUserState({ ownerPage, workID, ...patch });
    } catch (error) {
      toast.notify(toastFromError(error, failed));
    }
  };
  const updateWorkStatus = (workID: number, status: ListeningStatus) =>
    updateUserState(workID, { listeningStatus: status }, t("failure.markSave"));
  const updateWorkRating = (workID: number, rating: number | null) =>
    updateUserState(workID, { userRating: rating }, t("failure.ratingSave"));

  if (remoteOnly) {
    if (remoteTarget === null) {
      return sourcesSettled ? <NotFoundPage onBack={back} onOpenLibrary={openLibrary} /> : <WorkDetailLoading />;
    }
    return (
      <Suspense fallback={<WorkDetailLoading />}>
        <RemoteOnlyWorkDetailController
          source={remoteTarget.source}
          sources={sources}
          code={remoteTarget.code}
          preview={remoteTarget.preview ?? null}
          onBack={back}
          onWorksChanged={worksChanged}
        />
      </Suspense>
    );
  }
  if (detail.loadFailure === "not_found") {
    return (
      <NotFoundPage
        title={t("library.workNotFound")}
        message={t("library.workUnavailableInLibrary", { code })}
        onBack={back}
        onOpenLibrary={openLibrary}
      />
    );
  }
  if (detail.loadFailure === "failed" && !detail.work) {
    return <WorkLoadFailed code={code} error={detail.loadError} onBack={back} onRetry={detail.retry} />;
  }
  // The previous work stays shown until the selected one arrives.
  const leavingWork = detail.work !== null && detail.work.primaryCode.toUpperCase() !== code.toUpperCase();
  return (
    <PageTitleHeldProvider value={leavingWork}>
      <Suspense fallback={<WorkDetailLoading />}>
        <PersistedWorkDetailController
          code={code}
          work={detail.work}
          workPreview={detail.preview}
          mediaLoading={detail.mediaLoading}
          mediaError={detail.mediaError}
          sources={sources}
          initialSourceIntent={detailSourceIntentFromLocation(route.search)}
          initialTrackedSourceID={detailTrackedSourceIDFromLocation(route.search)}
          initialRemoteCode={detailRemoteCodeFromLocation(route.search)}
          principalID={principalID}
          canForgetWork={auth.hasPermission("sources:write")}
          canSyncMetadata={auth.hasPermission("metadata:sync") && !auth.demoMode}
          onBack={back}
          onStatusChange={updateWorkStatus}
          onRatingChange={updateWorkRating}
          onPlay={() => {
            if (detail.work) announceWorkDetailPlay({ ownerPage, workID: detail.work.id });
          }}
          onWorkReload={detail.reload}
          onWorksChanged={worksChanged}
        />
      </Suspense>
    </PageTitleHeldProvider>
  );
}

function WorkDetailLoading() {
  const { t } = useTranslation();
  return (
    <div className="skeleton-reveal space-y-5" role="status" aria-label={t("app.loadingPage")}>
      <Skeleton className="h-9 w-24 rounded-md" />
      <div className="flex flex-col gap-5 lg:flex-row">
        <Skeleton className="aspect-[4/3] w-full rounded-lg lg:w-80" />
        <div className="flex-1 space-y-3">
          <Skeleton className="h-4 w-28" />
          <Skeleton className="h-8 w-3/4" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      </div>
      <Skeleton className="min-h-[22rem] rounded-lg" />
    </div>
  );
}
