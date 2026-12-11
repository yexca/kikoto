# Unreleased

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

</details>

<details>
<summary><strong>Operations and reliability</strong></summary>

- The Go toolchain is updated to 1.26.12, which fixes excessive memory and CPU
  use when parsing uploads and media types (GO-2026-7037, GO-2026-7039), host
  names (GO-2026-7051), and proxied trailers (GO-2026-7052), and stops an
  HTTP/2 connection made through an HTTPS proxy from being reused for another
  destination (GO-2026-7049).

</details>
