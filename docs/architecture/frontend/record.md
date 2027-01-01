# Record

How the Record surface browses the record root, plays its videos, photos, and
audio, and deletes its files; the backend side is
[Record Library](../record-library.md).

## Browsing

`features/records` owns the Record surface and the Record section of
System → Library, which turns Record on and initializes the independent record
root. The navigation offers Record only while the runtime settings report it
on. The browser walks the root one folder at a time, showing subfolders,
videos, and photos in the natural name order the listing arrives in, and
lists the folder's audio, subtitle, metadata, and other files below them,
where audio rows open the player. A visit reads the first page of each
section; the end of a section with more to read reads the next page as it
nears the viewport, and again while it stays near, and offers Retry when a
page fails. Listing the folder again reads each section as far as it was read. A
section heading counts the whole section.

The `/records` URL keeps the open folder and an open video (`?play=`) or photo
(`?photo=`). Opening a folder or an overlay pushes a history entry; previous or
next inside an overlay replaces it; closing an overlay the page opened goes
back, and closing one opened from a pasted link replaces it with its folder.
Each entry carries the breadcrumb trail, which shows until the folder's
listing arrives with the trail the server names; a pasted folder link takes
its trail from that listing.

Demo browses and plays its generated sample library as usual, with a notice
above it saying the files are samples. It saves no progress, and its delete
review ends in the read-only warning instead of the trash.

On wide layouts the header row (`RecordsToolbar`) places the breadcrumb of the
folders above the open one on the left and the inline workflow status, the view
button, and the Continue watching picker on the right; below the root, the open
folder's name follows under it as a wrapping heading, with a Details button
once the folder's listing arrives. Phones (`RecordPhoneHeader`) name the open
folder in the app header instead, as a menu of the whole path followed by
Details, over one row with the step up to the parent on the left and the
status, the picker, and the view button on the right. The phone root draws no
row: its status and view button render in the app header. Neither layout has
Scan or Refresh: a scan starts from Workflows or a trigger, or from the
never-scanned empty page.
The page follows the record workflows through the root's `activity`: while a
scan or a media details run is queued or running, including one started
elsewhere or before the page opened, it reads the root again, and the inline
status shows the files a scan has found and the media details read so far.
While nothing runs, a visible page reads the root again every minute and when
it becomes visible again, so a run that starts later is followed too.
The open folder is listed again when a scan or a media details run ends, and
once, four seconds after it opens, when its listing reports media details
pending, so the lengths and covers the server read meanwhile appear.
Tiles show the server's thumbnails,
falling back to an icon for a video and to the full image for a photo, and the
folder's artwork images stay out of the photos. Group headings appear only when
a folder contains more than one kind of item or a favorite. Saved progress arrives with the
folder listing; the positions the video player and the global player save
during the visit overlay it, so tiles update without reading the folder again.
A folder tile with any file played or started shows a bar along the foot of
its cover, split by the folder's `progress` into the files played, those in
progress, and the rest, each by its share of the folder's videos and audio
files at any depth; its accessible name and tooltip give the three counts.
A folder nothing in which has been started shows no bar. Folder counts change
only when a listing is read again.

The view button switches the subfolders, videos, and photos between the tile
grid and rows (`RecordRows`), a device preference that starts as the grid. A
row is a small picture, the name, a muted line of facts, and the item's menu,
in as many columns as fit, one on a phone. Rows show the same thumbnails,
fallbacks, and progress bars as tiles, but fit a photo whole in its frame and
give it a menu, and hold a video's **Play as audio** in the menu instead of a
button of its own, as a phone's tiles do too. The other files are rows in both
views; an audio row's play mark answers hover, and stays in view on a phone.

A Favorites section above the others repeats the folder's favorite children,
in the same view and through the same components (`RecordItems`). On a phone
it is one strip of small tiles that scrolls sideways in either view
(`RecordFavoritesStrip`), with a favorite audio or other file listed under it.
Their own sections, the overlays' siblings, and the playback queue keep the
folder's order. The hearts on tiles and rows follow the listing's `favorites` alone
(`useRecordFavorites`), which the answer to a change replaces; changes are sent
one at a time, and a listing that began before one keeps the newer favorites.
When an item leaves the section with its menu button in focus, focus moves to
the next control. A server that sends no `favorites` gets no favorite actions, and neither does
Demo or an account without `favorites:write`.

The Continue watching picker lists the viewer's unfinished videos and audio
files in a popover on wide screens or a sheet on phones. The phone root shows
them on the page as a strip (`RecordContinueStrip`) in the picker's place, and
nothing when there are none. Either opens a video over its own folder in a new
entry, so closing it returns to the folder where it was opened; an audio file
opens its folder and plays once that listing arrives.

## Video and Photo Overlays

The full-screen Record video player plays videos in the shared full-screen
layout of the [work video player](player-and-video.md#video-player): it plays
the source Record playback info chooses, from the position saved on the
server, and asks for a transcode after a direct file or a remux fails to
decode. It saves progress
every ten seconds, on pause, at the end, and when it closes. A same-name
subtitle sidecar the server serves as WebVTT is the video's sidecar track, a
WebVTT file before a SubRip one, and embedded text subtitles from playback
info follow it.

Both overlays place their file in its whole section through the siblings
route, so the position, count, and previous and next files cover pages the
folder has not read yet; until it answers, the listed files stand in, a file
stepped to past them shows from the entry that named it, and a favorite past
the pages read opens without a position. A file outside the
listed folder, which only an edited address opens, offers no favorite action. The
photo viewer steps through photos by button, arrow key, or touch swipe and
shows each photo in the shared zoomable stage of the work file viewer. Both
overlays are modal dialogs over authenticated asset routes, named by the
address. A video that moves its sound to the global player leaves the address
at once (`RecordPageVideo`), so Back never opens it again, and its history entry
goes when its player closes or passes to what opens next; a record video that
starts playing pauses the global audio player, and pauses when that player
starts again.

## Record Audio

Record audio plays in the global audio player. A Record track carries `record`
(the asset and its folder), a negative location id apart from library
locations, the `record` location type, the folder's name as its subtitle, and
the asset's thumbnail as its cover, which for an audio file is its embedded
cover art and otherwise absent. Selecting an audio row queues the folder's
audio files; **Play as audio** in the video player, and shrinking it into the
Compact bar, queue the folder's videos as sound from the position the video
reached, as the [video player](player-and-video.md#video-player) describes.
Background playback does the same while the overlay stays open: where
`pausesHiddenVideo` holds (Android and iOS WebKit), a pause the system makes
within moments of the page hiding (`pausedByHiddenPage`) queues the sound
unless the account turned the switch off, after taking a `queueSnapshot` of
the global player. The page showing again seeks and resumes the video at the
sound's position and puts the snapshot back with `restoreQueue`, paused at
its item and position, provided the global player still plays that file;
otherwise the sound keeps playing. The sound's position counts only once the
global player's clock reaches the moment the video paused, so the clock of the
track it played before, or a sound that never loaded, leaves the video where
it paused. The
switch is a per-account local preference that defaults on. The
files already listed play at once and the section's later pages join the
queue as they arrive, unless something else plays by then. Such a
track has no work, so listening history, lyrics, queue restoration, and
display-name refresh skip it, and the cover leads to its Record folder instead
of a work.

## Item Menus and Details

Tiles clamp names to two lines, and rows to three, the file rows narrowed to a
readable width; the overlays' titles fold and expand when selected. The full
name lives in Details. The Record video player offers **Play as audio** and a
favorite button as its [actions](player-and-video.md#video-player), beside an
action menu. That menu, one at the top of the photo viewer beside its favorite
button, one at the end of each row, and one beside each video and folder tile's name hold Details
for every viewer, the favorite action where no button offers it, and Delete for
an account with `downloads:manage` (`recordItemActions`); the phone
sheet names the item on up to three lines. Details is a dialog with the whole
name and the path inside the record root, each copyable, and the listing's
facts about the item; the open folder's heading, or a phone's title menu, opens
it for that folder.

## Deleting

The delete dialog renders outside the overlay, so its keys never
reach the viewer, and the media overlay leaves Escape to a dialog opened over
it. The dialog is the shared delete review (`components/delete-review`) that
work detail's file and folder deletions also use: one step, whose checkbox
accepts what is lost and turns on the destructive action. It shows only the
path inside the record root. Once the item is in the trash, the tracks of the
files removed leave the global player queue, an open viewer steps to the next
sibling, or the previous one, or closes, and the folder and Continue watching
list load again.
