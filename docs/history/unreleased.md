# Unreleased

> [!IMPORTANT]
> The Android app needs Android 8.0 or later. On Android 7.x the installed
> version keeps working, but this release does not install over it.

<details>
<summary><strong>Library and work detail</strong></summary>

- Folder image galleries and the image viewer's filmstrip load small thumbnails
  the server makes instead of the full images, and the viewer opens on a
  screen-sized preview, loading the full image only when you zoom in. Folders
  of large scans stay smooth on phones.
- Image thumbnails, in Records and work folders, show phone photos taken sideways
  upright and transparent pictures over black; Record thumbnails are made
  again once. Animated images still play in the viewer.
- The Delete folder and forget work review in Manage files uses the whole
  screen instead of being cut off at the workspace's edges, and dialogs with
  only a title, such as Manage files, keep a compact header.
- Record shows long names in full. The open folder's name appears under the
  path bar, file rows show up to three lines of a name, and selecting the
  title in the video player or photo viewer shows all of it. Every file and
  folder's **More actions** menu, now there for every account, opens
  **Details** with the whole name and path to copy.

</details>

<details>
<summary><strong>Sources and remote fetch</strong></summary>

- OpenList source cards show a title, circle, cover, and tags instead of only
  the folder name: from the Library or a catalog when Kikoto already knows the
  code, otherwise fetched from DLsite in the background for the page you open,
  one code at a time. A line above the cards counts what is still loading,
  offers **Try again** for details that failed, and names the time the page
  asks again while DLsite limits requests. System -> Cleanup -> Database
  removes the fetched card metadata and covers with **Remote card metadata**.
- An administrator can fill the cards of a whole OpenList source, or of one
  folder, from its index panel instead of page by page. **Work cards** under
  the index state counts the cards, works DLsite does not list, and failures,
  with **Fill N remaining**, **Stop**, or **Retry N failed**; a confirmation
  says about how many requests and how long it takes and can cache covers
  too. A running fill shows its progress and time left, lets pages you browse
  go first, and continues by itself after DLsite limits requests, waiting
  longer each time DLsite refuses again and stopping once it has refused for
  an hour. Every request of a work is paced, also for works DLsite does not
  list. The source tab shows the share as a small **Cards** badge.
- OpenList source search also matches the title, circle, tags, and voice
  actors on each card, tag, circle, and voice actor filters work for works
  with a card, and the tab sorts by release date, rating, and sales, with
  works lacking the value last. A Library work's own metadata stands in for
  its card. These details stay in the source tab and never reach Library
  tags, people, search, or recommendations.
- **Work cards** offers **Refresh older cards**, for cards older than 30 days
  to a year, and **Recheck N not found**, with the same confirmation, pacing,
  and progress as a fill. A card stays until a new answer replaces it. When a
  fill stops on its own, **Work cards** says why.
- An OpenList source can turn on **Fill cards of new works automatically**,
  off by default and for existing sources: after each run of a fully listed
  index, Kikoto fills the cards of the works that run found new, optionally
  with their covers, and leaves the works already indexed, and those a new
  index finds while it is first built, to **Fill N remaining**. The automatic
  fill shares the paced card lane, waits behind a fill already running, says
  it is automatic under **Work cards**, picks up the new works it left after a
  restart, and stops when the setting is turned off or the source's address,
  username, or root changes.

</details>

<details>
<summary><strong>Interface</strong></summary>

- Info colors follow the chosen theme color instead of a fixed cyan: progress
  lines, running work, and unsaved edits use the accent. Toasts sit on a plain
  surface with only a colored icon and countdown bar, and a warning toast shows
  a warning sign.
- Notices that only describe the current view, such as a past ranking or a run
  filter, use a quiet gray. Text a model wrote carries an outlined AI mark with
  a sparkle, and in the file name and lyrics lists the row shown in the side
  panel is tinted while a row with an unsaved edit carries a band.
- When your sign-in expires or is revoked while the app stays open, as on a
  phone, Kikoto returns to the sign-in page instead of showing pages that say
  the service is unavailable. It notices on the first refused request, and
  when the app returns to the foreground.
- Signing in lasts as long as you keep using Kikoto: a session expires only
  after 30 days without use, instead of 30 days after you signed in.

</details>

<details>
<summary><strong>Operations and reliability</strong></summary>

- The Go toolchain is updated to 1.26.12, which fixes excessive memory and CPU
  use when parsing uploads and media types (GO-2026-7037, GO-2026-7039), host
  names (GO-2026-7051), and proxied trailers (GO-2026-7052), and stops an
  HTTP/2 connection made through an HTTPS proxy from being reused for another
  destination (GO-2026-7049).
- The Android and iOS apps run on Capacitor 9. The Android app builds with
  Android Gradle Plugin 9.4 and Gradle 9.8 against Android 17 (API 37) and
  still targets Android 16. The iOS app builds Capacitor from the installed
  npm package through Swift Package Manager instead of a prebuilt framework.

</details>
