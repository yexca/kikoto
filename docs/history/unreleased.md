# Unreleased

<details>
<summary><strong>Library and work detail</strong></summary>

- A new Library view lists Recently added works first instead of
  Recommended. A sort you already chose is kept.
- A work card on a circle or voice actor page that no remote source has shows
  one mark, **No available source**, **Check failed**, or **Not checked**,
  instead of an error for each source. Its tooltip names each source's answer.

</details>

<details>
<summary><strong>Sources and remote fetch</strong></summary>

- Track and Fetch jobs from an OpenList source are retried when the server
  answers HTTP 429 or 5xx, or code 429, instead of failing at once.
- The server no longer stops when DLsite refuses the request for a card on a
  page you browse. Card requests pause for a while instead.

</details>

<details>
<summary><strong>Interface</strong></summary>

- The app opens in your language instead of showing English first. If the
  language fails to load or takes longer than five seconds, the app opens in
  English.
- Reloading the web app while the server is down opens the app from the copy
  the browser keeps. Those copies were never saved, so the reload could show a
  blank page.

</details>

<details>
<summary><strong>Operations and reliability</strong></summary>

- A defect in a background task no longer stops the server and everyone's
  playback. The task that failed is logged, waiting requests get an error, and
  long-running workers start again by themselves.
- Queued workflow jobs start as soon as a worker is free instead of up to two
  seconds later, and an idle server no longer writes to its database every two
  seconds.
- A run cancelled just as its job finishes stays cancelled. Some jobs, such as
  Track, media caching, and metadata refresh, could turn it into a finished
  run, start the workflows that follow it, or leave its trigger showing a
  result.
- The Kikoeru import options no longer fail for an account that is not an
  administrator while the server is busy with other requests.
- Refreshing the index of an OpenList source lists every folder again even
  when the server's clock was set back since the last listing. It skipped those
  folders and still reported the index as complete.
- A server log line for a failed request names its method, route, status, and
  a request id, which the response returns in `X-Kikoto-Request-Id`. Failures
  of the Record library, playback preparation, and model services, some of
  which left no line, are included. A request that takes 5 seconds or more to
  start its response is logged as a warning.
- `KIKOTO_LOG_LEVEL` sets how much the server logs. A Compose file of your own
  has to pass it to the container.

</details>

<details>
<summary><strong>Android and iOS apps</strong></summary>

- The apps decide whether they work with a server by the API level both
  declare instead of comparing release versions, so an app and a server of
  different versions show no notice while they are compatible. A server too
  old for the app is named as such.

</details>

<details>
<summary><strong>Development and docs</strong></summary>

- `contract/` records the API routes and the native app boundary that the
  server, the web app, and both apps test themselves against.
- The build toolchain is updated to Node.js 24.24.0 with npm 11.21.3.
- The Android and iOS apps use Capacitor 9.2, whose native bridge answers
  only the app's own top-level page (GHSA-7h4g-wwcm-g79w).

</details>
