import { type Dispatch, type SetStateAction, useEffect, useState } from "react";

import { workDetailCodeFromLocation } from "@/lib/workDetailNavigation";
import { loadWorkDetailStages } from "@/features/work-detail/loadWorkDetailStages";
import {
  getCachedWorkMedia,
  invalidateCachedWorkMedia,
  setCachedWorkMedia,
} from "@/features/work-detail/media/workMediaCache";
import { type WorkPreview } from "@/features/work-detail/workDetailShared";
import { api, type WorkDetail } from "@/lib/api";
import type { ClientPrincipalID } from "@/lib/clientStorageScope";
import { startLoad } from "@/lib/effectScope";

import { workLoadFailure } from "./workLoadFailure";
import { workPreviewFromHistory } from "./workPreviewHistory";

async function resolveAndOpenWork(
  code: string,
  principalID: ClientPrincipalID,
  setSelectedWork: Dispatch<SetStateAction<WorkDetail | null>>,
  setSelectedWorkPreview: (work: WorkPreview | null) => void,
  setSelectedCode: (code: string | null) => void,
  setMediaLoading: (loading: boolean) => void,
  setLoadFailed: (error: unknown) => void,
  setMediaError: (error: unknown) => void,
  signal: AbortSignal,
) {
  try {
    setMediaLoading(true);
    setLoadFailed(null);
    setMediaError(null);
    let resolvedCode = code;
    let resolvedID: number | null = null;
    await loadWorkDetailStages(
      code,
      principalID,
      signal,
      (work) => {
        resolvedCode = work.primaryCode;
        resolvedID = work.id;
        setSelectedWorkPreview(work);
        setSelectedWork(work);
      },
      (mediaItems) => setSelectedWork((current) => (current?.id === resolvedID ? { ...current, mediaItems } : current)),
      setMediaError,
    );
    if (signal.aborted) return;
    if (
      resolvedCode &&
      resolvedCode.toUpperCase() !== code.toUpperCase() &&
      workDetailCodeFromLocation(window.location.pathname, window.location.search)?.toUpperCase() === code.toUpperCase()
    ) {
      window.history.replaceState(window.history.state ?? {}, "", `/${resolvedCode}${window.location.search}`);
      setSelectedCode(resolvedCode);
      window.dispatchEvent(new Event("kikoto:navigation"));
    }
  } catch (error) {
    if (signal.aborted || (error instanceof DOMException && error.name === "AbortError")) return;
    setSelectedWork(null);
    setLoadFailed(error);
  } finally {
    if (!signal?.aborted) setMediaLoading(false);
  }
}

/**
 * Loads the work selected by the work detail route: its summary first, then
 * its media directory, so a directory failure keeps the rendered summary. The
 * history entry supplies a known work id and preview for a work opened from a
 * list.
 */
export function useLibraryWorkDetail({
  principalID,
  selectedCode,
  onCodeResolved,
}: {
  principalID: ClientPrincipalID;
  selectedCode: string | null;
  /** The selected code names another edition of the work that was loaded. */
  onCodeResolved: (code: string | null) => void;
}) {
  const [work, setWork] = useState<WorkDetail | null>(null);
  // Why the load produced no work; null while it has not failed.
  const [loadError, setLoadError] = useState<unknown>(null);
  const [loadAttempt, setLoadAttempt] = useState(0);
  const [preview, setPreview] = useState<WorkPreview | null>(() =>
    workPreviewFromHistory(workDetailCodeFromLocation(window.location.pathname, window.location.search)),
  );
  const [mediaLoading, setMediaLoading] = useState(false);
  const [mediaError, setMediaError] = useState<unknown>(null);

  useEffect(() => {
    if (selectedCode === null) {
      setWork(null);
      setLoadError(null);
      setMediaLoading(false);
      setMediaError(null);
      return;
    }
    setLoadError(null);
    setMediaError(null);
    const historyPreview = workPreviewFromHistory(selectedCode);
    const workID = historyPreview?.id ?? null;
    setPreview(historyPreview);
    if (workID !== null) {
      setMediaLoading(true);
      return startLoad(
        (signal) =>
          loadWorkDetailStages(
            workID,
            principalID,
            signal,
            setWork,
            (mediaItems) => setWork((current) => (current?.id === workID ? { ...current, mediaItems } : current)),
            setMediaError,
            () =>
              resolveAndOpenWork(
                selectedCode,
                principalID,
                setWork,
                setPreview,
                onCodeResolved,
                setMediaLoading,
                setLoadError,
                setMediaError,
                signal,
              ),
          ),
        {
          onError: (error) => {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
              setWork(null);
              setLoadError(error);
            }
          },
          onSettled: () => setMediaLoading(false),
        },
      );
    }
    return startLoad((signal) =>
      resolveAndOpenWork(
        selectedCode,
        principalID,
        setWork,
        setPreview,
        onCodeResolved,
        setMediaLoading,
        setLoadError,
        setMediaError,
        signal,
      ),
    );
  }, [principalID, selectedCode, loadAttempt, onCodeResolved]);

  const reload = async (workID: number, includeMedia = false) => {
    const detail = await api.getWorkSummary(workID);
    let mediaItems = getCachedWorkMedia(workID, principalID) ?? (work?.id === workID ? work.mediaItems : []);
    if (includeMedia) {
      invalidateCachedWorkMedia(workID, principalID);
      const media = await api.getWorkMedia(workID);
      mediaItems = media.mediaItems;
      setCachedWorkMedia(workID, principalID, mediaItems);
    }
    setWork({ ...detail, mediaItems });
  };

  const patchWork = (workID: number, patch: Partial<WorkDetail>) => {
    setWork((item) => (item?.id === workID ? { ...item, ...patch } : item));
  };

  return {
    work,
    preview,
    loadError,
    loadFailure: loadError === null ? null : workLoadFailure(loadError),
    retry: () => setLoadAttempt((attempt) => attempt + 1),
    mediaLoading,
    mediaError,
    reload,
    patchWork,
  };
}

export type LibraryWorkDetailState = ReturnType<typeof useLibraryWorkDetail>;
