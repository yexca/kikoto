# Record

[English](record-library.md) · [简体中文](../zh-Hans/record-library.md) · [繁體中文](../zh-Hant/record-library.md) · [日本語](../ja/record-library.md) · [한국어](../ko/record-library.md)

Record is an independent library for personal videos, images, and audio files.
It uses the `/record` mount and never adds files to the audio Library or to a
work.

## Set up

Record is off until an administrator turns it on. Mount a host directory at
`/record`, then in **System → Library** turn on **Record library** under
**Record** and choose **Initialize root**. Kikoto writes a `.kikoto-record`
marker that names this root; scanning only starts after that explicit
initialization. Another disk mounted at `/record`, even one initialized for
Record elsewhere, shows Record as offline and leaves this library as it was.
Choosing **Start a new catalog** for that disk, after a confirmation, makes it
the Record root and starts the library afresh: the earlier disk's folders,
watched positions, and favorites are forgotten.
When the directory is there but its `.kikoto-record` marker is gone, Record keeps its
library: everyone can still browse and play it, a scan adds new files without
marking any missing, and files cannot be deleted. Under **Record** in
**System → Library**, **Restore marker** writes the marker again and keeps the
library, once the disk that holds the library's folders is mounted; **Start a new catalog**, after a confirmation, forgets the library
and indexes the directory afresh on the next scan. An empty directory, as an
unmounted disk leaves behind, cannot start a new catalog: mount the disk, or
add files to the directory first.
While Record
is off, the sidebar leaves it out for every account; turning it off keeps its
folders, watched positions, and thumbnails for when it is turned on again.
The default production mount is:

```yaml
volumes:
  - ./record:/record
```

Organize folders in any depth. The page browses the same tree:

```text
record/
├── artist1/
│   ├── folder-a/
│   └── folder-b/
└── artist2/
    └── folder-c/
```

## Browsing

Record shows one folder at a time. On a wide screen, the path bar at the top
stays on one line: the Record icon leads back to the root, and the three
folders nearest above the open one lead back to themselves; the folders
between fold into **…**, which lists them, and a name too long for the line is
shortened. Under the path bar, the open folder's name shows in full, on as many
lines as it needs, with [**Details**](#details) beside it.

On a phone, the header names the open folder and stays in view while you
scroll. Select the name to list the folders above it, each of which opens, with
**Details** at the end; long names show in full there. The row under the header
goes up one folder.

The address keeps the open folder, so browser Back, Forward, and reload return
to the same place; Backspace also steps up one folder.

Items are ordered naturally by name: subfolders first, then videos, then
photos, then the folder's other files. Group headings appear when a folder
holds more than one kind of item or a [favorite](#favorites). Subfolders appear
as wide tiles, two to a row on a phone, that show their backdrop, their poster
when they have no backdrop, or a folder icon when they have neither. Once you
have started anything in a folder, including in the folders inside it, a bar
along the foot of its tile shows its videos and audio files in three parts:
those you played to the end, those you stopped part way through, and those you
have not played; hovering it gives the counts. Videos appear as wide tiles with
a frame from the video, their length, and a bar for how much you have watched;
photos as square thumbnails, three to a row on a phone. **Play as audio**,
beside a video's name or, on a phone, in its **More actions** menu, plays its
sound in the global audio player from where you stopped, with the folder's
other videos queued after it as sound. Thumbnails are made the first time a
folder shows them, so a large folder can take a moment the first time. The
folder's artwork images stay hidden. A tile shows up to two lines of its name.

**List view**, at the top right, shows subfolders, videos, and
photos as rows instead: a small picture, then the name on up to three lines
over the number of items in a folder, a video's length, type, and size, or a
photo's type, picture size, and file size. A phone shows one column and a wide
screen several. **Play as audio** is in a video's **More actions** menu there.
**Grid view**, in the same place, brings the tiles back, and the device
remembers the choice.

**Files** lists everything else in the folder, one row each with its name on up
to three lines, its type, and its size: audio files with their length and a bar
for how much you have heard, subtitles, metadata, and any other file. An audio
file that carries cover art shows it in its row, and on a phone each audio file
carries a play icon. Selecting an audio file plays it, as described in
[Listening to audio](#listening-to-audio).

**Continue watching**, at the top right, opens a list of the videos and audio
files you stopped part way through, most recent first, with the folder each one
is in. On a phone, Record's first page shows them itself, as a row of tiles
that scrolls sideways, while there are any. Selecting one plays it from where
you stopped. A video opens over its folder, and closing the player returns to
the folder where you opened it; an audio file opens its folder and plays in the
global audio player.

## Favorites

**Add favorite**, in the [**More actions** menu](#details) of a file or folder,
marks it with a heart. The photo viewer, and on a computer the video player,
has a heart button for it at the top. The open folder lists what you marked in
it under **Favorites**, above its other groups. On a phone, its folders,
videos, and photos share one row of tiles that scrolls sideways, in the list
view too, with other files listed under it. Each favorite also stays in its
usual place below, and playback keeps its order: a favorite plays among the
folder's other files, ordered by name. **Remove favorite**, in the same places,
takes the mark away.

Favorites belong to your account, and each folder lists only its own; no page
gathers those of every folder. A file or folder that is renamed or moved on
disk loses its mark.

## Scanning and artwork

A scan runs as the **Record scan** workflow: from its card on
[Workflows](workflows.md#user-surfaces), or from its trigger at startup or on
a schedule. Before the first scan, the empty Record page offers **Scan** too. Each
needs library write access, and a scan coalesces with one already queued or
running. While a
scan runs, the status at the top right of the page shows whether it is queued,
running and how many files it has found, or finished; with access to
Workflows, selecting it opens the run.

A scan indexes regular files by extension, skips links and Kikoto transaction
directories, and keeps previous
rows when the root is offline or a scan is partial. Only a complete walk marks
removed folders and files as missing. New files can be browsed as soon as the
scan finishes.

A scan only finds files. Each new or changed video's length, and each new or
changed audio file's length and whether it carries cover art, is read when
you open its folder: the lengths and covers appear a few seconds later. A
file you play, and a file whose thumbnail a folder shows, is read then too.
An audio file shows its cover once it is read, or an icon when it has none.

To read every file at once, run **Read Record media details** from the
**Media details** card on [Workflows](workflows.md#user-surfaces), or give
that card a trigger to run it on a schedule or after each Record scan that
finds new files. While the run reads files, the same status counts the files
read so far, and the folder shows the lengths when it ends. It pauses between files whenever other work is waiting, so a large
library does not hold up other workflows. Nothing is read while the Record
folder is not mounted. A file that cannot be read keeps no length and is read
again once it changes.

Folder artwork uses these image names: `folder`, `poster`, or `cover` for a
poster, and `backdrop`, `fanart`, or `background` for a backdrop. Supported
video extensions include `.mp4`, `.mkv`, `.webm`, `.mov`, `.avi`, `.m4v`, and
`.ts`; supported audio extensions include `.mp3`, `.m4a`, `.aac`, `.flac`,
`.wav`, `.ogg`, `.opus`, `.wma`, `.aiff`, and `.mka`; supported image
extensions include `.jpg`, `.jpeg`, `.png`, `.webp`, and `.avif`.

## Watching videos and photos

Select a video to open it in a full-screen player that fits the picture and
its controls to the screen. It has the on-screen controls, touch gestures,
Subtitles menu, and keyboard shortcuts of
[a work's video player](work-detail.md#current-behavior); on a
computer, the keyboard button at the top lists the shortcuts. On a phone,
the video plays inside the player until you choose **Full screen**, where a
video wider than it is tall turns the screen to landscape until fullscreen
ends; on iPhone and iPad,
**Full screen** opens the system player. When you stopped part way through, Kikoto asks
whether to continue from that time or start over. A video your browser cannot
play as it is, such as an MPEG-TS (`.ts`) recording or HEVC on a browser
without it, plays the way the Library's videos do: the server repackages it
without re-encoding when the browser decodes its picture, and converts it
otherwise. A `.vtt` or `.srt` file with the same name as the video shows as
its subtitles; `.srt` files must be UTF-8. Text subtitles inside the video
are offered too. The previous and next buttons step through the folder's
videos, and Back or Esc closes the player.

At the top right of the video player, **Play as audio** closes the player and
continues the video's sound in the global audio player from the same moment,
with the folder's other videos queued after it as sound. On a computer, the heart
beside it marks the video as a [favorite](#favorites); on a phone, **More
actions** does. **More actions** also holds [**Details**](#details) and
**Delete**.

On Android and on iPhone or iPad, **Background playback** along the bottom of
the video is on unless you turn it off, and the choice is kept for your
account on this device. While it is on, turning the screen off or switching
to another app continues the video's sound in the global audio player from
the same moment, with the folder's other videos queued after it; coming back
to Kikoto continues the video from where the sound reached, and the global
audio player gets back the queue it had before, paused where it was. If the
sound has moved on to another video by then, it keeps playing there. While it
is off, the video pauses.

The position is saved per account about every ten seconds, on pause, at the
end, and when the player closes. A video
that starts playing pauses the global audio player, which stays paused after
the video player closes, and the video pauses when the global audio player
starts again.

Select a photo to view it full screen. Step through the folder's photos with
the arrow buttons, the arrow keys, or a sideways swipe, and close it with Back
or Esc. A photo opens fitted to the screen; a click shows actual size and a
second click fits again, and the mouse wheel, a trackpad or two-finger pinch,
and the `+`, `-`, and `0` keys zoom to any size up to eight times actual size.
Drag to pan a zoomed photo.

## Listening to audio

Selecting an audio file plays it in the global audio player from where you
stopped, with the folder's other audio files queued in order. The player shows
the file's own cover art, or no picture when the file has none, and names the
folder under the title; double-clicking the cover, or double-tapping it on a
phone, opens that folder. A file your browser cannot play as it is, such as
`.wma`, is converted, and the [playback modes](playback.md#current-behavior)
work as they do for Library audio. The position is saved as it is for videos.
Record audio has no lyrics, does not count toward listening history, and stays
out of the queue the player restores after a reload.

## Details

Every file and folder has a **More actions** menu: at the top right of the
video player, at the top of the photo viewer, at the end of each row under
**Files** and in the list view, and beside the name of each video and folder
tile. On a phone it rises from the bottom of the screen and names the file or
folder at its top, on up to three lines, with a video's length and size. Its
**Details** shows the whole name and the path inside the record root, each with
a copy button, and what Record knows about the item: a file's type, size,
length, picture size, and subtitle file, or how many subfolders and files a
folder holds. Photos have no menu in the grid view, except under **Favorites**
on a phone; open one to reach it.

The video player and the photo viewer show the name on one line at the top;
select it to show the whole name, and again to fold it back.

## Deleting files and folders

An account with file management access (`downloads:manage`) can delete Record
files and folders. **Delete** is in the [**More actions** menu](#details), under
**Details**. A dialog names the file or folder by its path inside the record
root; select **I understand that everyone's progress on it is lost**, then
**Move to trash**, to delete it. After a file is deleted, the viewer moves on to
the next video or photo, or closes when there is none.

Deleting moves the file or folder into `.kikoto-trash/records` in the record
root, under a folder named for the time and the item, with its folders inside
the root kept. A folder goes with everything in it, including files Record
does not list. The progress and favorites of every account, the thumbnails, and the playback
cache of the files removed go too, and those files leave the global audio
player's queue. Files beside a deleted file, such as its subtitles, stay.
Kikoto never empties the trash: to restore a file or folder, move it back and
scan, or delete it from disk to free the space. Nothing is deleted while the
record root is offline, the root folder itself cannot be deleted, and an item
reached through a link is refused. An item that changed since the page showed
it, such as one deleted from another tab, is refused too; refresh and review
it again.
