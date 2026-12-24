import { Check, Folder, Image as ImageIcon, Video } from "lucide-react";
import { memo, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import type { RecordAsset, RecordFolder, RecordProgress } from "@/lib/api";

import { FolderProgressBar, RecordItemMenu, RecordPicture, WatchedBar } from "./RecordGrid";
import { folderProgressCounts, watchedFraction } from "./recordProgress";
import { baseName, fileTypeLabel, formatFileSize, formatPlaybackTime } from "./recordsModel";

/** The list view's rows: one column on a phone, and as many as fit on a wider screen. */
function RecordRows({ children }: { children: ReactNode }) {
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
  details,
  onOpen,
  menu,
}: {
  picture: ReactNode;
  name: string;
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

const FolderRow = memo(function FolderRow({
  folder,
  onOpen,
  onInfo,
  onDelete,
}: {
  folder: RecordFolder;
  onOpen: (folder: RecordFolder) => void;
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
      details={details}
      onOpen={() => onOpen(folder)}
      menu={
        <RecordItemMenu
          name={folder.name}
          subject={{ title: folder.name, detail: details, media: <RecordPicture src={cover} icon={icon} /> }}
          onInfo={() => onInfo(folder)}
          onDelete={onDelete && (() => onDelete(folder))}
        />
      }
    />
  );
});

export function RecordFolderRows({
  folders,
  onOpen,
  onInfo,
  onDelete,
}: {
  folders: readonly RecordFolder[];
  onOpen: (folder: RecordFolder) => void;
  onInfo: (folder: RecordFolder) => void;
  /** Reviews deleting a folder; absent for a viewer who may not delete files. */
  onDelete?: (folder: RecordFolder) => void;
}) {
  return (
    <RecordRows>
      {folders.map((folder) => (
        <FolderRow key={folder.id} folder={folder} onOpen={onOpen} onInfo={onInfo} onDelete={onDelete} />
      ))}
    </RecordRows>
  );
}

const VideoRow = memo(function VideoRow({
  video,
  progress,
  onOpen,
  onListen,
  onInfo,
  onDelete,
}: {
  video: RecordAsset;
  progress?: RecordProgress;
  onOpen: (id: number) => void;
  onListen: (id: number) => void;
  onInfo: (video: RecordAsset) => void;
  onDelete?: (video: RecordAsset) => void;
}) {
  const { t } = useTranslation();
  const fraction = watchedFraction(progress);
  const duration = video.durationSeconds ?? progress?.durationSeconds;
  const details = factLine([
    duration ? formatPlaybackTime(duration) : null,
    fileTypeLabel(video.name),
    video.sizeBytes !== undefined ? formatFileSize(video.sizeBytes) : null,
  ]);
  const icon = <Video className="h-6 w-6 text-muted-foreground/70" strokeWidth={1.5} aria-hidden="true" />;
  return (
    <RecordRow
      picture={
        <RecordPicture src={video.thumbnailUrl} icon={icon} className={rowPicture}>
          {fraction !== null && <WatchedBar fraction={fraction} />}
        </RecordPicture>
      }
      name={baseName(video.name)}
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
          onListen={() => onListen(video.id)}
          onInfo={() => onInfo(video)}
          onDelete={onDelete && (() => onDelete(video))}
        />
      }
    />
  );
});

export function RecordVideoRows({
  videos,
  progress,
  onOpen,
  onListen,
  onInfo,
  onDelete,
}: {
  videos: readonly RecordAsset[];
  progress: ReadonlyMap<number, RecordProgress>;
  onOpen: (id: number) => void;
  /** Plays a video's sound in the global player from where it was left. */
  onListen: (id: number) => void;
  onInfo: (video: RecordAsset) => void;
  /** Reviews deleting a video; absent for a viewer who may not delete files. */
  onDelete?: (video: RecordAsset) => void;
}) {
  return (
    <RecordRows>
      {videos.map((video) => (
        <VideoRow
          key={video.id}
          video={video}
          progress={progress.get(video.id)}
          onOpen={onOpen}
          onListen={onListen}
          onInfo={onInfo}
          onDelete={onDelete}
        />
      ))}
    </RecordRows>
  );
}

const PhotoRow = memo(function PhotoRow({
  photo,
  onOpen,
  onInfo,
  onDelete,
}: {
  photo: RecordAsset;
  onOpen: (id: number) => void;
  onInfo: (photo: RecordAsset) => void;
  onDelete?: (photo: RecordAsset) => void;
}) {
  const details = factLine([
    fileTypeLabel(photo.name),
    photo.width && photo.height ? `${photo.width} × ${photo.height}` : null,
    photo.sizeBytes !== undefined ? formatFileSize(photo.sizeBytes) : null,
  ]);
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
      details={details}
      onOpen={() => onOpen(photo.id)}
      menu={
        <RecordItemMenu
          name={photo.name}
          subject={{ title: photo.name, detail: details, media: picture() }}
          onInfo={() => onInfo(photo)}
          onDelete={onDelete && (() => onDelete(photo))}
        />
      }
    />
  );
});

export function RecordPhotoRows({
  photos,
  onOpen,
  onInfo,
  onDelete,
}: {
  photos: readonly RecordAsset[];
  onOpen: (id: number) => void;
  onInfo: (photo: RecordAsset) => void;
  /** Reviews deleting a photo; absent for a viewer who may not delete files. */
  onDelete?: (photo: RecordAsset) => void;
}) {
  return (
    <RecordRows>
      {photos.map((photo) => (
        <PhotoRow key={photo.id} photo={photo} onOpen={onOpen} onInfo={onInfo} onDelete={onDelete} />
      ))}
    </RecordRows>
  );
}
