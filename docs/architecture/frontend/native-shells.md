# Native Shells

What the Android and iOS shells add around the web app: media controls and
screen lyrics, asset and session credentials, offline downloads, device
privacy, and version states.

## Media Controls and Screen Lyrics

Keep high-frequency playback position out of bridge and notification rebuild
paths. Browser time rendering is sampled, Android bridge updates are
coalesced and periodically calibrated, and the Android build does not register
a second browser Media Session. Native media controls exist only on Android;
the iOS shell keeps the WebView Media Session.

Screen lyrics use a native surface in both shells, chosen by registered
capability (`lib/nativeLyricsOverlay`): the Android overlay, or on iOS an
app-local Picture-in-Picture plugin that draws the current line into an
`AVSampleBufferDisplayLayer`, because WKWebView reports no web
Picture-in-Picture and rejects `requestPictureInPicture`. Both receive the
timed track once plus playback corrections and advance lines on their own
clock, so they stay in sync while the web view is in the background. The
Picture-in-Picture window's play and pause go back to the web player rather
than to a second media session. When the track length is known, the iOS
window drives its layer timebase from the playback position, so the system
shows progress and skip buttons; a skip moves the lines at once and reports
the new absolute position to the web player's `seekTo`. iOS chooses the skip
interval, and without a known length the window stays live with play and
pause only. The Android overlay payload carries no duration. iOS composites
Picture-in-Picture frames as opaque video, so the window cannot be
transparent; it uses a wide 4:1 frame to cover less of the screen and draws a
gradient from the active theme's background, foreground, and primary tokens,
which the web side resolves to `#rrggbb` when it opens the window. Missing or
malformed colors fall back to the dark default.

The Android media notification redacts itself natively while the device is
locked. The iOS lock screen and Control Center read the page's Media
Session, which cannot tell a locked device, so on iOS the Media Session
takes its text and artwork from `systemMediaDetails` with the device's
media controls choice at all times. A browser Media Session shows
everything.

Text the system shows for the app follows the system language, since the
interface language is chosen inside the web view: the Android notification
buttons and channel names are string resources under `res/values*`, and the
iOS local network request is in `<locale>.lproj/InfoPlist.strings`. A new
text of this kind needs all five interface languages. An Android channel takes
its name again when playback or a download starts.

## Credentials and Assets

Native shells attach the session credential to media and image requests on
the configured server, limited to fixed cover, manual, media, and HLS routes.
Android intercepts those WebView requests. WKWebView cannot intercept its own
http(s) requests, so `assetURL` rewrites the same routes to the app-owned
`kikoto-asset://asset` scheme on iOS, and the native handler re-validates
each route and redirect hop before streaming from the configured origin.
When the asset transport session is removed or replaced, or the server
changes, the Android shell clears the WebView HTTP cache.

The Android shell loads media streams outside that interception: a direct
file stream, an HLS playlist with its initialization section and segments,
and a remote-source media stream. A request the shell intercepts becomes a
Java stream that Chromium reads with blocking calls it cannot cancel, so a
dropped range request of a large file would linger. For those routes the
frontend (`lib/mediaTicket`) holds a media ticket from
`POST /api/auth/media-ticket`, and `assetURL` adds it as a `ticket` query
parameter; the policy leaves a ticketed stream URL to the WebView's own
network stack. The ticket is requested once a native session is known and the
server gate has read whether offline mode is on by hand, and after every
session change, dropped when the session changes, and replaced
when less than 6 of its 12 hours remain, checked every 15 minutes and on
return to the foreground. Its remaining time is counted on the device's clock
from the lifetime the server gives (`expiresIn`), so a device clock that
disagrees with the server's neither discards a fresh ticket nor keeps an
expired one. A player builds its source URL once per load, so a replaced
ticket never reloads a playing source. When a ticketed source fails and the
server answers `401` for the ticket the source loaded with, the player gets a
new ticket and loads the source again from where it stopped, before its usual
failure handling. An HLS playlist played through hls.js shows the media
element a `blob:` source, so the check asks with the ticket its playlist URL
carried. A source refused again within a minute of its renewal goes on to the
usual failure handling; a later refusal, such as a second expiry in a long
session, renews again. Without a ticket, such as on a server that does not issue
one, `assetURL` returns the route unchanged and the shell intercepts it with
the bearer session. Covers, thumbnails, subtitles, text, and downloads
always go through the interception. iOS does not use media tickets. The
server side of the ticket is in
[Authentication and Mutations](../../development/security.md#authentication-and-mutations).

Native shells hold the bearer session in memory and in a native credential
store, never in WebView storage (`lib/nativeSessionCredential`): the iOS
Keychain with after-first-unlock, this-device-only access, or Android's
private app preferences. iOS hydration moves a session found in app
preferences into the Keychain, and removes a Keychain session when no server
is configured, because Keychain items outlive app removal.

## Offline Downloads

Both the Android and iOS shells keep copies of works on the device through their
`KikotoOfflineStore` plugin. A copy belongs to the device, not to an account,
and is found by the work's `primary_code`; the server neither records nor scans
it.

**Locations.** A download goes to the location chosen when it starts and stays
there until it is moved: app private storage (app files on Android;
`Application Support/Kikoto/`, excluded from backups, on iOS), an SD card's
app-specific folder on Android when one is present (`sdcardAvailable` is always
`false` on iOS), or a folder the user picks. There is no default: until the user
chooses, or while the chosen location cannot be used, `enqueue` refuses a new
work with `location-required` and queues nothing, and `locations()` reports
`current` as null or `currentAvailable` as false. `locations()` also reports
`hideFromMediaSupported` (`true` on Android, `false` on iOS). A work already on
the device keeps its own location. On Android the Storage Access Framework
picker accepts only the local external storage provider (internal shared
storage, SD cards, USB drives), because other providers often return descriptors
that cannot seek, and a picked folder holds a persistable grant plus
`Kikoto/.nomedia` when the media library option is on. On iOS the system folder
picker (`UIDocumentPickerViewController`) accepts any writable folder with an
advisory notice recommending local storage under On My iPhone or On My iPad, and
keeps a security-scoped bookmark in `offline/bookmarks.json` behind an opaque
location identifier. Each location keeps works under `Kikoto/<primary_code>/`. A
picked folder's grant or bookmark is released once it is not the current
location and neither holds a download nor is the source or target of a pending
move. A location that disappears (a removed card, a deleted folder, a revoked
grant or stale bookmark) marks its works `location-unavailable`, keeps every
record, and serves them again when it returns. Removing a work there takes it
off the list at once and records the removal in `index.json`; the next scan of
the location deletes its files, and until then the folder keeps its grant or
bookmark, a scan does not take the work in again, and a new download of it
into that location is refused as `io`.

**Settings.** `offline/settings.json` holds the current location id,
`locationChosen`, `hideFromMedia`, `wifiOnly`, `manualOffline`, `readLocal`
(true unless turned off), the owner, and on Android whether notifications were
asked for. A file without `locationChosen` counts a stored app private storage
location as not chosen and any other stored location as chosen. `options()`
returns the four booleans and `setOptions` changes only those it names.

**Files.** A file is stored under its media tree path with each segment made
safe for FAT, cut to fit 255 bytes with a short hash, and kept clear of the
work folder's own `manifest.json`, `cover.<ext>`, and `.kikoto/`. Downloads
write `<name>.part` and rename it after the length matches the response's
`Content-Length` or `Content-Range` total. In an Android picked folder the
manifest records each file's document URI, as read back after creating and
renaming it, so a file is never found by listing its folder. A work folder
without the work's manifest is not the app's: a first download into a location
that already has `Kikoto/<primary_code>/` without one is refused as
`target-exists`, touching nothing in it. Removing a work, and a move's cleanup
of its source, delete only the files the manifest names with their `.part`
files and the folder's `manifest.json`, `cover.<ext>`, and `.kikoto/`; anything
else stays, and a folder goes only once it is empty.

**Manifests.** `manifest.json` in the work folder describes the work and its
files (`treePath`, stored path, size, state, lyrics order, parsed lyrics) and
never holds a user, a server address, server ids, or server routes, because
other apps can read a picked folder and it outlives the app. App private
storage keeps the rest under `offline/` (excluded from backups on iOS):
`index.json` caches the locations and a summary of each work, `bookmarks.json`
on iOS keeps the security-scoped bookmarks for picked folders, and
`works/<primary_code>.json` holds the owner, the work detail snapshot, the id
mappings per server address, and what is left to download. Every metadata file
is written to `<name>.tmp` and renamed; an Android picked folder cannot replace
a file atomically, so there the new copy is written, the old one deleted, and
the new one renamed, and a reader takes whichever copy parses. A lost index is
rebuilt from the manifests in every available location, and picking a folder
again after a reinstall restores its works, without detail or mappings until the
web app remaps them.

**Downloader.** Both shells download one work at a time and its files in order,
never persisting the session token into task data: each run reads the server
address from Capacitor Preferences (`UserDefaults` on iOS) and the session token
from the shell's credential store (app preferences on Android; Keychain on iOS),
and runs a work only while the owner set with `setOwner` started it and that
server is the stored one; otherwise the work waits as `needs-login`, and an
owner change cuts the running connection. Queuing a work as another owner
rebinds it to that owner: an unfinished file the request does not name is
dropped, and an unfinished file whose partial download came from another server
or another source route starts over without its `.part`. Requests are limited to
`/api/media/<id>/download`, `/api/media/<id>/text?format=lyrics`, and
`/api/assets/covers/...` on the configured server, checked by
`KikotoAssetRequestPolicy` for every URL and redirect hop. A `.part` resumes
with `Range` and an `If-Range` naming the strong `ETag` it was downloaded
under, which the server derives from the file's path, size, modification time,
and the platform's file identity and change time, so a file rewritten in place
is another version even with its size and modification time kept. A `200`
answer empties the `.part` before its new version is recorded, and a changed
total discards it. A
download that no longer fits stops as `insufficient-space`. While
`manualOffline` is on the downloader makes no request: turning it on cuts the
running transfer, nothing is scheduled, and a waiting work reports the state
`offline-mode` until it is turned off.

- On Android, WorkManager runs the downloader in a `dataSync` foreground service
  whose notification shows progress when the user allows notifications (the
  first download asks once); Wi-Fi only is an unmetered-network constraint, and
  WorkManager restarts a stopped run from its `.part` files.
- On iOS, the downloader runs on a serial queue with an ephemeral `URLSession`
  (`allowsCellularAccess` and `allowsExpensiveNetworkAccess` off when Wi-Fi only
  is on) guarded by `UIApplication.beginBackgroundTask` and monitored by
  `NWPathMonitor`. Transfers stay active while audio plays in the background and
  during the finite background window; when the system suspends or ends the app,
  returning to the foreground or launching again resumes from `.part`. iOS asks
  for no notification permission.

**Moves.** `move({ primaryCode, location })` moves a work to another location
and `cancelMove({ primaryCode })` stops it. `move` refuses an unknown work or
the work's own location as `invalid-request`; a work already moving, or one
downloading, queued, or waiting for the network, as `busy`; an unusable source
or target as `location-unavailable`; a target that already has
`Kikoto/<primary_code>/` as `target-exists`, touching nothing in it; and a
target without room for the work, its metadata, and the moves already headed
there as `insufficient-space`. While a move is pending, `enqueue` refuses the
work as `busy`, and `remove` does so while it copies. Summaries and
`progress` events carry `move` (`location`, `state` `queued`, `moving`, or
`failed`, `copiedBytes`, `totalBytes`, `error`) or null.

A journal in `offline/moves.json` records each move with both locations'
ids and folder URIs, because a rebuilt index renumbers folders, and its phase.
Android runs moves one at a time in the `kikoto-offline-move` WorkManager
`dataSync` foreground service with a progress notification; iOS runs them one at
a time on a serial queue guarded by `UIApplication.beginBackgroundTask`. A move:

1. copies every complete file, the `.part` of an unfinished one, the parsed
   lyrics, and the cover into the target's `Kikoto/<primary_code>/`, checking
   free space first and each copied file's size after;
2. writes the target's `manifest.json` from the current manifest;
3. switches the work's location in the private index, the only switch point,
   which counts only once the index is written; a failed write switches
   nothing and fails the move, deleting its target copy;
4. deletes what the app wrote in the source folder.

Until the switch the source stays the work's copy, so playback and offline
URLs read it. A cancel, a failure, or a stop deletes the partial target at
once; one that cannot be deleted then, and a copy cut short by the process
ending, are deleted at the next start, and an interrupted move runs again from
the beginning. After the switch, a source that cannot be deleted is deleted at
the next start. Only a folder the journal knows as the move's own partial copy
is ever deleted in the target. A picked folder that no longer holds anything
after a move gives up its grant or bookmark.

**Playback.** Android's `KikotoWebViewClient` answers the page origin's
`/_kikoto_offline/` routes before any server route, and iOS's
`KikotoAssetSchemeHandler` answers `kikoto-asset://offline/_kikoto_offline/`
before checking the server transport policy: `<code>/file/<treePath>`,
`<code>/lyrics/<treePath>` (the server's parsed lyrics), and `<code>/cover`.
Only GET and HEAD are served, and only for a decoded tree path that matches a
complete file in the manifest exactly; any other path, including one with
`..`, is a 404. Responses carry `Content-Type` by extension, `Content-Length`,
`Cache-Control: no-store`, and `Accept-Ranges`, and a range gets a `206` with
`Content-Range` (or `416` when out of range). On Android the body starts at byte
0, seeks when Chromium skips to the range, reports the file length from
`available()`, and the media notification reads an offline cover URL from the
same store. On iOS the handler streams the requested byte range in chunks off
the main queue with `Access-Control-Allow-Origin` for the page origin, and the
WebView Media Session loads the lock-screen cover from the same scheme.

## Device Privacy

The device privacy settings (`lib/nativePrivacy`) are one contract that both
native shells implement through their `KikotoPrivacy` plugin, and they live in
native storage rather than account-scoped browser storage, because the recent
apps or app switcher cover, the capture cover, the app lock, and the media
notification apply them without the web view. The plugin's status declares
whether the shell offers the app lock; only Android does. The app lock is
native: it covers the window and authenticates through the system biometric or
device credential prompt, storing no secret of its own; the web app only
supplies its localized prompt labels.

On Android 13 and later, the recent apps choice uses the task-preview API and
does not affect other capture paths. On Android 12 and earlier, it protects the
activity window with `FLAG_SECURE`, so it also blocks screenshots, screen
recording, and casting, including in split-screen and freeform windows. The
floating lyrics window follows `screenSecure` independently.

The iOS privacy plugin covers the scene with a blur window while it is
inactive (the recent apps choice) and while its scene capture state is
active (the screen capture choice). iOS cannot block a screenshot and gives
no warning before one, so the window's root controller hosts the bridge
inside the text canvas of a secure text field, the view the system leaves
out of captures, and the screen capture choice switches that field's secure
entry: a screenshot shows the root background in place of the page. The
plugin's status declares whether the canvas exists; without it the choice
only covers captures, and Settings names it accordingly.
A capture that begins also closes the Picture-in-Picture lyrics window. The
same plugin pauses page media when the audio route loses its output device,
as Android does on `ACTION_AUDIO_BECOMING_NOISY`, and reports whether the
device speaker is the output.

## Version States

The native app tells a client that is too old, a server that is too old, and a
lost connection apart. Which side needs an update follows from the
[API levels](../../development/api-compatibility.md#api-levels) both declare,
never from their release versions. A notice names both versions and links to
the latest GitHub Release; it never implies a silent install.

The client kind shown in the account panel, version messages, and copied
diagnostics comes from the running shell (`Capacitor.getPlatform()`), so the
iOS shell reports `ios` and Android keeps `android`.
