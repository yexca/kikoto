# Unreleased

<details>
<summary><strong>Offline downloads</strong></summary>

- The Android and iOS apps download a whole work, folders, or single files from its detail page, with their lyrics, and play downloaded files from the device even online. The first download asks where downloads go. Work cards mark downloaded works, and **Downloaded only** in the Library toolbar lists them.
- Settings on Android and iOS gains **Download management**: the download location (app storage, an SD card on Android, or a chosen folder), hiding a chosen folder from media apps on Android, Wi-Fi only, **Play downloads while online**, space used, the downloaded works, and the download queue. A downloaded work moves to another location in the background, and changing the location offers to move every download there.
- When the server cannot be reached, the Android and iOS apps open offline for the account last signed in, with a Library of downloads, a slim detail page, and progress recorded on the device and sent once the server confirms the same account. **Offline mode** in Download management enters the same mode by hand and contacts the server for nothing until it is turned off.
- A downloaded work the server no longer has, or no longer shows the account, keeps playing and is marked unavailable on that server.

</details>

<details>
<summary><strong>Record</strong></summary>

- A Record folder tile shows how far you got through its videos and audio
  files, including those in the folders inside it: a bar along the foot of the
  tile splits them into played, in progress, and not played. A folder you have
  not started shows no bar.

</details>

<details>
<summary><strong>Playback</strong></summary>

- Local, cached, and Record audio has three playback modes in the player's
  More menu: **Auto**, **Compatible**, and **Direct**. Auto switches a track
  that fails to decode to Compatible on its own, and Direct plays the
  original file without asking the server. Compatible and Direct apply to the
  current track, the queue, or every later track. A compatibility playback
  scope chosen as always enabled carries over as Compatible.
- The More menu shows playback speed and playback mode as rows of buttons.
- The video player's **Playback mode** menu gains **Direct**, which plays the
  file itself.

</details>

<details>
<summary><strong>Discover</strong></summary>

- Discover gains a Listed view of what the enabled DLTree sources list beyond
  the library: the works each sync newly listed, in batches, with a dot until
  you open the view; every listed work with text, circle, voice actor, tag,
  type, rating, and sales filters; the listed works grouped by circle; and
  picks from your For you profile with their reasons. Works you own are left
  out by default. A listed work is shown from its DLsite card, else from what
  the DLTree server lists, and its card is filled as you browse; it never
  becomes a library work.
- Circle and voice actor pages filter their catalog works to the ones a DLTree
  source lists, and the new works feed and rankings can show only the works a
  DLTree source lists or the library holds.

</details>

<details>
<summary><strong>Sources and remote fetch</strong></summary>

- A DLTree source shows the DLsite cards of the works it lists, can refresh or
  recheck them and retry the failed ones, and can fill the cards of the works
  each sync newly lists on its own, optionally caching their covers.
- A DLTree source reads the voice actors, sale date, work type, and listing
  batch a server declares, and reads a full listing once when the server starts
  declaring them. Servers that declare none sync as before. The contract is
  documented as the Work Index API reference.
- The works a DLTree source listed before the upgrade are not shown as new;
  the first sync that adds works marks those.

</details>

<details>
<summary><strong>Metadata and scans</strong></summary>

- DLsite metadata, covers, and creator catalogs reach DLsite through an HTTP,
  HTTPS, or SOCKS5h proxy even when the server's own DNS returns fake-IP or
  filtered addresses for DLsite: the proxy looks up DLsite's addresses itself.
  A SOCKS5 proxy, a direct connection, and other destinations still resolve
  locally, and an answer from a fake-IP or filtered range names that cause in
  the error.

</details>

<details>
<summary><strong>Operations and reliability</strong></summary>

- Behind a reverse proxy that terminates HTTPS, browser requests that send an
  `Origin` header, such as drawing For you, are accepted as same-origin when
  the proxy is listed in `KIKOTO_TRUSTED_PROXIES` and sets
  `X-Forwarded-Proto`; listing the public HTTPS origin in
  `KIKOTO_ALLOWED_ORIGINS` also still works.

</details>
