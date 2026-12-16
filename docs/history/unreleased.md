# Unreleased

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
