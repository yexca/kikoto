# Unreleased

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
