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

- Availability Watch has a schedule of its own. Its tab of the settings turns
  automatic checks on or off, sets their interval, shows the next one, and has
  **Check now**. It ran only after a subscription refresh. An upgrade gives the
  watch the refresh's interval, and turns it on where the refresh checked it.
- The settings of Discover are called **Discover settings**, and their tabs
  show and save schedules alike: **Run automatically**, **Interval**, the next
  run, and the latest one. The source of the watch no longer needs **Save**.
- The search field of **Watch** fills its row, the marks of works that enter or
  return to a ranking are no longer cut off in Chinese, and the ranking filter
  for new works reads **Released in the last 30 days**, apart from the 30-day
  ranking.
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
- **Manage files**, **Manage lyrics**, **Edit display names**, and **Translate
  with AI** show less at once: explanations of ordinary controls are gone, and
  a column shows only while it holds something. In **Manage files**, the other
  places appear when the work has any and **To be deleted** once the edit
  deletes something; before, both columns stayed open while empty.
- **Delete folder** in the **More folder actions** menu of **Manage files**
  deletes a work's folder and keeps the work with its metadata, playback
  history, Quick mark, and Lists, or forgets it too. Before, the folder could
  only be deleted together with the work, and not at all for a user who may not
  forget works or for a work with several folders.
- Deleting files of a work, its folder, merged folders, or a Record file asks
  once. A checkbox accepts what is lost and turns on the delete button, in
  place of a second screen that repeated the first. On a phone the dialog is
  one short column, with the files of a deleted folder folded.
- On a phone and in a narrow window, **Manage files** leaves the screen to the
  files. **Find identical files**, **Refresh**, and **Check sources** are in the
  same menu beside the title, **Keep all** and **Delete all** are in **Quick
  select**, **Sources** and **To delete** appear once they hold something, and
  **Final folder** marks only the files that change.
- On a phone layout, **Esc** pressed right after a menu opens closes the menu. In
  a dialog such as **Manage files** or **Edit metadata** it could close the
  dialog and drop its changes instead.
- **Translate with AI** is a smaller dialog. The bottom of it says how much text
  and how many lyrics tracks are sent, in place of the **What is sent** box.

</details>

<details>
<summary><strong>Record</strong></summary>

- **List view**, beside **Continue watching**, shows subfolders, videos, and
  photos as rows with a small picture, a longer name, and the type and size:
  one column on a phone, several on a wide screen. A photo has its **More
  actions** menu there, and the device remembers the view. The grid stays the
  default.
- Files and folders can be marked as favorites from **More actions**, and from
  a heart button in the photo viewer and, on a computer, the video player. A
  folder lists its favorites in a section at the top; everything also stays in
  its usual place, and the order of playback does not change.

</details>

<details>
<summary><strong>Development and docs</strong></summary>

- `make backend-mutation` changes one condition at a time in the named backend
  packages and lists the changes their tests do not notice.
- The development docs say how closely each kind of change is read before it
  merges, and which failures a change to library files is designed from.

</details>
