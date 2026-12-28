import { Check, Folder, Image as ImageIcon, Video } from "lucide-react";
import { memo, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import type { RecordAsset, RecordFolder, RecordProgress } from "@/lib/api";

import { FavoriteMark } from "./RecordFavorite";
import { FolderProgressBar, RecordItemMenu, RecordPicture, WatchedBar } from "./RecordGrid";
import { folderProgressCounts, watchedFraction } from "./recordProgress";
import { baseName, fileTypeLabel, formatFileSize, formatPlaybackTime } from "./recordsModel";

/** The list view's rows: one column on a phone, and as many as fit on a wider screen. */
export function RecordRows({ children }: { children: ReactNode }) {
  // The rows' padding hangs outside, so their pictures line up with the section heading.
  return (
    <div className="-mx-1.5 grid grid-cols-[repeat(auto-fill,minmax(min(100%,19rem),1fr))] gap-x-3 gap-y-1">
      {children}
    </div>
  );
}

/** One item of the list view: its picture, then its name over a muted line of facts, then its menu. */
function RecordRow({
  picture,
  name,
  favorite,
  details,
  onOpen,
  menu,
}: {
  picture: ReactNode;
  name: string;
  favorite: boolean;
  details: ReactNode;
  onOpen: () => void;
  menu: ReactNode;
}) {
  return (
    <div className="flex min-w-0 items-center rounded-lg pr-1 transition-colors hover:bg-muted/60">
      <button
        type="button"
        className="group flex min-w-0 flex-1 items-center gap-3 rounded-lg p-1.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring active:bg-muted"
        onClick={onOpen}
      >
        {picture}
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="line-clamp-3 break-words text-sm font-medium leading-snug group-hover:text-primary [overflow-wrap:anywhere]">
            {favorite && <FavoriteMark />}
            {name}
          </span>
          <span className="flex flex-wrap items-center gap-x-2 text-xs tabular-nums text-muted-foreground">
            {details}
          </span>
        </span>
      </button>
      {menu}
    </div>
  );
}

const rowPicture = "w-28";

/** The facts of a row's muted line; a line too long for a narrow phone breaks between them. */
function factLine(facts: readonly (string | null)[]) {
  return facts
    .filter(Boolean)
    .map((fact) => fact?.replace(/ /g, "\u00a0"))
    .join(" · ");
}

/** A video's length, type, and size on one line. */
export function videoFacts(video: RecordAsset, progress?: RecordProgress) {
  const duration = video.durationSeconds ?? progress?.durationSeconds;
  return factLine([
    duration ? formatPlaybackTime(duration) : null,
    fileTypeLabel(video.name),
    video.sizeBytes !== undefined ? formatFileSize(video.sizeBytes) : null,
  ]);
}

/** A photo's type, picture size, and file size on one line. */
export function photoFacts(photo: RecordAsset) {
  return factLine([
    fileTypeLabel(photo.name),
    photo.width && photo.height ? `${photo.width} × ${photo.height}` : null,
    photo.sizeBytes !== undefined ? formatFileSize(photo.sizeBytes) : null,
  ]);
}

export const FolderRow = memo(function FolderRow({
  folder,
  favorite,
  onOpen,
  onFavorite,
  onInfo,
  onDelete,
}: {
  folder: RecordFolder;
  favorite: boolean;
  onOpen: (folder: RecordFolder) => void;
  onFavorite?: (folder: RecordFolder) => void;
  onInfo: (folder: RecordFolder) => void;
  onDelete?: (folder: RecordFolder) => void;
}) {
  const { t } = useTranslation();
  const counts = folderProgressCounts(folder.progress);
  const cover = folder.artwork.backdropUrl ?? folder.artwork.posterUrl;
  const details = t("records.itemCount", { count: folder.childCount + folder.assetCount });
  const icon = <Folder className="h-6 w-6 text-primary/70" strokeWidth={1.5} aria-hidden="true" />;
  return (
    <RecordRow
      picture={
        <RecordPicture src={cover} icon={icon} className={rowPicture}>
          {counts && <FolderProgressBar counts={counts} />}
        </RecordPicture>
      }
      name={folder.name}
      favorite={favorite}
      details={details}
      onOpen={() => onOpen(folder)}
      menu={
        <RecordItemMenu
          name={folder.name}
          subject={{ title: folder.name, detail: details, media: <RecordPicture src={cover} icon={icon} /> }}
          favorite={favorite}
          onFavorite={onFavorite && (() => onFavorite(folder))}
          onInfo={() => onInfo(folder)}
          onDelete={onDelete && (() => onDelete(folder))}
        />
      }
    />
  );
});

export const VideoRow = memo(function VideoRow({
  video,
  progress,
  favorite,
  onOpen,
  onListen,
  onFavorite,
  onInfo,
  onDelete,
}: {
  video: RecordAsset;
  progress?: RecordProgress;
  favorite: boolean;
  onOpen: (id: number) => void;
  onListen: (id: number) => void;
  onFavorite?: (video: RecordAsset) => void;
  onInfo: (video: RecordAsset) => void;
  onDelete?: (video: RecordAsset) => void;
}) {
  const { t } = useTranslation();
  const fraction = watchedFraction(progress);
  const details = videoFacts(video, progress);
  const icon = <Video className="h-6 w-6 text-muted-foreground/70" strokeWidth={1.5} aria-hidden="true" />;
  return (
    <RecordRow
      picture={
        <RecordPicture src={video.thumbnailUrl} icon={icon} className={rowPicture}>
          {fraction !== null && <WatchedBar fraction={fraction} />}
        </RecordPicture>
      }
      name={baseName(video.name)}
      favorite={favorite}
      details={
        <>
          <span>{details}</span>
          {progress?.completed && (
            <span className="inline-flex items-center gap-1">
              <Check className="h-3 w-3" aria-hidden="true" />
              {t("records.watched")}
            </span>
          )}
        </>
      }
      onOpen={() => onOpen(video.id)}
      menu={
        <RecordItemMenu
          name={video.name}
          subject={{
            title: video.name,
            detail: details,
            media: <RecordPicture src={video.thumbnailUrl} icon={icon} />,
          }}
          favorite={favorite}
          onListen={() => onListen(video.id)}
          onFavorite={onFavorite && (() => onFavorite(video))}
          onInfo={() => onInfo(video)}
          onDelete={onDelete && (() => onDelete(video))}
        />
      }
    />
  );
});

export const PhotoRow = memo(function PhotoRow({
  photo,
  favorite,
  onOpen,
  onFavorite,
  onInfo,
  onDelete,
}: {
  photo: RecordAsset;
  favorite: boolean;
  onOpen: (id: number) => void;
  onFavorite?: (photo: RecordAsset) => void;
  onInfo: (photo: RecordAsset) => void;
  onDelete?: (photo: RecordAsset) => void;
}) {
  const details = photoFacts(photo);
  // A photo shows whole, whichever way it was taken, and in full when it has no thumbnail.
  const picture = (className?: string) => (
    <RecordPicture
      src={photo.thumbnailUrl}
      fallbackSrc={photo.streamUrl}
      icon={<ImageIcon className="h-6 w-6 text-muted-foreground/70" strokeWidth={1.5} aria-hidden="true" />}
      whole
      className={className}
    />
  );
  return (
    <RecordRow
      picture={picture(rowPicture)}
      name={baseName(photo.name)}
      favorite={favorite}
      details={details}
      onOpen={() => onOpen(photo.id)}
      menu={
        <RecordItemMenu
          name={photo.name}
          subject={{ title: photo.name, detail: details, media: picture() }}
          favorite={favorite}
          onFavorite={onFavorite && (() => onFavorite(photo))}
          onInfo={() => onInfo(photo)}
          onDelete={onDelete && (() => onDelete(photo))}
        />
      }
    />
  );
});
