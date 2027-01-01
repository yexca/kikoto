import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { useAuth } from "@/auth/AuthProvider";
import { DemoRecordNotice } from "@/components/DemoReadOnlyNotice";
import { FailureNotice } from "@/components/failure/FailureNotice";
import { usePageTitle } from "@/components/pageTitle";
import { Notice } from "@/components/ui/notice";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";
import { useStableCallback } from "@/hooks/useStableCallback";
import type { RecordAsset, RecordFolder, RecordProgress, RecordRoot } from "@/lib/api";
import { useLibraryPlayer, type QueueStart } from "@/player/PlayerProvider";
import { RECORD_PROGRESS_SAVED_EVENT, type RecordProgressSavedDetail } from "@/player/recordTrackProgress";

import { RecordDeleteDialog, type RecordDeleteTarget } from "./RecordDeleteDialog";
import { RecordSection, RecordSectionMore } from "./RecordGrid";
import { recordPlaylistItem } from "./recordPlaylist";
import { RecordInfoDialog, type RecordInfoTarget } from "./RecordInfoDialog";
import { RecordItems, type RecordItemHandlers } from "./RecordItems";
import { RECORD_FOLDER_CHANGED_EVENT } from "./QueuedRecordVideo";
import type { RecordMediaPlayerProps } from "./RecordMediaPlayer";
import { RecordPageVideo } from "./RecordPageVideo";
import { RecordPhotoViewer } from "./RecordPhotoViewer";
import { RecordPhoneTitle, RecordPhoneToolbar } from "./RecordPhoneHeader";
import { RecordEmptyNotice, RecordLoading, RecordRetryNotice, RecordSetupNotice } from "./RecordStates";
import { RecordContinueStrip, RecordFavoritesStrip } from "./RecordStrip";
import { RecordsToolbar } from "./RecordsToolbar";
import {
  closeOverlayNavigation,
  openContinueFolderNavigation,
  openCrumbNavigation,
  openFolderNavigation,
  openFolderVideoNavigation,
  openOverlayNavigation,
  shrinkOverlayNavigation,
  stepOverlayNavigation,
} from "./recordsLocation";
import { recordPlayerTrack, recordTrackLocationId } from "./recordPlayerTrack";
import { resumePosition } from "./recordProgress";
import { useRecordViewMode } from "./recordViewMode";
import { baseName, crumbFromFolder, siblingIds } from "./recordsModel";
import { useRecordFavorites } from "./useRecordFavorites";
import { useRecordRoot, useRecordSiblings, useRecordTree } from "./useRecordLibrary";
import { useRecordContinue, useRecordProgress } from "./useRecordProgress";
import { useRecordScan } from "./useRecordScan";
import { useRecordsLocation } from "./useRecordsLocation";

const noMedia: readonly RecordAsset[] = [];

/** The sections in the order a folder shows them; its audio files are among the files. */
const shownSectionNames = ["folders", "videos", "photos", "files"] as const;

function isEditableElement(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}

/**
 * The Record surface: a folder browser over the independent record root with
 * its own full-screen video player and photo viewer. Audio files, and a
 * video's sound on request, play in the global player with the folder's other
 * files of the same kind as the queue. An account that may delete files moves
 * a file or a folder to the record trash after a review. Any file or folder shows its details, its whole
 * name among them, from its More menu. The folder's favorites are listed once
 * more above its sections, which keep every item in its place. The folder and
 * any open overlay live in the URL, so Back, Forward, and reload keep the place.
 */
export function RecordsBrowser({ librarySettingsPath }: { librarySettingsPath: string }) {
  const auth = useAuth();
  const { t } = useTranslation();
  const phone = useMobileNavigationLayout();
  const [viewMode, setViewMode] = useRecordViewMode();
  const demo = auth.demoMode;
  const canScan = auth.hasPermission("library:write");
  const canOpenRun = auth.hasPermission("workflows:run");
  // Demo reviews a deletion without making it, and saves no progress.
  const canDelete = demo || auth.hasPermission("downloads:manage");
  const canSaveProgress = !demo && auth.hasPermission("playback:use");
  const { location, historyState, navigate } = useRecordsLocation();
  const { state: rootState, reload: reloadRoot } = useRecordRoot(true);
  const root: RecordRoot | null = rootState.status === "ready" ? rootState.root : null;
  // A root that lost its marker keeps its catalog and is browsed as usual.
  const online = root?.state === "online" || root?.state === "marker_missing";
  const {
    tree,
    trail,
    version,
    loadMore,
    readWhole,
    showFavorites,
    reload: reloadTree,
  } = useRecordTree(location.folderId, historyState, online);
  const scan = useRecordScan({
    activity: rootState.status === "ready" ? rootState.activity : null,
    reloadRoot,
    onFinished: reloadTree,
  });
  // An audio file the Continue list asked for, played once its folder's listing arrives.
  const [pendingAudio, setPendingAudio] = useState<RecordAsset | null>(null);
  const player = useLibraryPlayer();
  // The track playing now, read when a section's later pages arrive for the queue.
  const currentTrackRef = useRef(player.currentTrack);
  useLayoutEffect(() => {
    currentTrackRef.current = player.currentTrack;
  });

  const listing = tree.status === "ready" && tree.folderId === location.folderId ? tree : null;
  const sections = listing?.sections ?? null;
  const listedFolder = listing?.folder ?? null;
  const favorites = listing?.favorites ?? null;
  const { ids: favoriteIds, toggle: toggleFavorite } = useRecordFavorites({
    folderId: location.folderId,
    listedFolderId: listedFolder?.id ?? 0,
    favorites,
    show: showFavorites,
  });
  // A server older than the favorites lists none, so nothing offers to add one.
  const canFavorite = !demo && favorites !== null && auth.hasPermission("favorites:write");
  const toggleFileFavorite = useStableCallback((asset: RecordAsset) => toggleFavorite("file", asset.id));
  const toggleFolderFavorite = useStableCallback((folder: RecordFolder) => toggleFavorite("folder", folder.id));

  const playableItems = useMemo(
    () =>
      sections
        ? [
            ...sections.videos.items,
            ...sections.audio.items,
            ...sections.files.items.filter((item) => item.kind === "audio"),
            // A favorite may be on a page of its section not read yet.
            ...(favorites ? [...favorites.videos, ...favorites.files] : noMedia),
          ]
        : noMedia,
    [favorites, sections],
  );
  const { progress, remember } = useRecordProgress(location.folderId, playableItems);
  const [savedToken, setSavedToken] = useState(0);
  const continueAssets = useRecordContinue(online && location.overlay === null, savedToken);
  const placement = useRecordSiblings(location.overlay?.assetId ?? null, version);

  const openFolder = useStableCallback((folder: RecordFolder) => {
    navigate((at) => openFolderNavigation(at, trail, crumbFromFolder(folder)));
    window.scrollTo({ top: 0 });
  });
  const openCrumb = useStableCallback((index: number) => {
    navigate((at) => openCrumbNavigation(at, trail, index));
    window.scrollTo({ top: 0 });
  });
  const openVideo = useStableCallback((id: number) =>
    navigate((at, state) => openOverlayNavigation(at, state, { kind: "video", assetId: id })),
  );
  const openPhoto = useStableCallback((id: number) =>
    navigate((at, state) => openOverlayNavigation(at, state, { kind: "photo", assetId: id })),
  );
  // The file stepped to, which the viewer shows at once even where the listing has not read it.
  const [steppedTo, setSteppedTo] = useState<RecordAsset | null>(null);
  const stepOverlay = (id: number) => {
    setSteppedTo([overlaySiblings?.previous, overlaySiblings?.next].find((asset) => asset?.id === id) ?? null);
    navigate((at, state) => stepOverlayNavigation(at, state, id));
  };
  const closeOverlay = () => navigate((at, state) => closeOverlayNavigation(at, state));
  const shrinkVideo = () => navigate((at, state) => shrinkOverlayNavigation(at, state));
  const rememberProgress = useStableCallback((id: number, value: RecordProgress) => {
    remember(id, value);
    setSavedToken((token) => token + 1);
  });
  // The global player saves the position of the Record file it plays.
  useEffect(() => {
    const saved = (event: Event) => {
      const detail = (event as CustomEvent<RecordProgressSavedDetail>).detail;
      if (detail) rememberProgress(detail.assetId, detail.progress);
    };
    window.addEventListener(RECORD_PROGRESS_SAVED_EVENT, saved);
    return () => window.removeEventListener(RECORD_PROGRESS_SAVED_EVENT, saved);
  }, [rememberProgress]);
  // A video opened from the global player over this page changed its folder.
  const reloadChanged = useStableCallback(reloadTree);
  useEffect(() => {
    window.addEventListener(RECORD_FOLDER_CHANGED_EVENT, reloadChanged);
    return () => window.removeEventListener(RECORD_FOLDER_CHANGED_EVENT, reloadChanged);
  }, [reloadChanged]);

  const openFolderCrumb = trail.length > 0 ? trail[trail.length - 1] : undefined;
  const folderName = openFolderCrumb?.name ?? t("nav.record");
  const tracksOf = (items: readonly RecordAsset[]) =>
    items.map((item) => recordPlayerTrack(item, folderName, progress.get(item.id) ?? item.progress));
  // Plays `items` in the global player from `id`, at `start` or where it was left.
  const playTracks = useStableCallback((items: readonly RecordAsset[], id: number, start?: QueueStart) => {
    const item = items.find((candidate) => candidate.id === id);
    if (!item) return;
    player.playQueue(
      tracksOf(items),
      recordTrackLocationId(id),
      start ?? resumePosition(progress.get(id) ?? item.progress) ?? 0,
    );
  });
  // Counts the plays this page starts; a section read finishing after a later one does nothing.
  const playRequestRef = useRef(0);
  /**
   * Plays a section's files from `id`. A file already listed plays at once,
   * and the section's later pages join the queue as they arrive, unless
   * something else plays by then; a file not listed yet plays once the
   * section is read.
   */
  const playSection = useStableCallback((name: "audio" | "videos", id: number, start?: QueueStart) => {
    const section = sections?.[name];
    if (!section) return;
    const request = ++playRequestRef.current;
    if (!section.items.some((item) => item.id === id)) {
      void readWhole(name)
        .then((whole) => {
          if (whole && request === playRequestRef.current) playTracks(whole, id, start);
        })
        .catch(() => undefined);
      return;
    }
    playTracks(section.items, id, start);
    if (!section.next) return;
    const queued = new Set(section.items.map((item) => item.id));
    void readWhole(name)
      .then((whole) => {
        if (!whole || request !== playRequestRef.current) return;
        const rest = whole.filter((item) => !queued.has(item.id));
        const playing = currentTrackRef.current?.locationId;
        if (rest.length > 0 && whole.some((item) => recordTrackLocationId(item.id) === playing)) {
          player.appendQueue(tracksOf(rest));
        }
      })
      .catch(() => undefined);
  });
  const playAudio = useStableCallback((id: number) => playSection("audio", id));
  // A video tile plays its sound from where the video was left.
  const listenToVideoTile = useStableCallback((id: number) => playSection("videos", id));

  const openContinue = (asset: RecordAsset) => {
    if (asset.kind === "audio") {
      setPendingAudio(asset);
      if (asset.folderId !== location.folderId) navigate((at) => openContinueFolderNavigation(at, asset.folderId));
      return;
    }
    navigate((at) => openFolderVideoNavigation(at, asset.folderId, asset.id));
  };
  useEffect(() => {
    if (!pendingAudio) return;
    // Leaving the folder, or a folder listing that fails, drops the request.
    if (
      location.folderId !== pendingAudio.folderId ||
      (tree.status === "error" && tree.folderId === pendingAudio.folderId)
    ) {
      setPendingAudio(null);
      return;
    }
    if (!sections || listing?.folderId !== pendingAudio.folderId) return;
    const asset = pendingAudio;
    setPendingAudio(null);
    const request = ++playRequestRef.current;
    void readWhole("audio")
      .then((whole) => {
        if (!whole || request !== playRequestRef.current) return;
        if (whole.some((item) => item.id === asset.id)) playTracks(whole, asset.id);
        else
          player.playQueue(
            [recordPlayerTrack(asset, folderName, asset.progress)],
            recordTrackLocationId(asset.id),
            resumePosition(asset.progress) ?? 0,
          );
      })
      .catch(() => undefined);
  }, [folderName, listing?.folderId, location.folderId, pendingAudio, playTracks, player, readWhole, sections, tree]);

  const overlay = location.overlay;
  const overlaySection = overlay && sections ? (overlay.kind === "video" ? sections.videos : sections.photos) : null;
  const placed = overlay && placement?.siblings?.asset.id === overlay.assetId ? placement.siblings : null;
  const overlayFavorites = overlay && favorites ? (overlay.kind === "video" ? favorites.videos : favorites.photos) : [];
  const overlayListed = overlaySection?.items.find((item) => item.id === overlay?.assetId);
  const overlayAsset =
    placed?.asset ??
    overlayListed ??
    [...overlayFavorites, steppedTo].find((item) => item && item.id === overlay?.assetId) ??
    null;
  usePageTitle(overlay ? (overlayAsset ? baseName(overlayAsset.name) : undefined) : openFolderCrumb?.name);
  // The marks of the listing say nothing of a file in another folder, which an edited address can open.
  const favoriteOverlay =
    canFavorite && overlayAsset && overlaySection?.items[0]?.folderId === overlayAsset.folderId
      ? () => toggleFileFavorite(overlayAsset)
      : undefined;
  // The server places the open file in its whole section; until it answers, the listed files stand in,
  // and a favorite past the pages read has no place yet.
  const overlaySiblings =
    overlay && overlaySection && overlayAsset
      ? placed
        ? {
            index: placed.index,
            total: placed.total,
            previous: placed.previous ?? null,
            next: placed.next ?? null,
            previousId: placed.previous?.id ?? null,
            nextId: placed.next?.id ?? null,
          }
        : {
            index: overlayListed ? overlaySection.items.indexOf(overlayListed) : null,
            total: overlaySection.total,
            previous: neighbour(overlaySection.items, overlayAsset.id, "previous"),
            next: neighbour(overlaySection.items, overlayAsset.id, "next"),
            previousId: siblingIds(overlaySection.items, overlayAsset.id).previous,
            nextId: siblingIds(overlaySection.items, overlayAsset.id).next,
          }
      : null;

  // The file or folder whose details are open.
  const [inspecting, setInspecting] = useState<RecordInfoTarget | null>(null);
  const inspectAsset = useStableCallback((asset: RecordAsset) => setInspecting({ kind: "file", asset }));
  const inspectFolder = useStableCallback((folder: RecordFolder) => setInspecting({ kind: "folder", folder }));

  // The file or folder whose deletion is under review.
  const [deleting, setDeleting] = useState<RecordDeleteTarget | null>(null);
  const reviewDelete = useStableCallback((asset: RecordAsset) => setDeleting({ kind: "file", asset }));
  const reviewFolderDelete = useStableCallback((folder: RecordFolder) => setDeleting({ kind: "folder", folder }));
  // A deleted file open in the viewer gives way to its next sibling, or the previous one.
  const finishDelete = (target: RecordDeleteTarget) => {
    setDeleting(null);
    const open = location.overlay;
    const asset = target.kind === "file" ? target.asset : null;
    if (asset && open && open.assetId === asset.id) {
      const target = overlaySiblings?.nextId ?? overlaySiblings?.previousId ?? null;
      if (target === null) closeOverlay();
      else navigate((at, state) => stepOverlayNavigation(at, state, target));
    }
    reloadTree();
    setSavedToken((token) => token + 1);
  };

  const startScan = () => {
    void scan.start();
  };

  useEffect(() => {
    if (!online || trail.length === 0 || location.overlay !== null) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Backspace" || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (isEditableElement(event.target)) return;
      if (document.querySelector("[role='dialog'], [aria-modal='true']")) return;
      event.preventDefault();
      openCrumb(trail.length - 2);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [location.overlay, online, openCrumb, trail.length]);

  const inspectOpenFolder = listedFolder ? () => inspectFolder(listedFolder) : undefined;
  const phoneTitle = phone ? (
    <RecordPhoneTitle trail={trail} onOpenCrumb={openCrumb} onFolderInfo={inspectOpenFolder} />
  ) : null;

  if (rootState.status === "loading") {
    return (
      <>
        {phoneTitle}
        <RecordLoading label={t("records.loading")} />
      </>
    );
  }
  if (rootState.status === "error" || !root) {
    return (
      <>
        {phoneTitle}
        <FailureNotice
          title={t("records.rootErrorTitle")}
          error={rootState.status === "error" ? rootState.error : undefined}
          onRetry={() => void reloadRoot()}
        />
      </>
    );
  }
  if (root.state === "unconfigured") {
    const administrator = auth.user?.role === "admin" || auth.user?.role === "super_admin";
    return (
      <>
        {phoneTitle}
        <RecordSetupNotice settingsPath={administrator ? librarySettingsPath : null} />
      </>
    );
  }
  if (root.state !== "online" && root.state !== "marker_missing") {
    const offline = root.state === "offline";
    return (
      <>
        {phoneTitle}
        <RecordRetryNotice
          title={offline ? t("records.offlineTitle") : t("records.unreadableTitle")}
          message={offline ? t("records.offlineMessage") : t("records.unreadableMessage")}
          onRetry={() => void reloadRoot()}
        />
      </>
    );
  }

  const overlayVideo = overlay?.kind === "video" ? overlayAsset : null;
  const overlayPhoto = overlay?.kind === "photo" ? overlayAsset : null;
  const shownSections = sections ? shownSectionNames.filter((name) => sections[name].total > 0) : [];
  const isEmpty = sections !== null && shownSections.length === 0;
  const favoriteCount = favoriteIds.folders.size + favoriteIds.files.size;
  const scanBusy =
    scan.state.status === "queueing" || scan.state.status === "queued" || scan.state.status === "running";
  const showSectionHeadings = shownSections.length > 1 || favoriteCount > 0;
  // The end of a section with more to read reads the next page as it nears the viewport.
  const more = (name: (typeof shownSectionNames)[number]) => {
    const section = sections?.[name];
    return section?.next ? (
      <RecordSectionMore loading={section.loading} error={section.error} onMore={() => loadMore(name)} />
    ) : null;
  };

  const videoPlayer: RecordMediaPlayerProps | null =
    overlayVideo && overlaySiblings
      ? {
          asset: overlayVideo,
          subtitle: overlayVideo.subtitle,
          index: overlaySiblings.index,
          total: overlaySiblings.total,
          previousId: overlaySiblings.previousId,
          nextId: overlaySiblings.nextId,
          playlist:
            overlaySection &&
            overlaySection.items.length > 1 &&
            overlaySection.items[0].folderId === overlayVideo.folderId
              ? {
                  items: overlaySection.items.map((item) =>
                    recordPlaylistItem(item, progress.get(item.id) ?? item.progress, t),
                  ),
                  current: String(overlayVideo.id),
                  onSelect: (key) => stepOverlay(Number(key)),
                  more: more("videos"),
                }
              : undefined,
          knownProgress: progress.get(overlayVideo.id) ?? overlayVideo.progress,
          canSaveProgress,
          favorite: favoriteIds.files.has(overlayVideo.id),
          onFavorite: favoriteOverlay,
          onStep: stepOverlay,
          onListen: (start) => playSection("videos", overlayVideo.id, start),
          onInfo: () => inspectAsset(overlayVideo),
          onDelete: canDelete ? () => reviewDelete(overlayVideo) : undefined,
          onClose: closeOverlay,
          onProgressSaved: rememberProgress,
        }
      : null;

  const items = {
    viewMode,
    phone,
    progress,
    favorites: favoriteIds,
    on: {
      openFolder,
      openVideo,
      openPhoto,
      playAudio,
      listenToVideo: listenToVideoTile,
      folderInfo: inspectFolder,
      fileInfo: inspectAsset,
      toggleFolderFavorite: canFavorite ? toggleFolderFavorite : undefined,
      toggleFileFavorite: canFavorite ? toggleFileFavorite : undefined,
      deleteFolder: canDelete ? reviewFolderDelete : undefined,
      deleteFile: canDelete ? reviewDelete : undefined,
    } satisfies RecordItemHandlers,
  };

  const toolbar = {
    trail,
    continueAssets,
    canOpenRun,
    scan: scan.state,
    viewMode,
    onViewModeChange: setViewMode,
    onOpenCrumb: openCrumb,
    onOpenContinue: openContinue,
  };

  return (
    <div className="space-y-4">
      {phoneTitle}
      {demo && <DemoRecordNotice />}
      {root.state === "marker_missing" && (
        <Notice role="status" tone="warning">
          {t("records.markerMissingNotice")}
        </Notice>
      )}
      {/* The phone header names the open folder, so a phone draws no heading. */}
      {phone && trail.length > 0 && <h2 className="sr-only">{folderName || t("records.unknownFolder")}</h2>}
      {phone ? (
        <RecordPhoneToolbar
          {...toolbar}
          atRoot={location.folderId === 0}
          joinsHeader={!demo && root.state === "online"}
        />
      ) : (
        <RecordsToolbar {...toolbar} onFolderInfo={inspectOpenFolder} />
      )}
      {phone && location.folderId === 0 && continueAssets.length > 0 && (
        // As far from the sections below as they are from each other.
        <div className="mb-6">
          <RecordContinueStrip assets={continueAssets} onOpen={openContinue} />
        </div>
      )}

      {tree.status === "ready" && tree.refreshError !== undefined && (
        <FailureNotice
          size="line"
          title={t("records.folderErrorTitle")}
          error={tree.refreshError}
          onRetry={reloadTree}
        />
      )}
      {tree.status === "error" ? (
        <FailureNotice title={t("records.folderErrorTitle")} error={tree.error} onRetry={reloadTree} />
      ) : !sections ? (
        <RecordLoading label={t("records.loadingFolder")} />
      ) : isEmpty ? (
        <RecordEmptyNotice
          neverScanned={location.folderId === 0 && !root.lastScannedAt}
          canScan={canScan}
          scanning={scanBusy}
          onScan={startScan}
        />
      ) : (
        <div className={phone ? "space-y-6" : "space-y-8"}>
          {favorites &&
            favoriteCount > 0 &&
            (phone ? (
              <RecordFavoritesStrip
                favorites={favorites}
                count={favoriteCount}
                ids={favoriteIds}
                progress={progress}
                on={items.on}
              />
            ) : (
              <RecordSection phone={phone} title={t("records.sections.favorites")} count={favoriteCount}>
                <RecordItems {...favorites} {...items} />
              </RecordSection>
            ))}
          {shownSections.map((name) => (
            <RecordSection
              key={name}
              phone={phone}
              title={t(`records.sections.${name}`)}
              count={sections[name].total}
              heading={showSectionHeadings}
            >
              <RecordItems {...{ [name]: sections[name].items }} {...items} />
              {more(name)}
            </RecordSection>
          ))}
        </div>
      )}

      <RecordPageVideo video={videoPlayer} overlayOpen={overlay !== null} onShrink={shrinkVideo} onReturn={openVideo} />
      {overlayPhoto && overlaySiblings && (
        <RecordPhotoViewer
          photo={overlayPhoto}
          index={overlaySiblings.index}
          total={overlaySiblings.total}
          previous={overlaySiblings.previous}
          next={overlaySiblings.next}
          favorite={favoriteIds.files.has(overlayPhoto.id)}
          onFavorite={favoriteOverlay}
          onStep={stepOverlay}
          onInfo={() => inspectAsset(overlayPhoto)}
          onDelete={canDelete ? () => reviewDelete(overlayPhoto) : undefined}
          onClose={closeOverlay}
        />
      )}
      {inspecting && <RecordInfoDialog target={inspecting} onClose={() => setInspecting(null)} />}
      {deleting && (
        <RecordDeleteDialog target={deleting} demo={demo} onCancel={() => setDeleting(null)} onDeleted={finishDelete} />
      )}
    </div>
  );
}

function neighbour<T extends { id: number }>(items: readonly T[], id: number, side: "previous" | "next") {
  const target = siblingIds(items, id)[side];
  return target === null ? null : (items.find((item) => item.id === target) ?? null);
}
