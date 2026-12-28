import {
  Check,
  File as FileIcon,
  FileText,
  Folder,
  Headphones,
  Loader2,
  Music,
  Play,
  Subtitles,
  Video,
} from "lucide-react";
import { memo, useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { FailureNotice } from "@/components/failure/FailureNotice";
import { ActionMenu, type ActionMenuSubject } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { assetURL, type RecordAsset, type RecordFolder, type RecordProgress } from "@/lib/api";
import { cn } from "@/lib/tailwindClassNames";
import { useMobileNavigationLayout } from "@/hooks/useMobileNavigationLayout";

import { FavoriteMark } from "./RecordFavorite";
import { recordItemActions } from "./recordItemActions";
import { folderProgressCounts, watchedFraction, type FolderProgressCounts } from "./recordProgress";
import { baseName, fileTypeLabel, formatFileSize, formatPlaybackTime } from "./recordsModel";

export const tileFocus =
  "rounded-lg text-left outline-none transition-transform focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background active:scale-[var(--press-scale)] motion-reduce:active:scale-100";

/**
 * The end of a section with more to read. It reads the next page as it nears
 * the viewport, and again after each page while it stays near; after a
 * failure it offers Retry.
 */
export function RecordSectionMore({
  loading,
  error,
  onMore,
}: {
  loading: boolean;
  error: unknown;
  onMore: () => void;
}) {
  const { t } = useTranslation();
  const failed = error !== null;
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const element = ref.current;
    if (!element || loading || failed) return;
    if (typeof IntersectionObserver === "undefined") {
      onMore();
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) onMore();
      },
      { rootMargin: "600px 0px" },
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, [failed, loading, onMore]);
  if (failed) {
    return <FailureNotice className="mt-3" size="line" title={t("failure.more")} error={error} onRetry={onMore} />;
  }
  return (
    <div ref={ref} className="flex h-10 items-center justify-center text-muted-foreground">
      {loading && <Loader2 className="h-4 w-4 animate-spin" aria-label={t("records.loadingFolder")} />}
    </div>
  );
}

/**
 * A group of a folder's items; its heading comes and goes without drawing the
 * items again. A phone names the group and its count alone, without the
 * badge and the rule of wide layouts.
 */
export function RecordSection({
  title,
  count,
  heading = true,
  phone,
  children,
}: {
  title: string;
  count: number;
  heading?: boolean;
  phone: boolean;
  children: ReactNode;
}) {
  return (
    <section aria-label={title} className={phone ? "space-y-2" : "space-y-3"}>
      {heading &&
        (phone ? (
          <div className="flex items-baseline gap-2">
            <h3 className="text-sm font-semibold">{title}</h3>
            <span className="text-sm tabular-nums text-muted-foreground">{count}</span>
          </div>
        ) : (
          <div className="flex items-center gap-3">
            <h3 className="text-sm font-semibold">{title}</h3>
            <Badge variant="secondary" className="tabular-nums">
              {count}
            </Badge>
            <span className="h-px flex-1 bg-border" aria-hidden="true" />
          </div>
        ))}
      {children}
    </section>
  );
}

/**
 * A folder's bar along the foot of its cover: the files played to the
 * end, then those part way, then the rest, each as its share of the folder's
 * videos and audio files. A share that is not empty stays visible however
 * small it is.
 */
export function FolderProgressBar({ counts }: { counts: FolderProgressCounts }) {
  const { t } = useTranslation();
  const label = t("records.folderProgress", counts);
  const share = (count: number) =>
    count > 0 ? { width: `${(count / counts.total) * 100}%`, minWidth: "2px" } : { width: 0 };
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className="absolute inset-x-0 bottom-0 flex h-1.5 overflow-hidden bg-foreground/15"
    >
      <span className="block h-full shrink-0 bg-primary" style={share(counts.finished)} />
      <span className="block h-full shrink-0 bg-primary/40" style={share(counts.started)} />
    </span>
  );
}

/** A video's bar along the foot of its thumbnail: the share of it watched, 0 to 1. */
export function WatchedBar({ fraction }: { fraction: number }) {
  const { t } = useTranslation();
  const percent = Math.round(fraction * 100);
  return (
    <span
      role="progressbar"
      aria-label={t("records.watchedShare", { percent })}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={percent}
      className="absolute inset-x-0 bottom-0 h-1 bg-foreground/15"
    >
      <span className="block h-full bg-primary" style={{ width: `${fraction * 100}%` }} />
    </span>
  );
}

export const RecordFolderTile = memo(function RecordFolderTile({
  folder,
  favorite,
  phone,
  onOpen,
  onFavorite,
  onInfo,
  onDelete,
}: {
  folder: RecordFolder;
  favorite: boolean;
  /** A phone's narrow tile keeps its menu as small as a video tile's. */
  phone: boolean;
  onOpen: (folder: RecordFolder) => void;
  /** Marks the folder as a favorite or takes the mark away; absent for a viewer who may not. */
  onFavorite?: (folder: RecordFolder) => void;
  /** Shows the folder's details, its whole name among them. */
  onInfo: (folder: RecordFolder) => void;
  /** Reviews deleting the folder; absent for a viewer who may not delete files. */
  onDelete?: (folder: RecordFolder) => void;
}) {
  const { t } = useTranslation();
  const items = folder.childCount + folder.assetCount;
  const counts = folderProgressCounts(folder.progress);
  // The wide tile matches a video's: a backdrop fills it, and a folder with
  // only a poster shows the poster cropped instead.
  const cover = folder.artwork.backdropUrl ?? folder.artwork.posterUrl;
  const tile = (
    <button
      type="button"
      className={`group flex w-full min-w-0 flex-col gap-2 ${tileFocus}`}
      onClick={() => onOpen(folder)}
    >
      <span className="relative block aspect-video w-full overflow-hidden rounded-lg border bg-muted">
        {cover ? (
          <img
            src={assetURL(cover)}
            alt=""
            loading="lazy"
            decoding="async"
            className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03] motion-reduce:transition-none"
          />
        ) : (
          <span className="grid h-full w-full place-items-center bg-primary/5">
            <Folder className="h-8 w-8 text-primary/70" strokeWidth={1.5} aria-hidden="true" />
          </span>
        )}
        {counts && <FolderProgressBar counts={counts} />}
      </span>
      <span className={cn("min-w-0 px-0.5", phone ? "pr-7" : "pr-9")}>
        <span className="line-clamp-2 break-words text-sm font-medium group-hover:text-primary">
          {favorite && <FavoriteMark />}
          {folder.name}
        </span>
        <span className="block text-xs text-muted-foreground">{t("records.itemCount", { count: items })}</span>
      </span>
    </button>
  );
  // The menu sits beside the name, outside the tile's button.
  return (
    <div className="relative min-w-0">
      {tile}
      <div className="absolute bottom-0 right-0">
        <RecordItemMenu
          name={folder.name}
          subject={{
            title: folder.name,
            detail: t("records.itemCount", { count: items }),
            media: (
              <RecordPicture src={cover} icon={<Folder className="h-5 w-5 text-primary/70" aria-hidden="true" />} />
            ),
          }}
          favorite={favorite}
          onFavorite={onFavorite && (() => onFavorite(folder))}
          onInfo={() => onInfo(folder)}
          onDelete={onDelete && (() => onDelete(folder))}
          triggerClassName={phone ? plainTileAction : undefined}
        />
      </div>
    </div>
  );
});

// A bare icon beside a video tile's name: only its color answers hover and an open menu.
export const plainTileAction =
  "h-6 w-6 bg-transparent text-muted-foreground hover:bg-transparent hover:text-foreground aria-expanded:bg-transparent aria-expanded:text-foreground";

/**
 * A file or folder's small wide picture, at the start of its row in the list
 * view and at the top of its phone menu: the first of `src` and
 * `fallbackSrc` that loads, or `icon`.
 */
export function RecordPicture({
  src,
  fallbackSrc,
  icon,
  whole = false,
  className = "w-16",
  children,
}: {
  src?: string;
  fallbackSrc?: string;
  icon: ReactNode;
  /** Fits the whole picture inside instead of filling the frame. */
  whole?: boolean;
  /** Sets the width; the height follows. */
  className?: string;
  /** Drawn over the picture, such as a progress bar. */
  children?: ReactNode;
}) {
  const [failures, setFailures] = useState(0);
  const source = [src, fallbackSrc].filter(Boolean)[failures];
  return (
    <span
      className={cn(
        "relative grid aspect-video shrink-0 place-items-center overflow-hidden rounded-md border bg-muted",
        className,
      )}
    >
      {source ? (
        <img
          src={assetURL(source)}
          alt=""
          loading="lazy"
          decoding="async"
          onError={() => setFailures((count) => count + 1)}
          className={cn("absolute inset-0 h-full w-full", whole ? "object-contain" : "object-cover")}
        />
      ) : (
        icon
      )}
      {children}
    </span>
  );
}

/**
 * The More menu of a Record file or folder, with the actions its handlers
 * give it (`recordItemActions`). On a phone it opens as a sheet that names the
 * item it acts on.
 */
export function RecordItemMenu({
  name,
  subject,
  favorite,
  onListen,
  onFavorite,
  onInfo,
  onDelete,
  triggerClassName = "h-9 w-9 text-muted-foreground",
}: {
  name: string;
  subject: ActionMenuSubject;
  favorite: boolean;
  onListen?: () => void;
  onFavorite?: () => void;
  onInfo: () => void;
  onDelete?: () => void;
  triggerClassName?: string;
}) {
  const { t } = useTranslation();
  const sheet = useMobileNavigationLayout();
  return (
    <ActionMenu
      sheet={sheet}
      quiet
      align="end"
      label={t("records.actions.moreFor", { name })}
      buttonLabel={t("records.actions.more")}
      buttonLabelClassName="hidden"
      triggerClassName={triggerClassName}
      subject={subject}
      items={recordItemActions(t, { favorite, onListen, onFavorite, onInfo, onDelete })}
    />
  );
}

export const RecordVideoTile = memo(function RecordVideoTile({
  video,
  progress,
  favorite,
  phone,
  onOpen,
  onListen,
  onFavorite,
  onInfo,
  onDelete,
}: {
  video: RecordAsset;
  progress?: RecordProgress;
  favorite: boolean;
  /** A phone's narrow tile leaves the width to the name and holds Play as audio in its menu. */
  phone: boolean;
  onOpen: (id: number) => void;
  /** Plays the video's sound in the global player from where it was left. */
  onListen: (id: number) => void;
  /** Marks the video as a favorite or takes the mark away; absent for a viewer who may not. */
  onFavorite?: (video: RecordAsset) => void;
  /** Shows the video's details, its whole name among them. */
  onInfo: (video: RecordAsset) => void;
  /** Reviews deleting the video; absent for a viewer who may not delete files. */
  onDelete?: (video: RecordAsset) => void;
}) {
  const { t } = useTranslation();
  const [thumbnailFailed, setThumbnailFailed] = useState(false);
  const id = video.id;
  const fraction = watchedFraction(progress);
  const title = baseName(video.name);
  const duration = video.durationSeconds ?? progress?.durationSeconds;
  const tile = (
    <button
      type="button"
      className={`group flex w-full min-w-0 flex-col gap-2 ${tileFocus}`}
      onClick={() => onOpen(id)}
    >
      <span className="relative block aspect-video w-full overflow-hidden rounded-lg border bg-muted">
        {video.thumbnailUrl && !thumbnailFailed ? (
          <img
            src={assetURL(video.thumbnailUrl)}
            alt=""
            loading="lazy"
            decoding="async"
            onError={() => setThumbnailFailed(true)}
            className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03] motion-reduce:transition-none"
          />
        ) : (
          <span className="grid h-full w-full place-items-center">
            <Video className="h-9 w-9 text-muted-foreground/70" strokeWidth={1.5} aria-hidden="true" />
          </span>
        )}
        <span
          className="absolute inset-0 grid place-items-center opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100"
          aria-hidden="true"
        >
          <span className="grid h-11 w-11 place-items-center rounded-full bg-background/85 text-foreground shadow-md">
            <Play className="h-5 w-5 translate-x-px fill-current" />
          </span>
        </span>
        {duration ? (
          <span className="absolute bottom-2 right-2 rounded-md bg-background/85 px-1.5 py-0.5 text-xs font-medium tabular-nums text-foreground">
            {formatPlaybackTime(duration)}
          </span>
        ) : null}
        {progress?.completed ? (
          <span className="absolute left-2 top-2 inline-flex items-center gap-1 rounded-md bg-background/85 px-1.5 py-0.5 text-xs font-medium text-foreground">
            <Check className="h-3 w-3" aria-hidden="true" />
            {t("records.watched")}
          </span>
        ) : null}
        {fraction !== null && <WatchedBar fraction={fraction} />}
      </span>
      <span className={cn("min-w-0 px-0.5", phone ? "pr-7" : "pr-14")}>
        <span className="line-clamp-2 text-sm font-medium group-hover:text-primary">
          {favorite && <FavoriteMark />}
          {title}
        </span>
      </span>
    </button>
  );
  // The actions sit outside the tile's button, level with the name's first
  // line: a box shaped like the thumbnail places them just under it.
  return (
    <div className="relative min-w-0">
      {tile}
      <div className="pointer-events-none absolute inset-x-0 top-0 aspect-video">
        <div className="pointer-events-auto absolute right-0 top-full mt-1.5 flex items-center gap-1">
          {!phone && (
            <Button
              variant="ghost"
              size="icon"
              className={plainTileAction}
              aria-label={t("records.actions.listenTo", { name: title })}
              title={t("records.player.listen")}
              onClick={() => onListen(id)}
            >
              <Headphones className="h-4 w-4" />
            </Button>
          )}
          <RecordItemMenu
            name={video.name}
            subject={{
              title: video.name,
              detail: [
                duration ? formatPlaybackTime(duration) : null,
                video.sizeBytes !== undefined ? formatFileSize(video.sizeBytes) : null,
              ]
                .filter(Boolean)
                .join(" · "),
              media: (
                <RecordPicture
                  src={video.thumbnailUrl}
                  icon={<Video className="h-5 w-5 text-muted-foreground/70" aria-hidden="true" />}
                />
              ),
            }}
            favorite={favorite}
            onListen={phone ? () => onListen(id) : undefined}
            onFavorite={onFavorite && (() => onFavorite(video))}
            onInfo={() => onInfo(video)}
            onDelete={onDelete && (() => onDelete(video))}
            triggerClassName={plainTileAction}
          />
        </div>
      </div>
    </div>
  );
});

export const RecordPhotoTile = memo(function RecordPhotoTile({
  photo,
  favorite,
  onOpen,
}: {
  photo: RecordAsset;
  favorite: boolean;
  onOpen: (id: number) => void;
}) {
  const title = baseName(photo.name);
  // The grid shows the small thumbnail; the full image stays for the viewer
  // and for a photo whose thumbnail cannot be made.
  const [thumbnailFailed, setThumbnailFailed] = useState(false);
  const source = photo.thumbnailUrl && !thumbnailFailed ? photo.thumbnailUrl : photo.streamUrl;
  return (
    <button
      type="button"
      className={`group relative block aspect-square w-full overflow-hidden border bg-muted ${tileFocus}`}
      title={title}
      onClick={() => onOpen(photo.id)}
    >
      <img
        onError={() => setThumbnailFailed(true)}
        src={source ? assetURL(source) : undefined}
        alt={title}
        loading="lazy"
        decoding="async"
        className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03] motion-reduce:transition-none"
      />
      {favorite && (
        <FavoriteMark className="absolute right-1.5 top-1.5 grid h-6 w-6 place-items-center rounded-full bg-background/85" />
      )}
    </button>
  );
});

function recordAssetIcon(kind: RecordAsset["kind"]) {
  switch (kind) {
    case "audio":
      return Music;
    case "subtitle":
      return Subtitles;
    case "metadata":
      return FileText;
    default:
      return FileIcon;
  }
}

/**
 * A file row's picture: an audio file's embedded cover art, or the icon of its
 * kind. With `playable` it carries a play mark, which tells the row apart
 * from a file that does not open where no pointer can hover over it.
 */
function FileThumbnail({ file, playable = false }: { file: RecordAsset; playable?: boolean }) {
  const [failed, setFailed] = useState(false);
  if (file.thumbnailUrl && !failed) {
    return (
      <>
        <img
          src={assetURL(file.thumbnailUrl)}
          alt=""
          loading="lazy"
          decoding="async"
          onError={() => setFailed(true)}
          className="h-full w-full rounded-md object-cover"
        />
        {playable && (
          <span className="absolute inset-0 grid place-items-center" aria-hidden="true">
            <span className="grid h-5 w-5 place-items-center rounded-full bg-background/85 text-foreground">
              <Play className="h-2.5 w-2.5 translate-x-px fill-current" />
            </span>
          </span>
        )}
      </>
    );
  }
  if (playable) return <Play className="h-4 w-4 translate-x-px fill-current text-primary" aria-hidden="true" />;
  const Icon = recordAssetIcon(file.kind);
  return <Icon className="h-4 w-4 text-muted-foreground" aria-hidden="true" />;
}

/**
 * A folder's files that are not tiles, one row each with its type and size.
 * Audio rows play in the global player and show how much was heard; their play
 * mark answers hover, and stays in view on a phone. A long name wraps over up
 * to three lines. Each row ends with a More menu.
 */
export const RecordFileList = memo(function RecordFileList({
  phone,
  files,
  progress,
  favorites,
  onPlay,
  onFavorite,
  onInfo,
  onDelete,
}: {
  phone: boolean;
  files: readonly RecordAsset[];
  progress: ReadonlyMap<number, RecordProgress>;
  /** The ids of the files marked as favorites. */
  favorites: ReadonlySet<number>;
  onPlay: (id: number) => void;
  /** Marks a file as a favorite or takes the mark away; absent for a viewer who may not. */
  onFavorite?: (file: RecordAsset) => void;
  /** Shows a file's details, its whole name among them. */
  onInfo: (file: RecordAsset) => void;
  /** Reviews deleting a file; absent for a viewer who may not delete files. */
  onDelete?: (file: RecordAsset) => void;
}) {
  const { t } = useTranslation();
  return (
    <ul className="max-w-3xl divide-y overflow-hidden rounded-lg border">
      {files.map((file) => {
        const playable = file.kind === "audio" && Boolean(file.streamUrl);
        const heard = playable ? progress.get(file.id) : undefined;
        const fraction = watchedFraction(heard);
        const details = [
          fileTypeLabel(file.name),
          file.sizeBytes !== undefined ? formatFileSize(file.sizeBytes) : null,
          file.durationSeconds ? formatPlaybackTime(file.durationSeconds) : null,
        ].filter(Boolean);
        const body = (
          <>
            <span className="relative grid h-9 w-9 shrink-0 place-items-center rounded-md bg-muted">
              <FileThumbnail file={file} playable={phone && playable} />
              {playable && !phone && (
                <span className="absolute inset-0 grid place-items-center rounded-md bg-primary text-primary-foreground opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100">
                  <Play className="h-4 w-4 translate-x-px fill-current" aria-hidden="true" />
                </span>
              )}
            </span>
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="line-clamp-3 break-words text-sm font-medium leading-snug group-hover:text-primary [overflow-wrap:anywhere]">
                {favorites.has(file.id) && <FavoriteMark />}
                {file.name}
              </span>
              <span className="flex items-center gap-2 text-xs tabular-nums text-muted-foreground">
                <span className="truncate">{details.join(" · ")}</span>
                {heard?.completed && (
                  <span className="inline-flex shrink-0 items-center gap-1">
                    <Check className="h-3 w-3" aria-hidden="true" />
                    {t("records.played")}
                  </span>
                )}
              </span>
              {fraction !== null && (
                <span
                  role="progressbar"
                  aria-label={t("records.heardShare", { percent: Math.round(fraction * 100) })}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={Math.round(fraction * 100)}
                  className="mt-0.5 block h-1 w-full max-w-48 overflow-hidden rounded-full bg-foreground/15"
                >
                  <span className="block h-full bg-primary" style={{ width: `${fraction * 100}%` }} />
                </span>
              )}
            </span>
          </>
        );
        return (
          <li key={file.id} className="flex min-w-0 items-center gap-1 pr-1.5">
            {playable ? (
              <button
                type="button"
                className="group flex min-w-0 flex-1 items-center gap-3 px-3 py-2 text-left outline-none transition-colors hover:bg-muted/60 focus-visible:bg-muted/60 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                onClick={() => onPlay(file.id)}
              >
                {body}
              </button>
            ) : (
              <div className="flex min-w-0 flex-1 items-center gap-3 px-3 py-2">{body}</div>
            )}
            <RecordItemMenu
              name={file.name}
              subject={{
                title: file.name,
                detail: details.join(" · "),
                media: (
                  <span className="grid h-9 w-9 shrink-0 place-items-center rounded-md bg-muted">
                    <FileThumbnail file={file} />
                  </span>
                ),
              }}
              favorite={favorites.has(file.id)}
              onFavorite={onFavorite && (() => onFavorite(file))}
              onInfo={() => onInfo(file)}
              onDelete={onDelete && (() => onDelete(file))}
            />
          </li>
        );
      })}
    </ul>
  );
});
