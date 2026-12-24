# Unreleased

<details>
<summary><strong>Metadata and scans</strong></summary>

- A circle's DLsite series list their works again. Kikoto read the loading
  placeholder of the series page and stored 0 works, so the series link on a
  work opened nothing and a series subscription found no new works. Refresh a
  circle once to fill them.
- A series with more works than one DLsite page shows is read completely.
- A series that cannot be read during a circle refresh keeps its stored works,
  and the run is partial and names it. Its works were removed and the run
  still reported success.
- A series subscription no longer misses a new work when the series could not
  be read during that refresh. The work waits for the refresh that reads the
  series; it was skipped for good.
- A work you put in a series by hand stays there after a circle refresh.
- A circle refresh waits the request delay before each series page.
- A circle refresh fails when DLsite does not return one of the catalog pages,
  and keeps the stored catalog. It reported success: a full refresh marked the
  works of the unread pages as missing on DLsite, and a first refresh left them
  out for good. Run a full refresh on a circle that lacks works or shows such
  marks.
- A circle keeps its own name after a refresh. The refresh added the name's
  reading or the words for "brand profile", or cut the name at a slash, until
  the next metadata sync of one of its works. Refresh a circle to correct its
  name.

</details>

<details>
<summary><strong>Discover and Availability Watch</strong></summary>

- Availability Watch counts a work a DLTree source lists as available. Such a
  work has no **Track** or **Fetch**, since the source has no files, and moves
  to a source that has them once a check finds one. The watch's settings can
  also choose a DLTree source.
- A DLTree sync or an OpenList index run that finds a watched work makes it
  available and notifies at once, without waiting for the next check.
- A work reads as **Check failed**, with the reason, when a source could not
  answer whether it has it. It read as **Waiting**, so an OpenList source whose
  index was incomplete looked as if it did not have the work.

</details>

<details>
<summary><strong>Work detail</strong></summary>

- The DLTree card below the Directory is one line in Source info, which names
  the sources that list the work and opens the details and **Check now**. A
  work no source lists shows nothing; the card showed on every work.
- **Check sources** also asks the DLTree sources about the work.
- A work without any file source says so in the Hero and the Directory, which
  names the DLTree sources that list it. It read as files that could not be
  loaded, also after a check had not found it or once it was no longer tracked.
- The states of a work's sources, such as **Remote sources need checking**, are
  translated and follow a language change on the page, and so are the messages
  for a remote source that times out and a busy database. They were always
  English.

</details>

<details>
<summary><strong>Record</strong></summary>

- **List view**, beside **Continue watching**, shows subfolders, videos, and
  photos as rows with a small picture, a longer name, and the type and size:
  one column on a phone, several on a wide screen. A photo has its **More
  actions** menu there, and the device remembers the view. The grid stays the
  default.

</details>

<details>
<summary><strong>Development and docs</strong></summary>

- `make backend-mutation` changes one condition at a time in the named backend
  packages and lists the changes their tests do not notice.
- The development docs say how closely each kind of change is read before it
  merges, and which failures a change to library files is designed from.

</details>
