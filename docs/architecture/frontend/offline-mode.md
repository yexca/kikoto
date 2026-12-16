# Offline Downloads and Offline Mode

What the web app does with works downloaded to a mobile device: starting a
download, playing downloaded files, offline mode, and Download management. The
downloader, the download folders, and the handler that answers offline URLs
belong to the Android and iOS shells ([Native Shells](native-shells.md)).

## Contract

- `lib/offlineStore` is the only caller of the `KikotoOfflineStore` plugin.
  Offline code runs where `Capacitor.isPluginAvailable("KikotoOfflineStore")` is
  true (the Android and iOS shells); the browser behaves as if nothing were
  downloaded. `lib/offlineEntry` decides through it whether the app can open,
  or opened, offline, and turns manual offline on and off.
- A download is keyed by the work's primary code and is never a second work
  identity. The server's ids for its files live in a private mapping per
  server address, so a download keeps playing for another account or after a
  server change, and records progress only where a mapping exists.
- Offline URLs use `/_kikoto_offline/<code>/file/<tree path>`,
  `/_kikoto_offline/<code>/lyrics/<tree path>` (the parsed lyrics as JSON), and
  `/_kikoto_offline/<code>/cover`, with the code and every path segment
  URI-encoded. On Android they sit on the web view's own origin
  (`http://localhost`); on iOS they use `kikoto-asset://offline`. `assetURL`,
  `nativeAssetURL`, and media tickets leave them unchanged, including while
  manual offline mode is on.
- Downloads belong to the device. Signing out or switching servers keeps them
  and pauses those that wait for a sign-in.

## Downloading

Work detail's Download action appears on Android and iOS for an account that may
play, outside Demo. Its dialog selects the whole work, folders, or single files:

- Tree paths follow the media tree: below the work folder, behind the folder's
  label when the work lies in several folders, and the cache path for a cached
  file.
- Each file downloads from one available local or cache location. A file that
  only a remote source streams is listed but cannot be selected.
- Whether a file plays offline comes from its extension and
  `audioPlaybackCapabilities()`; the dialog asks `GET /api/media/<id>/playback`
  only when the extension cannot decide. A file that needs the server's
  conversion is marked and starts unselected.
- The selection starts with the playable files of the folder playing now,
  otherwise of the folder the folder rules (`directoryRoutingRules`) open for
  playing, otherwise every playable file, and empty once any file is
  downloaded.
- The lyrics files an audio file plays with download with it, together with
  their parse from `?format=lyrics`. The cover downloads when it is the
  server's own cover route, and the work detail is kept as a private snapshot
  for the offline view.

A new work downloads only to a location the user chose. When none is chosen,
or the chosen folder or card cannot be used, `enqueue` refuses with
`location-required` and queues nothing. The download dialog then opens the
location setup step (`components/offline-downloads/DownloadLocationDialog`):
app storage, the SD card when one is detected, a folder already in use, or a
new folder behind the same warning as in Download management. The choice is
saved before the dialog sends the same request again. A work already on the
device keeps downloading to its own location.

Progress arrives as plugin events. Work cards mark a downloaded work, and the
Library toolbar's Downloaded filter lists only downloaded works.

## Server Identities

Every online open of a downloaded work matches its files to the server's
current files by tree path and size (a size either side does not know matches
by path alone) and stores that mapping and a fresh detail snapshot for the
current server address. Downloading more files of a work applies the same
rule to the files already on the device: a finished file whose size the
server's file of that path does not have gets no mapping, so the server's file
streams instead of the old copy. A 404 or 403 from the work's detail marks the
download unavailable on that address: the copy keeps playing in the offline
detail view, and a later successful open clears the mark.

## Playback

- `resolveAudioSource` and `peekAudioSource` return the offline URL first: a
  track built from a download names it itself, and a library track uses it
  when the current server's mapping has a complete file for its location, or
  for its media item, and the work's location can be read; a work reported
  `location-unavailable` leaves its tracks, lyrics, and cover to the server.
- `usePlayerLyrics` reads the downloaded parsed lyrics first.
- The device setting **Play downloads while online** (`readLocal`, on by
  default) decides whether a library track and its lyrics use the download
  while the server is reachable. Turned off, `offlineAudioURL` and
  `offlineLyricsURLFor` return nothing for a library track, so playback info,
  the stream, and lyrics come from the server; a change applies from the next
  track that loads, and the lyrics load again. Offline mode, automatic or
  manual, always uses downloads, and a track built from a download always
  plays its offline URL.
- The full player names a downloaded copy's source **Downloaded** and hides
  the source switcher, since the copy plays whichever server location is
  chosen; with downloads not read online it names the server location again.
- A track built from a download carries the server's work, item, and location
  ids from the mapping. Without a mapping it has negative ids, is not
  `progressRecordable`, and records nothing. Recording while offline is
  described in [Playback Reports](playback-reports.md#offline-recording).

## Offline Mode

The app opens offline when the server is unreachable at startup, either at the
server gate's health check or as a server-unavailable sign-in check, and the
device has a stored server, a user snapshot for that server, and at least one
download. During a session the app switches to offline mode when the
connection check fails while an account is signed in and downloads exist; a
check in progress keeps the previous answer.

The user snapshot lives in Capacitor Preferences under
`kikoto:offline-user:<encoded server URL>` and holds the account's id, user
name, display name, permissions, role, and language. It is written, and the
plugin's owner set, whenever the server confirms the signed-in account;
signing out or switching servers removes it and clears the owner.

In offline mode:

- A banner names the state and offers to reconnect.
- Library lists the downloads with local search and sort.
- A downloaded work opens a slim detail view from its snapshot that writes
  nothing.
- Settings shows only Download management; every other page shows that it
  needs the server.
- A restored queue resolves against the downloads instead of
  `POST /api/playback/queue/resolve`; an item that is not downloaded stays in
  the queue, marked unavailable.
- Resume starts at the newest unsent cursor the outbox holds for the work, or
  else at the snapshot's progress.

When the server answers again, the normal sign-in check runs and the server's
pages mount afresh, so nothing shown in offline mode mixes with server data.
The player stays mounted while the account stays the same.

### Manual Offline Mode

The Offline mode switch in Download management turns offline mode on by hand.
It is stored natively (`manualOffline` in the plugin options), so it survives
a restart and the downloader obeys it. It turns on only where offline mode
could open on its own (a stored server, a user snapshot for it, and at least
one download); otherwise `setManualOffline` changes nothing and Settings says
why.

While it is on, the app is in offline mode as above and nothing reaches the
server:

- `lib/offlineSwitch` holds the switch. `fetchAPI` throws `ManualOfflineError`
  before sending, a `TypeError` like an unreachable server, so every caller
  takes its offline path. `assetURL` returns an empty URL for addresses on the
  configured server, and the media-ticket and playback-recovery `HEAD` checks
  are skipped. A cold start requests no media ticket before the server gate
  has read the switch.
- `MobileRuntime` reports the connection offline without a health check, on
  its timer and on network changes.
- A track without a download plays a device-local offline URL that answers
  404, so it fails on the device instead of streaming; `useAudioSource`
  decides the current track again when the switch turns on, which stops a
  stream already playing.
- Listening stays in the outbox until the switch turns off, as
  [Playback Reports](playback-reports.md#offline-recording) describes, and
  queued downloads wait in the `offline-mode` state.

At startup `MobileServerGate` calls `startInManualOffline()` after reading
the native configuration and before the media ticket or the health check: the
app opens straight into offline mode, or, when offline mode can no longer
open, the switch turns off and startup continues as usual. The banner says
that offline mode is on by hand and offers **Go online** instead of Reconnect;
Download management offers the same switch. Turning it off takes the same
path as reconnecting after an outage: the health check, the normal sign-in
check, and then the recorded reports once the server confirms the same
account.

## Download Management

Settings on Android and iOS has a Download management section:

- The download location: app storage, an SD card when one is present (Android),
  folders in use, or a new folder after a warning that its files are visible
  to other apps (and the Files app on iOS) and survive uninstalling. It shows
  Not set until a location is chosen, and marks a chosen location that cannot
  be used now as unavailable. Choosing here counts as the choice the setup step
  asks for, and the downloads list is read again, so a folder picked again
  after a reinstall shows the works it holds.
- Hiding the files from media apps for a chosen folder when the shell supports
  it (`hideFromMediaSupported`, Android only), Wi-Fi only, the Offline mode
  switch, Play downloads while online, and space used and free.
- The downloaded works by space with their location, open, move, and delete,
  and the queue with pause, resume, and cancel.

### Moving Downloads

A downloaded work moves to any other configured location with
`moveOfflineWork`, which calls the plugin's `move`; the copy runs in the
background (see [Native Shells](native-shells.md#offline-downloads)) and the
work plays from its old place until the move switches over. Each work's row
shows a move as waiting, moving with its percentage, or failed with its error,
with a button that cancels it or dismisses the failure (`cancelOfflineMove`).
The Move dialog names why a work cannot move instead of offering it: a
download that is running, queued, or waiting for the network; a location that
cannot be used now; a move already under way; or no other location.

After the download location changes while downloads are kept elsewhere, a
dialog asks whether to move them all to the new location. Works that cannot
move now are counted and stay where they are, and a refused move is reported
with the others that were not moved. The plugin refuses a target that already
holds a folder for the work with `target-exists`, and a lack of space with
`insufficient-space`.
