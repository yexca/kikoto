import { Folder, Image as ImageIcon, Music, Video } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import type { RecordAsset, RecordFavorites, RecordProgress } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";

import {
  FolderProgressBar,
  plainTileAction,
  RecordFileList,
  RecordItemMenu,
  RecordPicture,
  RecordSection,
  tileFocus,
  WatchedBar,
} from "./RecordGrid";
import type { RecordItemHandlers } from "./RecordItems";
import { photoFacts, videoFacts } from "./RecordRows";
import { folderProgressCounts, watchedFraction } from "./recordProgress";
import { baseName } from "./recordsModel";
import type { RecordFavoriteIds } from "./useRecordFavorites";

/** One line of small tiles that scrolls sideways and runs to the edges of a phone's screen. */
function RecordStrip({ children }: { children: ReactNode }) {
  return (
    <ul className="scrollbar-hidden -mx-4 -mt-1 flex gap-3 overflow-x-auto overflow-y-hidden overscroll-x-contain px-4 py-1">
      {children}
    </ul>
  );
}

function RecordStripTile({
  picture,
  name,
  caption,
  menu,
  onOpen,
}: {
  picture: ReactNode;
  name: string;
  caption?: string;
  menu?: ReactNode;
  onOpen: () => void;
}) {
  return (
    <li className="relative w-36 shrink-0">
      <button
        type="button"
        className={cn("group flex w-full min-w-0 flex-col gap-1.5", tileFocus)}
        title={name}
        onClick={onOpen}
      >
        {picture}
        <span className={cn("block w-full min-w-0 px-0.5", menu && "pr-7")}>
          <span className="block truncate text-sm font-medium group-hover:text-primary">{name}</span>
          {caption && <span className="block truncate text-xs text-muted-foreground">{caption}</span>}
        </span>
      </button>
      {/* The menu sits beside the name, outside the tile's button. */}
      {menu && <div className="absolute -bottom-0.5 right-0">{menu}</div>}
    </li>
  );
}

const stripPicture = "w-full rounded-lg";

/** The folder a file is in, from its path in the record root; none for a file at the top. */
function folderOf(asset: RecordAsset) {
  return asset.relativePath?.split("/").filter(Boolean).slice(-2, -1)[0];
}

/** Continue watching as a strip on the phone's root page: each unfinished file under the folder it is in. */
export function RecordContinueStrip({
  assets,
  onOpen,
}: {
  assets: readonly RecordAsset[];
  onOpen: (asset: RecordAsset) => void;
}) {
  const { t } = useTranslation();
  return (
    <RecordSection phone title={t("records.sections.continue")} count={assets.length}>
      <RecordStrip>
        {assets.map((asset) => {
          const fraction = watchedFraction(asset.progress);
          const Icon = asset.kind === "audio" ? Music : Video;
          return (
            <RecordStripTile
              key={asset.id}
              name={baseName(asset.name)}
              caption={folderOf(asset)}
              onOpen={() => onOpen(asset)}
              picture={
                <RecordPicture
                  src={asset.thumbnailUrl}
                  icon={<Icon className="h-6 w-6 text-muted-foreground/70" strokeWidth={1.5} aria-hidden="true" />}
                  className={stripPicture}
                >
                  {fraction !== null && <WatchedBar fraction={fraction} />}
                </RecordPicture>
              }
            />
          );
        })}
      </RecordStrip>
    </RecordSection>
  );
}

/**
 * The open folder's favorites on a phone, in either view: its folders, videos,
 * and photos as one strip, so they take one line above the sections that hold
 * them, and its other files as a list under it.
 */
export function RecordFavoritesStrip({
  favorites,
  count,
  ids,
  progress,
  on,
}: {
  favorites: RecordFavorites;
  count: number;
  ids: RecordFavoriteIds;
  progress: ReadonlyMap<number, RecordProgress>;
  on: RecordItemHandlers;
}) {
  const { t } = useTranslation();
  const { toggleFolderFavorite, toggleFileFavorite, deleteFolder, deleteFile } = on;
  const { folders, videos, photos, files } = favorites;
  const fileActions = (file: RecordAsset) => ({
    favorite: true,
    onFavorite: toggleFileFavorite && (() => toggleFileFavorite(file)),
    onInfo: () => on.fileInfo(file),
    onDelete: deleteFile && (() => deleteFile(file)),
    triggerClassName: plainTileAction,
  });
  return (
    <RecordSection phone title={t("records.sections.favorites")} count={count}>
      {folders.length + videos.length + photos.length > 0 && (
        <RecordStrip>
          {folders.map((folder) => {
            const counts = folderProgressCounts(folder.progress);
            const cover = folder.artwork.backdropUrl ?? folder.artwork.posterUrl;
            const icon = <Folder className="h-6 w-6 text-primary/70" strokeWidth={1.5} aria-hidden="true" />;
            return (
              <RecordStripTile
                key={`folder-${folder.id}`}
                name={folder.name}
                onOpen={() => on.openFolder(folder)}
                picture={
                  <RecordPicture src={cover} icon={icon} className={stripPicture}>
                    {counts && <FolderProgressBar counts={counts} />}
                  </RecordPicture>
                }
                menu={
                  <RecordItemMenu
                    name={folder.name}
                    subject={{
                      title: folder.name,
                      detail: t("records.itemCount", { count: folder.childCount + folder.assetCount }),
                      media: <RecordPicture src={cover} icon={icon} />,
                    }}
                    favorite
                    onFavorite={toggleFolderFavorite && (() => toggleFolderFavorite(folder))}
                    onInfo={() => on.folderInfo(folder)}
                    onDelete={deleteFolder && (() => deleteFolder(folder))}
                    triggerClassName={plainTileAction}
                  />
                }
              />
            );
          })}
          {videos.map((video) => {
            const watched = progress.get(video.id);
            const fraction = watchedFraction(watched);
            const icon = <Video className="h-6 w-6 text-muted-foreground/70" strokeWidth={1.5} aria-hidden="true" />;
            return (
              <RecordStripTile
                key={video.id}
                name={baseName(video.name)}
                onOpen={() => on.openVideo(video.id)}
                picture={
                  <RecordPicture src={video.thumbnailUrl} icon={icon} className={stripPicture}>
                    {fraction !== null && <WatchedBar fraction={fraction} />}
                  </RecordPicture>
                }
                menu={
                  <RecordItemMenu
                    {...fileActions(video)}
                    name={video.name}
                    subject={{
                      title: video.name,
                      detail: videoFacts(video, watched),
                      media: <RecordPicture src={video.thumbnailUrl} icon={icon} />,
                    }}
                    onListen={() => on.listenToVideo(video.id)}
                  />
                }
              />
            );
          })}
          {photos.map((photo) => {
            const picture = (className?: string) => (
              <RecordPicture
                src={photo.thumbnailUrl}
                fallbackSrc={photo.streamUrl}
                icon={<ImageIcon className="h-6 w-6 text-muted-foreground/70" strokeWidth={1.5} aria-hidden="true" />}
                className={className}
              />
            );
            return (
              <RecordStripTile
                key={photo.id}
                name={baseName(photo.name)}
                onOpen={() => on.openPhoto(photo.id)}
                picture={picture(stripPicture)}
                menu={
                  <RecordItemMenu
                    {...fileActions(photo)}
                    name={photo.name}
                    subject={{ title: photo.name, detail: photoFacts(photo), media: picture() }}
                  />
                }
              />
            );
          })}
        </RecordStrip>
      )}
      {files.length > 0 && (
        <RecordFileList
          phone
          files={files}
          progress={progress}
          favorites={ids.files}
          onPlay={on.playAudio}
          onFavorite={toggleFileFavorite}
          onInfo={on.fileInfo}
          onDelete={deleteFile}
        />
      )}
    </RecordSection>
  );
}
