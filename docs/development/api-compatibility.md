# API Compatibility

How a client and a server built from different versions decide whether they
work together, and what a change to the API or the native shells records.

## API Levels

An API level is an integer that names one state of the API. Release versions
take no part in compatibility, so a native app and a server need not share a
version.

| Level | Declared by | Meaning |
| --- | --- | --- |
| `apiLevel` | Server and client | The API level each one is built for |
| `minClientApiLevel` | Server | The oldest client level the server still answers correctly |
| `minServerApiLevel` | Client | The oldest server level the client still works with |

`GET /health` answers without authentication and carries the server's
`apiLevel` and `minClientApiLevel` beside its `version`. A server that declares
none counts as level 0. The server's levels are constants in
`internal/httpapi/health.go`, and the client's are in `lib/versioning`.

`appCompatibility` compares them in this order:

| Condition | Result | Notice in the native app |
| --- | --- | --- |
| Client `apiLevel` below `minClientApiLevel` | `client-update-required` | Stays until the app is updated |
| Server `apiLevel` below `minServerApiLevel` | `server-update-required` | Stays until the server is updated |
| Client `apiLevel` below the server's | `client-update-available` | Can be dismissed |
| Client `apiLevel` above the server's | `server-update-available` | Can be dismissed |
| Equal levels | `compatible` | None |

The browser app comes from the server it talks to and makes no such check.

## Shared Contract

`contract/` holds what the server, the web app, and the native shells agree
on. Tests on each side read it; no build ships it.

| File | Records | Checked by |
| --- | --- | --- |
| `api.json` | The levels, and every server route with the level that introduces it | Go and frontend unit tests |
| `native-routes.json` | Sample paths the shells may request with the session credential, that take a [media ticket](../architecture/frontend/native-shells.md#credentials-and-assets), or that offline downloads read | Go, frontend, Android JVM, and iOS contract tests |
| `native-plugins.json` | The methods and events of each app-local Capacitor plugin per shell | `make native-plugins-check` |

The route check covers methods and paths. No test compares request and
response fields with earlier levels, so review those by hand against the rules
below.

## Changing the API

Raise `apiLevel` at most once per release: the first change after a release tag
that a client can depend on raises it, and later changes of that release join
the same level. Change the constants and `contract/api.json` together.

- **Adding** a route, an optional request field, or a response field raises
  `apiLevel`. Record a route under the new level.
- **Removing or changing** a route, a field, or its meaning breaks older
  clients. Prefer keeping the old form. Otherwise raise `apiLevel` and set
  `minClientApiLevel` to it, and move a removed route to `removedRoutes` with
  that level.
- A client that **needs** something an older server lacks either falls back or
  raises `minServerApiLevel` to the level that adds it.
- A fix that leaves requests and responses as they are raises nothing.

## Changing the Native Boundary

- A new asset, media, or download route the shells request goes into
  `native-routes.json` first; the tests of each side then name every list that
  still lacks it.
- A plugin method or event goes into `native-plugins.json` for each shell that
  provides it. The web app checks for a plugin that only one shell has before
  it calls it.
