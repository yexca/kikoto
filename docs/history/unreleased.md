# Unreleased

> [!NOTE]
> Databases from v0.13.3 advance from schema 116 through migration 117. Right
> after the upgrade, the cards of works outside the library are linked to their
> tags in the background. Until that is done, a search in Listed or an OpenList
> source can miss some of them.

<details>
<summary><strong>Fetch</strong></summary>

- Fetch says at the top which language editions of the work are already in your
  library, with their folders, before you fetch another one. Only a small mark
  on the edition showed it.
- On a phone the Fetch dialog is one page instead of three tabs, with larger
  rows and one button. Conflicts are resolved at the top, and the edition and
  the save location open in sheets.
- You can keep choosing files while Fetch checks them. The list was locked
  after every change.
- Every file type in the work has a filter. Only the five most common had one.
- A check that fails says so in the dialog, with **Retry**.

</details>

<details>
<summary><strong>Video player</strong></summary>

- On a phone, swipe a video down and it shrinks into the player bar with its
  sound still playing. Tap the bar to watch again from where the sound reached.
  This works for videos in the Library and in Record.
- **Play as audio** opens the full audio player, and **Watch video** on its
  cover leads back. There was no way back to the picture.
- A Library video you listened to as audio continues from where the sound
  stopped.

</details>

<details>
<summary><strong>Tag languages</strong></summary>

- Works outside the library, in **Listed** and in an OpenList source, show
  their tags in your preferred metadata language, and searching for a tag finds
  them by its name in any language. They showed the names DLsite answered with,
  and the search matched only those. A tag no library work has keeps DLsite's
  name.
- **Fetch for edit** shows the fetched tags in your preferred metadata
  language, as it shows the current ones. A tag from a remote source could
  appear in the source's own language, and merging listed it twice.
- A For you reason, also in **Maybe like**, names a tag in your preferred
  metadata language, as the card below it does.

</details>

<details>
<summary><strong>Notifications</strong></summary>

- Many unread messages scroll in one list, with **Open Workflows** fixed below
  it. The panel had a second scrollbar that led to a long blank space.
- **Retry** and the other buttons on a pop-up notice answer a tap while the page
  behind it is still loading. The notice could move aside during the tap, and
  nothing happened.

</details>

<details>
<summary><strong>Metadata page</strong></summary>

- A missing cover can be dismissed. DLsite can keep a delisted work's metadata
  after its cover is gone, and that work stayed in **Needs attention** as
  **Cover update failed**, which no retry fixed and nothing could dismiss. It
  reads **Cover unavailable** after the next sync or **Retry**, and then offers
  **Dismiss**.
- The panel beside the work list lines every value up in one column, with each
  action below the state it belongs to. Long buttons such as **Fetch from** were
  cut off at its edge, and one failure offered the same retry twice.
- On a phone, **Edit metadata** and **Open work** stay in reach in that panel. A
  work with several issues pushed them out of the screen.

</details>

<details>
<summary><strong>Metadata editor</strong></summary>

- Saving **Fetch for edit** with the current or merged tags keeps your own tags
  and applies them at once. Tags DLsite gives were saved as added by you, a tag
  of yours could be lost when its number matched a DLsite tag's, and the kept
  tags appeared only after a later refresh.
- Keeping the current tags there keeps the tags you removed removed. They came
  back with the next refresh.

</details>

<details>
<summary><strong>Voice actors</strong></summary>

- The Voice actors list filters by catalog state: **Attention** for a catalog
  that needs another refresh, and **Never** for one that was never pulled. They
  replace **Available**, **Local**, **Remote**, and **Missing**.
- Remote works on a voice actor's page show their tags in your preferred
  metadata language, or in the source's fallback language with **Origin**, as
  remote browsing and work detail do. They showed the source's own tag names,
  such as Chinese ones. Works already found show the right names without a
  refresh, and the page's search finds a tag in any language the source gives.

</details>

<details>
<summary><strong>Notices and labels</strong></summary>

- Warnings, errors, and progress notices share one quiet look in every theme: a
  plain surface and text, with the color only in the icon. They filled the box,
  its border, and its text with yellow or red.
- Status labels use a soft tint without an outline.
- A work without a source, and an edition already in your library, are shown as
  information instead of a warning. A tracked source without a folder could say
  **No source linked** three times.

</details>

<details>
<summary><strong>Loading speed</strong></summary>

- Circle and voice actor pages open much faster in a large library. They looked
  up every edition of every work on its own.
- The Circles and Voice actors lists, the works list, Favorites, and recently
  played works load faster in a large library. Showing one page went through
  the files of the whole library.
- Restoring a play queue with many works is faster: its works load together.
- The Metadata tag list and the sources in the folder editor load faster, most
  of all when the database is on a slow disk or a Docker bind mount.

</details>

<details>
<summary><strong>Circles</strong></summary>

- **Never** in the Circles list shows the circles whose catalog was never
  pulled. The **Available**, **Local**, **Remote**, and **Missing** filters are
  gone.
- When a circle's latest work has several language editions, the circle's page
  and the Circles list name the same one.

</details>
