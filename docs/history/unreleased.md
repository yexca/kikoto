# Unreleased

<details>
<summary><strong>Library and work detail</strong></summary>

- A loading placeholder appears only once a load takes longer than 200ms, so
  a page, list, panel, or dialog that answers quickly shows its content
  without a placeholder flashing first.
- A dialog that cannot be closed by pressing outside it or Escape, because it
  is working or holds unsaved input, pulses briefly instead of doing nothing,
  and a stray press outside keeps the focused field focused.
- The metadata editor closes on a press outside it or Escape until something
  is typed or changed.
- The native back button and swipe close a confirmation dialog instead of
  reaching the player or page under it, and close a menu opened over a dialog
  without closing the dialog.

</details>

<details>
<summary><strong>Header and Workflows</strong></summary>

- Quick actions and its Ctrl K / ⌘K shortcut are gone. Pages open from the
  sidebar, the bottom navigation, and the account menu; scans and Metadata
  start from their cards on Workflows; a work opens by its address.
- **Recover stale runs** sits beside the tabs on Workflows → **Needs
  attention** and reports how many runs it requeued or marked failed.
- Every page with views switches them through one icon tab row: Translation
  and Tags take it in place of their pills, and Discover, Metadata, and
  Workflows tabs gain icons. On a narrow row the tabs fold to icons and name
  only the open one, and a tab's count is read after its name. Selecting a
  tab keeps the tabs beside it in place. The Tags search sits at the end of
  the tab row.
- Translation keeps Refresh, and on Coverage its refresh, page size, and
  translate buttons, at the end of the tab row instead of a row of their own;
  the Coverage search ends the row of its target language and filter.
- **Language** in the account menu expands in place under its entry instead
  of opening a separate view. The UI language list drops its Auto entry:
  until a language is chosen, the interface follows the browser or device
  and the picker names that language.

</details>

<details>
<summary><strong>Playback</strong></summary>

- The player scrolls only the title or artist line that does not fit; when
  both overflow they start each cycle together. The full player's title and
  artist scroll instead of ending in an ellipsis, and a queue row scrolls its
  artist as well as its title while it plays, is pointed at, or has focus.

</details>

<details>
<summary><strong>Demo</strong></summary>

- Demo shows Record over a library it generates on start: short
  test-pattern videos, one with a subtitle sidecar and one with embedded
  subtitles, photos, and tone audio files with cover art. The Demo account
  has two samples under Continue watching, the Workflows page shows Record
  scan and Media details examples, and System → Library shows the record
  root as online. Demo ignores `KIKOTO_RECORD_ROOT` and never reads a
  `/record` mount.
- The Translation page in Demo lists sample runs and items over a few of its
  works, marked as samples and read-only, instead of only Coverage.
- Workflows in Demo also shows examples of Translate with AI, file editing,
  database backup and optimization, and subscription refresh; Updates lists a
  finished and a failed example Fetch and a subscription release; and
  System → Users lists sample accounts of each role.

</details>

<details>
<summary><strong>Sources and remote fetch</strong></summary>

- The file types a Fetch from the availability watch leaves out are kept for
  each server. Every server starts from the choice made before the upgrade.

</details>

<details>
<summary><strong>Development and docs</strong></summary>

- golangci-lint rejects the standard library's HTTP request helpers,
  default client, and transports by name outside `internal/outbound` and
  tests, and requires each `//nolint` to name its linter and a reason. `make backend-lint` lints the whole backend and lists
  every issue; `backend-lint-full` is gone.
- Oxlint holds the frontend dependency direction, keeps browser storage in
  `lib/clientStorage.ts`, and keeps loading placeholders in the shared
  skeleton. Backend Go and frontend source files stay within 800 lines
  unless `scripts/file-size-baseline.json` records them, and recorded files
  may not grow.
- The bug report form asks for the version info copied from About, a
  workflow run's log, and how the affected works reached the library.
- About lists the kikoeru and ComfyUI references under **Program design**.
- `golang.org/x/net` is updated to 0.63.0 and `modernc.org/sqlite` to
  1.63.0, with minor updates to the frontend libraries and tools, the Debian
  and nginx images, and `actions/setup-go`. The `cross-spawn`, `minimatch`,
  `glob`, `rimraf`, and `tar` development dependencies are patched for npm
  audit advisories; `tar` is pinned to 8.0.5.

</details>
