# Record Library

The record library is an independent local media subsystem for home videos,
audio files, and images. Its root is configured separately from the audio data root, with
`KIKOTO_RECORD_ROOT` defaulting to `/record` in the container. It is not a
storage pool and it is never included in the audio local-work scan.

Record is off until an administrator turns it on in **System → Library**,
which saves the `record_library_enabled` app setting. Demo instead turns it on
at startup over the sample library the `demorecord` package generates in its
cache, and off when that library cannot be made (see
[Demo Stack](../operations/docker.md#demo-stack)). While it is off, every
`/api/records` route answers `404` with `record_library_disabled`, the
navigation leaves Record out, and `/records` is not found; `GET
/api/runtime-settings` reports the setting to signed-in readers as
`recordLibraryEnabled`. Turning it off deletes nothing: record rows, progress,
and thumbnails stay for when it is turned on again.

The root carries a `.kikoto-record` marker: `kikoto-record-v1` followed by a
random identity that the database keeps in `record_root.marker_id`. An
administrator initializes the root explicitly in the same settings section
before the first scan; initializing writes a new identity or adopts the one a
marker already carries. Adopting an
identity other than the one the database keeps, such as initializing another
disk mounted at the path, forgets the folders, files, progress, and states
recorded for the earlier identity in the same transaction, so the new disk's
files never take over earlier assets by path. The root is
online only while its marker carries the identity the database keeps. A
database that never initialized the root leaves it unconfigured. Once the
database keeps an identity, a missing path is offline, and a path that exists
without a marker is `marker_missing`:
the catalog is never re-initialized or forgotten for it. Users browse and play
it as usual, a scan adds and updates the files it finds without marking any
missing, and deletions and media details reads are refused. `POST /api/records/root/restore-marker`
writes the marker again with the identity the database keeps and brings the
root online with its catalog. It needs at least one recorded folder or file
on the root, so an empty mount point of an unmounted disk is refused with
`record_root_not_recognized`. A marker of another identity, such as another
initialized disk mounted at the same path, and a marker that is a link,
oversized, or unreadable leave the root offline. Once the database keeps an
identity, only a fresh initialization forgets its catalog: initializing a root
whose marker does not carry that identity, whether the marker or the path is
gone or another disk is mounted there, is refused with
`record_fresh_initialization_required`, and a fresh initialization of a path
that is gone is refused with `record_root_path_missing`. While the catalog
records folders or files, a fresh initialization of a path that is an empty
folder without a marker, holding nothing but names a scan ignores, is refused
with `record_root_empty`: that is what an unmounted disk leaves at its mount
point. The settings section shows each refusal's reason. An unavailable root
leaves existing record rows unchanged; it never marks the whole library
missing, and deletions are refused.

Record folders and assets have their own identities. Their ids are never
handed out again, so the id of a forgotten folder or file names nothing rather
than one indexed later, such as a file of another disk. A record asset does not
become a `work`, does not receive a `primary_code`, and is not stored in
`media_item`. Playback and file-serving primitives may be shared with work
media, while record metadata, progress, and state stay in record tables.

The schema keeps one row per folder and one row per regular file. Paths are
relative to the record root and normalized for lookup. The scanner walks the
whole configured record root and classifies video, audio, image, subtitle,
metadata, and other files by a bounded extension allowlist. It does not follow links or
junctions and skips Kikoto transaction directories and operating-system
metadata directories.

Record scans run as the durable `record_library_scan` workflow, queued by
Scan on the Record page, by the Record scan card, or by a Startup or interval
trigger. While Record is off or its folder is not mounted, a trigger queues
nothing and records why. A scan only
walks the root: it reads no file's contents, reports the folders and files it
has found as its progress, and records its last-scanned time when the walk
ends. Only a complete
root walk reconciles missing folders and assets. An unreadable directory or a
cancelled scan leaves rows it could not observe in their previous state.
Discovery records file size and modification time. A file whose size,
modification time, or kind changed returns to the pending probe state and loses
its earlier duration and dimensions.

What a folder listing shows of a file's contents is read apart from the scan,
when it is needed. A scan queues no reading. Listing a folder, or a page of
one of its sections, queues the listed videos and audio files whose details
are pending, and the response's `mediaDetailsPending` says how many are
waiting. At most 512 files wait at a time, and a background pass reads up to
64 of them at once behind the response. The Record page lists the folder once
more a few seconds later. The durable `record_media_probe` workflow reads
every pending file of the library at once. The Media details card on the
Workflows page queues it by hand, an interval trigger queues it on its own,
and its After trigger queues it when a Record scan of an online root leaves
videos or audio files pending, including files the scan did not change (see
[Automatic Triggers](workflows/built-in-workflows.md#automatic-triggers)). The probe reads, with `ffprobe`,
only the container header of each pending video and audio file: a video's
duration, and the dimensions and codecs the header declares; an audio file's
duration, its audio codec, and whether it embeds cover art (a video stream
marked as an attached picture), which does not make it a video. Images are
not probed: a listing shows nothing a probe reads of them. Each probe reads at
most 1 MiB and analyzes at most one second, with a 20-second timeout, one
thread, the file protocol only, and a bounded output; two run at a time. A
result is kept only while the file still has the size and modification time
the run selected it with, so a file a scan saw change stays pending for its
new revision. A file the probe cannot read is marked failed, and it is probed
again only after it changes. A file whose probe timed out, as on a disk
spinning up, stays pending and the run does not try it again; every pending
file stays pending when `ffprobe` is missing, which fails the run. A pass
reads only an online root. One that is offline or `marker_missing`, as the
empty mount point an unmounted disk leaves is, reads nothing, and a group with
a file the probe could not read checks the root again before marking it
failed, so a disk unmounted during the pass stops it too. The files of an
unmounted or replaced disk therefore stay pending, the run fails saying the
library is not online, and an opened folder or thumbnail reads none of them.

The probe run selects pending files as it goes, so it also reads files a scan
found while it ran. Between groups of files it gives the single workflow
executor to any other queued job: it records its counts and the files that
timed out as its checkpoint, defers itself for five seconds, and continues
from there. Cancelling it keeps what it read. Its progress counts the files
read against those read and still pending, and its summary reports how many
were probed, failed, timed out, and remain.

A file is also read when it is opened. Playback info reads the whole file's
details for its own decision and keeps them for a pending asset of the same
revision. A thumbnail made while a video's duration, or whether an audio file
embeds cover art, is unknown probes the file first, inside the thumbnail
generation slots, and keeps the result. The listing links a thumbnail for an
audio file whose details are pending, and one the probe finds without cover
art answers that it has none without running `ffmpeg`.

Thumbnails are made on first request rather than during the scan: a scan stays
a walk, and only folders someone opens pay for `ffmpeg`. A video's
thumbnail is the frame a tenth of the way in (one second in when the duration
is still unknown after its probe, and the first frame when that seek finds nothing); an image's is
the image itself; an audio file's is its embedded cover art, and an audio file
without cover art has no thumbnail. Each fits a 640-pixel box as JPEG, and a
picture already inside the box keeps its size. A JPEG's EXIF orientation is
applied, as browsers apply it, with `ffmpeg`'s own rotation off so no build
turns it twice, and transparency is laid over black, the image viewer's stage.
Every revision names the thumbnail version, which changes with the way
thumbnails are made, so cached files and URLs move to the new pictures. At most two `ffmpeg`
processes run, concurrent requests for one revision share one run, and at most
64 requests wait before the server answers busy. `ffmpeg` writes into the
[temporary directory](../operations/configuration.md#temporary-files); each
result must carry a JPEG signature and stay within 4 MiB before it is cached
or served. Work folder images use the same thumbnailer in two sizes of their
own ([Work Images](backend/media-playback.md#work-images)).

Thumbnails are part of the transcode cache, under
`transcodes/record-thumbs/` in the cache root. They share its quota and
eviction, its usage in **Cleanup → Cache**, and its clear action: storing a
thumbnail reserves its size under the transcode cache limit, evicting the
least recently used cache files first, and serving a thumbnail counts as a
use. A thumbnail is named by asset, file size, and modification time, so a
changed file gets a new thumbnail and the asset's earlier one is removed when
it is written. A file `ffmpeg` cannot read leaves an empty failure marker for
that revision, so it is not tried again until it changes or the cache is
cleared. A render that times out, or whose own work file cannot be written,
leaves no marker and answers `record_thumbnail_busy`, so a later request
tries again. A thumbnail is made only while the root is online: an offline or
`marker_missing` root may hold an empty mount point or another disk, so a
thumbnail not cached yet answers `record_thumbnail_unavailable` with
`Cache-Control: no-store`, leaves no marker, and is made on a request once the
root is online again; a cached one is still served. After a complete scan, the
thumbnails and failure markers of assets
that are no longer available videos, images, or audio files with cover art are
removed, and the run summary
counts them; a partial scan leaves them in place. An evicted or cleared
thumbnail is made again on its next request.

Record videos and audio files play through the library media playback
pipeline described in [Backend](backend.md): playback info chooses direct
playback, a remux, or a transcode from the client's capabilities; HLS segments,
embedded text subtitles, keyframe indexes, transcode slots, failure memory, and
the transcode cache quota follow the same rules. A record asset's playlists and
cache directories are keyed `record-<asset id>` beside the numeric keys of
library locations, and its revision covers the asset id, relative path, size,
and modification time, so it never shares segments with a library file.

Deleting a record file or folder moves it into `.kikoto-trash/records` in
the record root, which the scanner skips, under a folder named for the UTC
time and `file-<asset id>` or `folder-<folder id>` that keeps the item's
relative path. It is a rename on the root's own filesystem; Kikoto never
copies the item elsewhere and never empties the trash. A folder moves with
everything in it, listed or not, and nothing inside it is followed. The
request names the relative path the viewer confirmed, and the deletion is
refused when the id does not name that path. The deletion is also refused while the root is not online, for an asset that is not
available, for the root folder and a missing folder, and when any component
of the item's path, or of the trash folders, is a link or anything other than
a plain directory or, for a file, a regular file; the path is checked again
right before the rename. The running HLS encodes of every file removed stop
before the move and again after it; the asset rows, and a folder's subfolder
rows, go with every viewer's progress and state; and the playback cache
directories under each file's `record-<asset id>` key and its thumbnails are
removed. When the rows cannot be removed, the item moves back.

Folder artwork follows explicit sidecar names. `folder`, `poster`, and `cover`
are poster candidates; `backdrop`, `fanart`, and `background` are backdrop
candidates, each in that order and by name among equals. Each scan of an
online root chooses a folder's poster and backdrop, the first candidate that
carries a valid image signature, and stores them on the folder, so a listing
reads no files. A scan of a `marker_missing` root keeps the earlier choices,
because the path may be the empty mount point of an unmounted disk. The
server checks the signature again before serving record artwork or image
previews and never exposes an absolute filesystem path.

A folder shows its children in sections, and each section pages on its own:
`folders` (its subfolders), `videos`, `photos` (its images without the
artwork names above), and `files` (its audio, subtitle, metadata, and other
files). `audio` is its audio files alone, the ones the player queues. A video
carries the folder's same-name WebVTT or SubRip sidecar, compared without the
extension and ignoring case, WebVTT before SubRip. Each section lists in
natural name order, the order the browser shows it in: a run of digits
compares by its value, case, accents, and width are ignored, and a kanji
numeral after 第 compares as the number it writes. Each folder and file stores the collation key of its name, so the
database orders a page and a page is the next stretch of what the section
shows. The keys and artwork choices carry the version of the collation they
were made with; when the server's version differs, as after a change to the
collation, it recomputes them all before its first listing.

The HTTP surface is under `/api/records`:

- `GET /api/records` reports root state and `activity`: the latest scan run
  (`scan`) and the probe run while it is queued or running (`probe`), each
  with its `runId`, `status`, `progressCurrent`, and `progressTotal` (zero
  while a scan's walk does not know its total), and `pendingFiles`, the videos
  and audio files still to be probed. `POST /api/records/root/initialize`
  creates the marker for an administrator with `sources:write`, and takes
  `{"fresh": true}` to start a new catalog in place of one whose marker is
  missing or names another disk. `POST /api/records/root/restore-marker` restores that marker with
  the same permission.
- `GET /api/records/tree?folderId=<id>` returns a folder, the root without
  `folderId`: `trail` names the folder and the folders above it, below the
  root, with their artwork, so a pasted link shows its path bar; it is empty
  for the root and for a folder the catalog does not hold. `sections` holds
  the first page of each section. A page has up to 100 `items`, folders with
  their artwork or available files with their stream, thumbnail, subtitle,
  and download URLs and the viewer's saved progress on each video and audio
  file; `total` counts the section's children on every page, and `next`,
  absent on the last page, is the cursor of the next one.
  A listed folder that holds available videos or audio files at any depth
  carries `progress`: `media` counts them, `finished` those the viewer played
  to the end or to within its last five seconds, and `started` those stopped
  part way as Continue watching defines it below. The counts of media per
  folder are read once for every folder after each change to the catalog and
  kept in memory; the viewer's counts come from that viewer's own progress
  rows, so a listing near the root does not read every file below it.
  `&section=<name>&after=<cursor>` returns that next page of one section. An
  unknown section is refused with `invalid_record_section` and a cursor the
  server did not hand out with `invalid_record_cursor`.
  `favorites` holds all the children the viewer marked, as `folders`,
  `videos`, `photos`, and `files` in the shape and order of the sections,
  which list them too; a page of one section leaves it out.
- `GET /api/records/assets/{id}/siblings` places an available video, photo,
  or audio file in its section: the `asset` with the viewer's progress, its
  `section`, its zero-based `index`, the section's `total`, and the
  `previous` and `next` files, each absent at the end. Any other file is
  `record_asset_not_found`.
- `GET /api/records/assets/{id}` returns asset metadata; `GET
  /api/records/assets/{id}/stream` serves an authenticated Range-capable video,
  audio file, or image.
- `GET /api/records/assets/{id}/playback` answers how a video or audio file
  plays, in the shape of library playback info, for the `capabilities`,
  `forceTranscode`, `forceDirect`, and `audioStream` queries. `profile=audio` asks for the
  sound of a video; an audio file plays directly when the client decodes its
  first audio stream and as an audio encode otherwise, and a video's sound is
  always an audio encode, by the rule of the
  [Audio Playback Decision](backend/media-playback.md#audio-playback-decision).
- `GET /api/records/assets/{id}/hls/{file}` serves the playlists and segments
  playback info names, and `GET /api/records/assets/{id}/subtitles/{stream}.vtt`
  an embedded text subtitle stream as WebVTT.
- `GET /api/records/assets/{id}/download` sends any available record file as
  an attachment with the untrusted-file headers.
- `GET /api/records/assets/{id}/thumbnail?v=<revision>` serves a video,
  image, or audio cover-art thumbnail. The tree names the file revision in `v`; a matching
  revision is cached by the browser as immutable, any other is revalidated.
- `GET /api/records/assets/{id}/subtitle` serves a WebVTT or SubRip sidecar
  as WebVTT. SubRip cues gain the WebVTT header and dotted milliseconds. A
  file over 2 MiB, text that is not UTF-8, WebVTT without its header, and
  other subtitle formats are not served.
- `GET /api/records/continue?limit=<1-50>` lists the viewer's most recently
  played available videos and audio files that stopped past their first five
  seconds and before their last five, 12 by default.
- `GET /api/records/folders/{id}/artwork/{poster|backdrop}` serves recognized
  sidecar artwork after signature validation.
- `POST /api/records/scans` queues the coalesced durable scan for
  `library:write` users while the root is online or `marker_missing`.
- `POST /api/records/probes` queues a `manual` media probe run for
  `library:write` users, or returns the probe run already queued or running
  with `existing`; a new run reads every pending file, including those an
  earlier run timed out on.
- `GET` and `PUT /api/records/assets/{id}/progress` read and write per-user
  video and audio progress; writing it needs `playback:use`. A write carries
  the client's `order`, when it captured the save in Unix milliseconds and
  increasing for each save, and replaces the stored progress only when that
  order is later, so a save that arrives late never replaces a later position.
  A write without a positive order is refused as `invalid_record_progress`,
  and one more than five minutes ahead of the server's clock is ordered by
  when the server receives it.
- `PUT /api/records/assets/{id}/favorite` and `PUT
  /api/records/folders/{id}/favorite` mark a file or folder a listing shows as
  the viewer's favorite, or take the mark away, by the JSON body's `favorite`;
  they need `favorites:write`. The answer names the folder the item is in as
  `folderId`, 0 for the root, with that folder's `favorites` as the tree gives
  them. A body without a boolean `favorite` is refused as
  `invalid_record_favorite`. A mark changes the order of no section, sibling,
  or queue, and the root folder and artwork images take none.
- `DELETE /api/records/assets/{id}` moves an available record file to the
  trash for `downloads:manage` users and answers its `trashPath` relative to
  the record root; `DELETE /api/records/folders/{id}` moves a folder with
  everything in it and also answers `assetIds`, the files it held. Both take
  a JSON body with the confirmed `expectedPath` and answer `409` with
  `record_item_changed` when the id now names another path.

The **Record** navigation entry opens a folder browser over this tree with a
full-screen video player and photo viewer, described in
[Frontend](frontend.md). Record audio, and the sound of a video on request,
plays in the global audio player; starting a record video pauses it.
