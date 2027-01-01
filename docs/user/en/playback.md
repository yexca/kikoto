# Playback
[English](../en/playback.md) · [简体中文](../zh-Hans/playback.md) · [繁體中文](../zh-Hant/playback.md) · [日本語](../ja/playback.md) · [한국어](../ko/playback.md)

Playback is handled by a global browser audio player.

## Current Behavior

- Local and cached audio the browser decodes is served directly with HTTP range
  support, which keeps startup and duration discovery on the browser's native
  media path. The server decides from the file's codec and container as
  FFprobe reports them, not from the file name, so an `.mp3` that holds FLAC
  plays or converts according to what the browser decodes.
- Local and cached audio has three playback modes in the player's More menu.
  **Auto** plays what the server decides and names it: the original file or a
  conversion. When the browser fails to decode the file and the file still
  exists, Auto switches the track to **Compatible** and says so briefly.
  **Compatible** always plays the server's conversion. **Direct** always plays
  the original file as it is, without asking the server, for a browser or
  device that plays more than the server expects; when the browser cannot
  play it, the player says so and offers to return to Auto. Compatible and
  Direct apply to the current track, the current queue, or all later local and
  cached playback; only the last is remembered after a reload. A remote stream
  or a downloaded copy always plays the file itself.
- Compatible playback and audio in a codec or container the browser does not
  play, such as WMA, AIFF, or Matroska audio, stream as an HLS VOD playlist with the file's complete duration and
  six-second 192 kbit/s AAC segments. One continuous FFmpeg encode produces
  the segments in order from where playback starts or seeks to, so even a
  multi-hour file starts within about a second and segment boundaries stay
  seamless; seeking outside what the encode has produced restarts it there.
  An encode stops 30 minutes ahead of the furthest segment played, and the
  next one starts once playback is within 10 minutes of a segment not yet
  produced. iOS and iPadOS play the playlist natively, which keeps playing on
  the lock screen; other browsers use hls.js. A browser with neither instead
  gets a complete MP3 conversion with duration and seeking information: first
  playback waits for it, and later requests reuse it with HTTP Range. Either
  way, seeking, Resume, and normal end-of-track queue advancement work. A
  video file always plays in the audio player this way, from its first audio
  stream without decoding the picture, so it keeps playing with a phone's
  screen off, with silence after audio that ends before the video; a video
  without audio cannot play there. Direct mode plays the video file itself,
  which the browser may fail to play as audio or stop with the screen off. A confirmed missing file does not
  offer conversion: with **Switch sources on failure** enabled in Settings it
  continues through the normal source fallback order, and otherwise playback
  stops with a Retry action. A file whose library or storage pool goes offline
  while it plays pauses with a notice that the disk holding it is offline and a
  Retry action, without switching to another source.
- Local and cached video plays directly, with HTTP range support, when the
  browser decodes the file as stored. The player reports the containers,
  codecs, profiles, levels, and bit depths the browser plays, and the server
  matches them against the file's FFprobe result:
  - H.264 Baseline, Main, or High up to level 5.2, 8-bit 4:2:0, in MP4 with
    AAC, MP3, or no audio, or in Matroska with AAC, Opus, or no audio.
  - HEVC Main up to level 5.1 in MP4 tagged `hvc1` or `hev1`, with AAC or no
    audio. 10-bit HEVC needs Main 10 support.
  - AV1 Main up to level 5.1, 8-bit or 10-bit, in MP4 with AAC or no audio, or
    in WebM with Opus or no audio.
  - VP8 and VP9 in WebM with Opus, Vorbis, or no audio, and VP9 in Matroska
    with AAC. 10-bit VP9 needs profile 2 support.

  Each profile, level, and bit depth must be one the browser reports, and
  Matroska plays directly only in a browser that reports Matroska support.
  Where the browser offers MediaCapabilities, HEVC and AV1 play directly only
  when it reports their decoding as supported and power efficient. 10-bit
  H.264, 4:2:2, 4:4:4, 12-bit, and every other format are converted. A
  direct file the browser then fails to decode switches to a transcoded HLS
  playlist.
- Local and cached video that does not play directly first returns its probed
  total duration and a complete HLS VOD playlist. When the browser decodes the
  file's H.264 or HEVC video but not its container or audio, such as H.264 in
  Matroska, AVI, MPEG-TS, or FLV, HEVC in Matroska or MPEG-TS, or either in
  MP4 with AC-3, DTS, FLAC, or PCM audio, the video is copied unchanged and
  only the audio is converted to AAC. Copied HEVC Main, or Main 10 for 10-bit
  video, up to level 5.1 needs the browser to report streamed HEVC decoding
  as supported and, where it offers MediaCapabilities, power efficient; a
  browser can report it for streaming without playing the file directly. The
  playlist then follows the file's own keyframes: each segment starts at the
  keyframe nearest six seconds after the previous one, at least three seconds
  later. Video with keyframes more than 15 seconds apart, an average bitrate
  above 20 Mbit/s, or keyframes that cannot be read within five seconds of the
  playback request is transcoded instead; the keyframe scan continues, so a
  later playback of the file copies its video. Opening a work reads the
  keyframes of its videos in the background after the page has loaded, and
  the server keeps them in the transcode cache, so a video is usually ready to
  copy by the time it is played, also after a restart. Videos that every
  current browser plays directly, H.264 up to High 4.2 in MP4 with AAC, MP3, or
  no audio, are left out, and Demo reads keyframes only when a video is
  played. Every other video is transcoded
  to six-second 720p H.264/AAC segments, by the CPU or, when an administrator
  turns on a hardware encoder under System → Cache & Fetch and its test
  encode succeeds, by an Intel GPU. A file whose GPU encode fails is encoded
  by the CPU instead, within the same request.
- One continuous FFmpeg process produces the segments in order from where
  playback starts or seeks to, so a later position starts without converting
  everything before it and audio stays seamless across segment boundaries;
  seeking outside what the process has produced restarts it there. A transcode
  stops six minutes ahead of the furthest segment played, and the next one
  starts once playback is within two minutes of a segment not yet produced; a
  copy stops two minutes ahead and the next one starts one minute before. Either
  stops after a minute without requests, such as while playback is paused.
  iOS and iPadOS play the playlist
  natively, which keeps native fullscreen and AirPlay; other browsers, the
  Android app included, use hls.js, and a browser without it plays the
  playlist natively when it can.
- A video with two or more audio tracks shows an **Audio track** menu in the
  player's **Settings**, and under the picture on a phone held upright, which
  names each track by number and by the title, language, and channel layout
  the file gives. Without a choice the viewer plays the track
  the file flags as default, or the first track when none is flagged. Only
  the first track plays directly, because a browser playing a file itself
  chooses its audio; any other track, including a default track that is not
  the first, plays as a copy or transcode of the video with that track's
  audio, and each track has its own segments. Changing the track keeps the
  playback position and whether the video was paused, and the choice lasts
  until the page reloads. The audio player always plays the first audio
  track of a video.
- Temporary video preparation failures receive bounded retries. A remaining
  failure keeps an inline Retry action. A direct file or copied video that the
  browser fails to decode is prepared again as a transcode, as the video
  player's [Playback mode](work-detail.md#current-behavior) menu also asks
  by hand; that recovery, explicit retries, and the menu retain
  the playback position and whether the video was paused.
- Generated video segments are rebuildable cache data under
  `/cache/transcodes/hls`, copied video segments under
  `/cache/transcodes/hls-remux` for H.264 and `/cache/transcodes/hls-remux-hevc`
  for HEVC, and audio segments under
  `/cache/transcodes/hls-audio`. The shared audio/video transcode LRU quota defaults to
  5 GiB. Segments are invalidated by the source path, size, modification time, or
  transcode profile changing. A segment is capped at 16 MiB, or 64 MiB with
  copied video. A video transcode holds one transcode slot and a 240 MiB quota
  reservation while it runs, a copy one slot and a reservation sized from the
  file's bitrate for its next 30 segments, and an audio encode one slot and
  100 MiB; each runs for at most 20 minutes and publishes each segment only
  once it is complete. Clearing the transcode
  cache stops running encodes first. Stale partial files left by an
  interrupted process are reclaimed.
- Prepared MP3 audio is rebuildable data under `/cache/transcodes/audio` and shares
  the transcode cache quota with video. Preparation is limited to four minutes
  and 512 MiB per file; incomplete or failed output is never published. Source
  changes invalidate the cached result. Originals remain unchanged.
- When FFmpeg cannot prepare a file, audio preparation, an audio or video
  encode that produces no segment, and realtime video conversion remember the
  failure for 30 seconds for that file revision.
  Requests in that time fail at once instead of occupying one of the encode
  slots, and a video whose copy failed is offered as a transcode; a changed
  file is tried again immediately.
- Tracked remote and remote-preview media is fetched through the configured
  source policy and proxied unchanged through the backend by default. The
  proxy keeps the browser-facing response same-origin and forwards range and
  conditional request headers, while never exposing the configured source URL.
  Remote responses are not sent through FFmpeg, including when a client sends
  `forceTranscode`; unsupported remote media must be fetched into a local or
  cache location before realtime conversion is available. Remote playback is
  streamed and is not written to `/cache`; the separate remote-source cache
  workflow remains independent.
- Prepared MP3 audio responses support random byte ranges and include their complete
  length. HLS video and audio segments are immutable for their source revision and are
  seekable through the complete VOD timeline. Transcoded video is bounded to
  720p and 60 frames per second, padded to even dimensions before `yuv420p`
  encoding, and produced with a conservative two-thread profile or the GPU
  encoder at up to 2800 kbit/s; copied video keeps the source picture. Video
  and audio conversions share a server-wide number of slots, two by default,
  which an administrator sets from 1 to 5 under **System → Cache & Fetch**.
  FFprobe has a small fixed concurrency limit, and embedded subtitle
  extraction runs one at a time in a slot of its own. Each has a short,
  bounded wait queue; requests that cannot acquire a slot promptly are
  rejected so a process cannot remain occupied for an unbounded period.
- The Docker image includes both `ffmpeg` and `ffprobe`. Other deployments must
  make both binaries available on the backend process `PATH`.
- Clicking a playable file queues naturally sorted playable files in the same
  folder and starts the selected file at zero.
- Work detail leads with Pause or Resume for the player's own track while the
  player holds the work. Otherwise it leads with Resume when the work has a
  positive unfinished cursor, or with Play, which queues the playable files of
  the folder the Directory opens on and starts the first at zero.
- Playback continues across navigation.
- Entering Work detail while a matching work is actively playing selects the
  current playback source and opens that track's folder. A paused queue, an
  unrelated playing work, and later playback started after the page opens keep
  the normal recommended directory. Manual source or edition changes also
  return directory navigation to the user's control.
- The four primary browse workspaces stay mounted after first use on every
  device.
- Browser queue persistence is isolated by server identity and authenticated
  user (or the anonymous principal when instance access is enabled). Unscoped
  v1 queue/progress state is discarded because it has no reliable owner; Dock
  mode and Mini position remain shared device preferences.
- One durable cursor is saved per user and canonical logical work family. It
  references the current edition/media item, source/location context, position,
  duration, completion state, and timestamp. Rapid updates are coalesced and
  sent serially; a transient database-busy response receives one short jittered
  retry.
- Browser queue persistence does not retain per-track progress. Reloaded queue
  metadata is refreshed from the server, and each restored item plays from its
  local copy unless you picked another source for it in the player; an item
  you have already started keeps playing from where it is. When the durable work cursor still
  points at the restored current track and is unfinished, that track continues
  from the saved position.
- The player dock supports Mini, Compact, and full Now Playing states, queue
  view, seeking, previous/next, skip controls, and repeat mode. The full view
  uses borderless transport glyphs, a thin scrubber with elapsed and remaining
  time, and the playback source between them. The source is a plain label
  unless **Quick source switching** is enabled in Settings and the track has
  more than one location; then it opens a menu of locations. Its secondary row holds lyrics,
  screen lyrics, repeat mode, sleep timer, and queue; playback speed and
  playback mode share the More menu beside the title, as rows of buttons. The Compact bar
  adds a Next control.
- The button in the top-right corner of the full view clears the whole queue,
  which also closes the player. It and **Clear** in the queue view both ask for
  a second press. Pressing anywhere else, pressing Escape, or waiting four
  seconds cancels it.
- While a track plays, the next track that end-of-track advancement would
  select is preloaded once the current track is within 45 seconds of its end
  or already fully buffered. Only that one track is warmed, through the same
  playback URL the player will request. A next track streamed as HLS has its
  playlist and first segment requested, which starts its encode. When the next
  track gets a complete MP3 conversion instead, the window grows with its
  length to a fortieth of its duration, so a two-hour file starts warming three
  minutes ahead and the conversion is ready. Preloading is skipped for repeat-one, the end of an ordered
  queue, a finishing sleep timer, and when the browser requests reduced data
  usage.
- Backward and forward seeking default to 10 and 30 seconds. Settings accepts
  whole-second values from 1 through 300 and stores them per server and user in
  the browser. The same values drive player buttons, keyboard shortcuts,
  browser Media Session actions, Android media controls, and the back and
  forward buttons and double taps of the video players.
- Space plays and pauses, and the left and right arrows seek back and forward
  by those values, except while typing in a text field or while a dialog or
  menu is open. A control reached with Tab shows a focus ring and keeps the
  keys it uses: a button keeps Space, and a slider, tab, or list keeps Space
  and the arrows. A control that was clicked or tapped keeps neither: the key
  controls playback and focus leaves the control. A seek bar reached with Tab
  moves by the same backward and forward values.
- Compact playback reserves page space on mobile and desktop so final actions
  are not covered. PWA update notices stack above the Compact dock.
- Mobile full playback uses edge-to-edge safe areas on every side. Bottom
  controls retain at least 44px touch height and additional home-indicator
  separation.
- Player time rendering is bounded to about two updates per second. The Android
  bridge coalesces pending state and normally calibrates native position every
  five seconds, while pause, seek, track, and speed changes remain immediate.
  Native builds use the Android media session only and disable backdrop blur;
  browser builds retain the browser Media Session integration.
- Compact metadata keeps the track title and circle visible, falling back to
  the work title when no circle is available. The two lines scroll as one
  measured group and pause briefly at the origin between loops, with
  reduced-motion support.
- Compact relative drag seeking maps a full-width drag to 20% of the track,
  bounded between 20 seconds and 10 minutes, then clamps the result to the
  playable duration.
- On a phone, swiping the Compact bar up opens the full view and swiping it
  down shrinks it to Mini; a sideways drag still seeks. Tapping Mini restores
  the Compact bar, and dragging Mini moves it to the nearer screen side.
- On a phone held upright, swiping a video player's picture or the bar above it
  down, or selecting the handle there, shrinks it into the Compact bar. Its
  sound plays on, and a video mark on the cover shows that selecting the bar or
  swiping it up opens the video again from where the sound reached. Closing the
  video ends it and brings back the queue it replaced, paused where it was,
  unless you have added tracks from elsewhere since. A video that was paused or
  muted leaves its sound paused, and a video without sound closes.
- While the current track is the sound of a video, **Watch video** on the cover
  in the full view opens that video from the same moment. It needs a connection
  to the server.
- Queue rows can be reordered by dragging their handle; the list scrolls near
  its edges and Escape cancels the drag. A focused handle also moves its row
  with the Up and Down arrow keys. Move-up, move-down, and remove remain in an
  Options menu that closes after selection, on Escape, or on outside
  interaction. Overflowing queue titles scroll without resizing the player.
- Text lyrics include LRC, SRT, VTT, ASS, and plain-text sidecars. A compound
  sidecar such as `track.mp3.vtt` is preferred for `track.mp3`, followed by a
  same-stem file and then normalized-name matches. LRC timestamps may count
  minutes past 99 or carry an hour field, as in `[100:00.00]` or
  `[01:40:00.00]`. ASS and SSA files are timed by their `Dialogue` lines in the
  field order their `Format` line declares; override tags such as `{\an8}` are
  left out.
- A normalized-name match ignores case, brackets, a leading track number, and
  separators, and compares names in composed Unicode form, so a name macOS
  stored decomposed still matches. A sound effect or music switch such as
  `SEあり`, `SE無し`, `SE ON`, `BGMなし`, or `効果音あり` is ignored, so
  `本編_SEなし.lrc` serves `本編_SEあり.wav`; a file for the track's own variant
  still ranks first. Names that differ only in their numbers, such as
  `01_opening.lrc` and `02_opening.wav`, name different tracks and never match.
- If several lyrics files match, the lyrics panel exposes an explicit choice
  instead of depending on database row order. Clearly generic same-directory
  names such as `lyrics` or `subtitle` may be shared by tracks in that folder.
- Work-detail audio rows expose the same Auto and explicit lyrics choices
  without requiring playback first. Selecting a persisted work updates any
  matching queued track immediately; remote-only preview choices remain
  temporary. Duplicate file names include their relative directory path.
- The expanded player sizes its artwork against both the available width and
  height, so portrait phones, short landscape phones, and small desktop windows
  keep the cover, title, and transport controls fully visible. Short landscape
  phones place the transport controls beside the artwork.
- When the current track has timed lyrics, the active line appears under the
  title; selecting it opens the lyrics view. The lyrics control opens the same
  view: it replaces the artwork on phones and opens a side column next to the
  now-playing column on desktop, where it shares tabs with the queue. The active
  line stays centered, manual scrolling pauses following for a few seconds, and
  selecting a line seeks to it. Tracks without matched lyrics keep the control
  disabled.
- The timing buttons beside timed lyrics move every line 0.5 seconds earlier or
  later, up to 30 seconds either way, and a reset button returns to the file's
  own timing. An LRC file's own `[offset:]` tag applies first, a positive
  value showing lines earlier, and your offset applies on top. The offset
  applies to the active line, line seeking, and screen lyrics. It belongs to the listener and the audio file, is saved for library
  audio and kept for the session elsewhere, and never changes the lyrics file.
- **Loudness normalization** in Settings evens out loudness between local
  tracks. It is off by default. **Turn loud tracks down** lowers a track whose
  integrated loudness is above -18 LUFS through the player's own volume, which
  also works during background playback. **Turn loud tracks down and quiet
  tracks up** also raises quieter tracks through Web Audio, by up to 12 dB and
  never past 1 dB below the measured peak, and Web Audio then applies the cuts
  too. Web Audio is used only when the media comes from the page's own server,
  so the Android app lowers tracks but does not raise them. iPhone and iPad do
  not let a page set media volume: there only the second choice, in Safari,
  changes loudness, and the iOS app plays every track at its own level. The
  server measures a file's EBU R 128 loudness and true peak
  with FFmpeg the first time it plays with normalization on, falling back to
  the sample peak, and keeps the result until the file changes. The server
  measures one file at a time without taking a transcode slot, so playback
  conversion never waits for it; the current track is measured first and the
  next queued track after it. A track plays at its own level until its
  measurement arrives and then moves to its new level smoothly. Web Audio
  starts only after you tap, click, or press a key on the page; until it runs,
  the second choice only lowers tracks, like the first, and iPhone and iPad
  play every track at its own level. Choosing another option keeps the current
  track playing, and the player stops using Web Audio when playback pauses or
  the next track starts. If Web Audio cannot continue after a call or another
  interruption, the track keeps playing without it until your next tap, click,
  or key press.
- Screen lyrics keep the current and next line visible outside the page.
  Browsers with Document Picture-in-Picture open a small always-on-top window
  that stays visible while the browser is minimized; other browsers with video
  Picture-in-Picture show a rendered lyrics video instead. The Android app shows
  a floating overlay above other apps while Kikoto is in the background. The
  overlay opens centered on screen and can be dragged vertically. It requires
  the "Display over other apps" permission and advances lines from the playback
  clock even when the WebView is throttled. The iOS app shows the lines in a
  Picture-in-Picture window that stays above other apps and keeps advancing
  while Kikoto is in the background. Once the track length is known, the window
  shows playback progress and the system skip back and skip forward buttons;
  iOS sets the skip interval.
- Every player mode reserves the same bottom page space, so switching between
  mini, compact, and full modes does not change the page height.

An authenticated user's explicit lyrics selection is stored per audio media
item. The preference targets the lyrics media item rather than a concrete file
location, so source replacement can choose another available location. `Auto`
clears the override and restores deterministic matching; an unavailable saved
choice falls back without deleting the preference. The lyrics timing offset is
stored beside the choice and stays when `Auto` clears it.

A lyrics assignment saved in **Manage lyrics** is the library default for an
audio file in one language, or as its fallback lyrics. Playback uses the
listener's explicit choice first, then the library assignments, then name
matching. Among the assignments it takes the first of your metadata languages
that has lyrics, then the fallback lyrics, then any other language, so changing your
metadata languages in Settings changes which lyrics a track opens with. The
lyrics list names the language of each assigned file. An assignment whose
lyrics file is no longer available is skipped without being deleted.

## Cursor Boundary

Explicit Resume applies persisted position. It targets the cursor's edition and
media item, tries the saved location, and then uses current source priority. The
work the player already holds continues from the player's own position instead. A
reloaded queue also continues the cursor for its restored current track when
that track is the cursor's media item, unless you have already played or sought
in it. When the cursor is on another track, as after you continued the work on
another device, Resume in work detail applies the cursor instead of starting the
restored track over. Direct track selection starts at zero. Switching or falling
back to another location during active playback preserves the current in-memory
time without rereading the cursor.

A track saves progress only after it has started playing or you have sought in
it. Hiding the page, locking the device, pausing, or switching tracks before
that leaves the saved cursor unchanged.

Remote preview playback does not persist a cursor until the remote work has
been synced into local media records.

## Preferred Locations

Playback prefers durable local files, then cache files, then remote stream
locations when available. Source outages do not disrupt already available
local or cached playback.

## Related Docs

- [Work detail](work-detail.md)
- [Sources](sources.md)
- [Reliability](../../operations/reliability.md)

## Sleep and headphone privacy

Sleep timers can rewind 0–120 minutes after pausing, clamped to the start of the current track. The same applies when finishing the track; Resume uses the rewound position. The preference is stored per server and account on the device. The Android and iOS apps pause when headphones or another external audio output disconnect, including in the background, and do not resume automatically on reconnection; Android also closes the floating lyrics overlay. Signing out or switching servers clears the Android app's web cache, so pages and images from the previous session are not kept on the device.

In the Android and iOS apps, **Privacy on this device** in Settings → Playback holds choices that the app stores for the device, across every server and account. Where iOS names a choice differently, the iOS name follows in parentheses:

- **Hide content in recent apps** (**Blur in the background**; on by default) keeps the current page out of the task preview. Android 13 and later leave the recent apps preview blank without affecting screenshots, recording, or casting. Android 12 and earlier also block screenshots, screen recording, and casting; this applies in split-screen and freeform windows. iOS blurs Kikoto in the app switcher and whenever Control Center, Notification Center, or another system screen covers it.
- **Media controls while locked** (**Now Playing details**; default **Hide cover**) sets what the media controls show: **Everything**, the text without the cover, or **App name only**. On Android it applies to the media notification, the lock screen, and connected Bluetooth or car displays while the device is locked, and unlocking restores the full controls. iOS cannot tell its media controls whether the device is locked, so the choice applies to the lock screen, Control Center, and connected displays at all times.
- **Confirm speaker playback** (on by default) asks before playback starts through the device speaker when no headphones or other audio output are connected. One confirmation lasts until an audio output connects or disconnects. Play from the notification, the lock screen, Control Center, or a media key waits for this confirmation in the app.
- **Block screenshots and recording** (**Hide from screenshots and recordings**; off by default) keeps Kikoto and its floating lyrics out of screenshots, screen recordings, and casting on Android, and blocks your own screenshots as well. iOS cannot stop a screenshot from being taken; the screenshot shows a blank page in place of Kikoto, though an open screen lyrics window still appears in it. Where iOS cannot blank the page, the setting reads **Hide while the screen is recorded or mirrored** and screenshots are not blocked. During a screen recording, AirPlay mirroring, or another capture, iOS covers Kikoto and closes screen lyrics, and Kikoto stays covered until the capture ends.
- **App lock** (Android only; off by default) covers Kikoto when you return to it until you unlock with a fingerprint, face, or the device screen lock; Kikoto stores no password of its own. **Lock after** sets how long Kikoto can stay in the background first: **Immediately** (the default), 1, 5, or 15 minutes. Starting the app always asks. The app lock needs a screen lock set up in Android settings. Playback and the media notification keep working while Kikoto is locked.

See [Personal data](personal-data.md) for durable listening history and transfer.
