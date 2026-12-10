# Unreleased

<details>
<summary><strong>Interface</strong></summary>

- Every Appearance style offers a **Custom** color beside its own accents: a
  hue slider whose hue the style turns into its own light and dark accent,
  keeping the style's saturation and text color and darkening or lightening
  only as far as the text on it needs to stay readable.
- The header bell no longer polls the server every 30 seconds. It holds an
  event stream while the page is visible and reads its notifications only
  when they change, so new notifications and runs that need attention appear
  within a few seconds. A running job's progress sends nothing until the
  panel is open over it, and costs the server no read of an open bell. A server without the stream, or a reverse proxy that
  buffers it, is polled as before.
- Record subfolders appear as wide tiles in the video tiles' columns, two to a
  row on a phone, and show the folder's backdrop before its poster.
- On a phone, **More** menus open as a sheet from the bottom of the screen; a
  Record file's or folder's menu names it at the top, with a video's length
  and size. On every screen a delete action stands apart after a divider.
- On a phone, the account menu opens as a sheet from the bottom of the
  screen. Its **Manage**, **Appearance**, **Language**, and server entries
  expand in place, one at a time, instead of replacing the menu, and the
  Appearance entry switches between light, dark, and system on its own row.
- The Record path bar stays on one line instead of scrolling: the root shows
  as its icon, the folders between fold into **…**, and long names are
  shortened.
- On a phone, every page's header shows its name beside the Kikoto mark. The
  Circles and Voice Actors headers follow it with their count, and Favorites
  names the open shelf there, with a menu that switches shelves and adds or
  edits lists, in place of the shelf row.

</details>

<details>
<summary><strong>Sources and remote fetch</strong></summary>

- **OpenList** is a remote source type. A source reads one root folder of an
  OpenList server, as a guest or with a username and password, and finds the
  work folders below it by the local scan's rule. It keeps an index of those
  folders that it lists in the background, one folder at a time, keeps
  across restarts, and refreshes on request for one folder, a subtree, or the
  whole tree; its tab and work checks read the index without waiting on the
  server, and a work check never reports a work missing while the index is
  incomplete, while a refresh has not yet listed every folder it covers
  again, or from a listing that shows a folder holding works as suddenly
  empty, as OpenList lists a disk that is not mounted. The source's index panel in System -> Library opens the folders
  level by level with each folder's state and failure reason. Its works can be tracked, played, cached, and fetched like
  those of a Kikoeru-compatible source. Catalog features (circle and voice
  actor checks, rankings, recommendation scores, and work metadata) stay with
  Kikoeru-compatible sources.
- **DLTree** is an index source type. A source syncs the list of work codes a
  DLTree server has with **Sync now**, or on its own once saved and then daily
  by default when **Sync automatically** is on, and work cards show
  **Listed in** with its name for a listed work, and those marks follow the
  signed-in account and any source change, sync, or check without a reload. A
  work's page shows each
  DLTree source as listed or not, with a **Check now** that asks the server
  about that work. A DLTree source has no files: nothing is played, tracked,
  or fetched from it, and listing a work adds nothing to the Library.
- Demo shows both new source types beside Remote Kikoeru: **Remote OpenList**
  with a complete index of work folders by release year, and **DLTree Index**
  with its listings on work cards and pages, each drawn at random from the
  admitted works and answered in process.
- A Kikoeru-compatible or OpenList source can set its own **User-Agent**
  under **Network and storage**, sent with every request to that source, for
  a server whose front end refuses Kikoto with **Access denied**. Empty keeps
  Kikoto's own.
- A Kikoeru-compatible source's work check reports a work missing from the
  source's search only when the search reported its pagination and returned
  every match; a source that caps its search pages, or whose search does not
  match codes, has its catalog read page by page instead.
- A DLTree sync stops with the server and records nothing when it is stopped,
  a stalled request ends after two minutes instead of using the whole sync's
  budget, and changing a source's address discards any sync that read the old
  server, so Sync now right after saving no longer leaves an empty mirror.
- **Add source** lists Kikoeru, OpenList, and DLTree beside one form that
  keeps its height, so choosing a type or detecting an address no longer
  makes the dialog jump. A Kikoeru source shows its whole form from the
  start, with **Detect** reporting what it found under the address, and
  notes that some Kikoeru versions and forks are not compatible. Editing a
  source shows its type, locked.

</details>

<details>
<summary><strong>Metadata and scans</strong></summary>

- A paused folder watcher no longer walks the library or holds watches, so a
  container that starts with both automatic scans off reads no library
  folders. Turning the watcher on does not scan for the changes made while it
  was off.
- In storage pool mode the folder watcher skips offline pools, as scans do,
  and starts watching a pool within a minute of it being mounted, without
  scanning it.

</details>

<details>
<summary><strong>Workflows</strong></summary>

- Runs of different workflows run at the same time, up to three jobs at
  once, instead of one job across every workflow. A second run of a workflow
  still waits for the first, as do two jobs that change, scan, or index
  library folders, or that ask the same metadata provider or remote source;
  database optimize and backup still run alone. Only one job that writes the
  database in long batches, such as a scan, the file index, a metadata sync,
  or a cleanup, runs at a time; a Fetch, cache fill, Track, transcription,
  translation, or Record media details runs beside it. A playback cache fill no longer waits for a
  long scan or sync to finish. A transcription, Translate with AI, or Record
  media details pauses between steps only for a queued job that needs its
  place. A long queue of one workflow's jobs, such as a bulk Fetch, never
  holds back the scans, ranking pulls, backups, and other jobs queued after
  it. A Fetch places its files, registers them, and archives the folders it
  consolidated while no scan, folder edit, or cleanup runs, including a Fetch
  that finishes a publication a restart interrupted.
- The database writes of an API request go ahead of the writes of workflow
  jobs that wait for the database, so pages and playback stay responsive
  while jobs run; a job write that has waited two seconds goes next.

</details>

<details>
<summary><strong>Playback</strong></summary>

- The Android app loads audio and video streams, HLS segments, and remote
  source media with its own WebView network stack instead of passing every
  byte through the app, so the WebView cancels the stream of a closed or
  seeked video itself and the next one does not wait behind it. These URLs
  carry a short-lived, read-only media ticket from the server, which a
  reverse proxy that logs query strings records; covers, subtitles, and
  downloads keep the bearer session. An older server, or a ticket the server no longer accepts after a
  restart or an expiry, falls back or renews on its own, including a
  conversion resumed hours after it was paused, and the app times its ticket
  on its own clock, so a phone clock set differently from the server's does
  not matter. `POST /api/auth/media-ticket` answers `expiresIn` beside
  `expiresAt`.
- A video played as audio, from the Library or Record, keeps playing when a
  phone's screen turns off. The audio player always gets the video's sound as
  a conversion instead of the video file itself, which the phone paused once
  the page was hidden, also when the server cannot inspect the file.
- The Record video player has a **Background playback** button on Android
  and iPhone or iPad, on by default: when the screen turns off or another app
  comes forward, the video's sound continues in the global audio player from
  the same moment, and back in Kikoto the video takes over again from where
  the sound reached while the global audio player gets back its previous
  queue, paused.
- The work and Record video players have a **Compatibility playback** menu
  beside Playback speed. **Automatic** names whether the file itself, a copy
  of its video stream, or a conversion plays, and **Compatibility playback**
  plays the server's conversion, for a video that plays without sound, with
  a broken picture, or stutters. The choice lasts for the current video and
  keeps the position; a switch after a playback failure shows briefly and
  in the menu.
- On a phone, the work and Record video players play a video inside the
  player instead of switching to fullscreen when it starts. **Full screen**
  still turns a video wider than it is tall to landscape until fullscreen
  ends.

</details>
