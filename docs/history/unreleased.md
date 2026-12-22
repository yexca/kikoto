# Unreleased

<details>
<summary><strong>Library and work detail</strong></summary>

- A new Library view lists Recently added works first instead of
  Recommended. A sort you already chose is kept.

</details>

<details>
<summary><strong>Sources and remote fetch</strong></summary>

- The server no longer stops when DLsite refuses the request for a card on a
  page you browse. Card requests pause for a while instead.

</details>

<details>
<summary><strong>Operations and reliability</strong></summary>

- A server log line for a failed request names its method, route, status, and
  a request id, which the response returns in `X-Kikoto-Request-Id`. A request
  that takes 5 seconds or more to start its response is logged as a warning.
- `KIKOTO_LOG_LEVEL` sets how much the server logs. A Compose file of your own
  has to pass it to the container.

</details>

<details>
<summary><strong>Development and docs</strong></summary>

- The build toolchain is updated to Node.js 24.24.0 with npm 11.21.3.
- The Android and iOS apps use Capacitor 9.2, whose native bridge answers
  only the app's own top-level page (GHSA-7h4g-wwcm-g79w).

</details>
