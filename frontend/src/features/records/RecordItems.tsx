import type { RecordAsset, RecordFolder, RecordProgress } from "@/lib/api";

import { RecordFileList, RecordFolderTile, RecordPhotoTile, RecordVideoTile } from "./RecordGrid";
import { FolderRow, PhotoRow, RecordRows, VideoRow } from "./RecordRows";
import type { RecordViewMode } from "./recordViewMode";
import type { RecordFavoriteIds } from "./useRecordFavorites";

/** What the viewer can do with a listed item; an action they may not take is absent. */
export type RecordItemHandlers = {
  openFolder: (folder: RecordFolder) => void;
  openVideo: (id: number) => void;
  openPhoto: (id: number) => void;
  playAudio: (id: number) => void;
  /** Plays a video's sound in the global player from where it was left. */
  listenToVideo: (id: number) => void;
  /** Shows an item's details, its whole name among them. */
  folderInfo: (folder: RecordFolder) => void;
  fileInfo: (file: RecordAsset) => void;
  /** Marks an item as a favorite, or takes the mark away. */
  toggleFolderFavorite?: (folder: RecordFolder) => void;
  toggleFileFavorite?: (file: RecordAsset) => void;
  /** Reviews deleting an item. */
  deleteFolder?: (folder: RecordFolder) => void;
  deleteFile?: (file: RecordAsset) => void;
};

const none: readonly never[] = [];

/**
 * Record items of one or several kinds in the view the viewer chose, folders
 * first: tiles, with photos in a grid of their own, or rows. The other files
 * are a list under them in both. A phone's tiles are two to a line and its
 * photos three.
 */
export function RecordItems({
  folders = none,
  videos = none,
  photos = none,
  files = none,
  viewMode,
  phone,
  progress,
  favorites,
  on,
}: {
  folders?: readonly RecordFolder[];
  videos?: readonly RecordAsset[];
  photos?: readonly RecordAsset[];
  files?: readonly RecordAsset[];
  viewMode: RecordViewMode;
  phone: boolean;
  progress: ReadonlyMap<number, RecordProgress>;
  favorites: RecordFavoriteIds;
  on: RecordItemHandlers;
}) {
  const wide = [
    ...folders.map((folder) => {
      const key = `folder-${folder.id}`;
      const props = {
        folder,
        favorite: favorites.folders.has(folder.id),
        onOpen: on.openFolder,
        onFavorite: on.toggleFolderFavorite,
        onInfo: on.folderInfo,
        onDelete: on.deleteFolder,
      };
      return viewMode === "list" ? (
        <FolderRow key={key} {...props} />
      ) : (
        <RecordFolderTile key={key} phone={phone} {...props} />
      );
    }),
    ...videos.map((video) => {
      const props = {
        video,
        progress: progress.get(video.id),
        favorite: favorites.files.has(video.id),
        onOpen: on.openVideo,
        onListen: on.listenToVideo,
        onFavorite: on.toggleFileFavorite,
        onInfo: on.fileInfo,
        onDelete: on.deleteFile,
      };
      return viewMode === "list" ? (
        <VideoRow key={video.id} {...props} />
      ) : (
        <RecordVideoTile key={video.id} phone={phone} {...props} />
      );
    }),
  ];
  return (
    <div className="space-y-4">
      {viewMode === "list" ? (
        wide.length + photos.length > 0 && (
          <RecordRows>
            {wide}
            {photos.map((photo) => (
              <PhotoRow
                key={photo.id}
                photo={photo}
                favorite={favorites.files.has(photo.id)}
                onOpen={on.openPhoto}
                onFavorite={on.toggleFileFavorite}
                onInfo={on.fileInfo}
                onDelete={on.deleteFile}
              />
            ))}
          </RecordRows>
        )
      ) : (
        <>
          {wide.length > 0 && (
            <div className="grid grid-cols-2 gap-x-3 gap-y-4 md:grid-cols-3 xl:grid-cols-4">{wide}</div>
          )}
          {photos.length > 0 && (
            <div className="grid grid-cols-3 gap-1.5 sm:gap-2 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
              {photos.map((photo) => (
                <RecordPhotoTile
                  key={photo.id}
                  photo={photo}
                  favorite={favorites.files.has(photo.id)}
                  onOpen={on.openPhoto}
                />
              ))}
            </div>
          )}
        </>
      )}
      {files.length > 0 && (
        <RecordFileList
          phone={phone}
          files={files}
          progress={progress}
          favorites={favorites.files}
          onPlay={on.playAudio}
          onFavorite={on.toggleFileFavorite}
          onInfo={on.fileInfo}
          onDelete={on.deleteFile}
        />
      )}
    </div>
  );
}
