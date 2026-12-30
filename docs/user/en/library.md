# Library
[English](../en/library.md) · [简体中文](../zh-Hans/library.md) · [繁體中文](../zh-Hant/library.md) · [日本語](../ja/library.md) · [한국어](../ko/library.md)

The Library is the main browsing surface for works.

## Current Behavior

- Shows local, tracked, and configured remote source tabs.
- Uses server-side pagination for large result sets.
- Searches normalized titles, codes, language-edition aliases, circles, tags,
  voice credits, and staff credits before hydrating the current page. Provider-declared edition
  codes remain searchable without creating extra works or scanning raw metadata
  snapshots during a Library request.
- Matches search text literally and ignores width, letter case, kana script,
  and the form of a Chinese character: `100%` and `a_b` are not wildcards,
  full-width `ＡＢＣ` finds `abc`, katakana finds the same word written in
  hiragana, and Simplified Chinese `声优`, Traditional Chinese `聲優`, and
  Japanese `声優` find one another. Prefix a term with a
  clause such as `tag: 癒し`, `circle:`, `va:`, or `mytag:` to search one field.
  `staff:` searches every staff credit from DLsite, and `author:`,
  `scenario:`, and `illust:` search one staff role; `creator:` searches voice
  actors. Put `-` in front of `tag:`, `mytag:`, `circle:`, `va:`, or a staff
  clause to leave out the works that match, and quote a phrase, as in
  `"calm night"` or `circle:"Example Circle"`, to match it as a whole.
- A DLsite tag also matches its name in every language Kikoto has fetched for
  that tag: when an edition requested in English reports `Healing` for the tag
  shown as `癒し`, `tag: healing` finds both. Results whose tag, title, circle,
  voice credit, or staff credit equals the search term exactly appear before
  partial matches, and the selected sort orders each group.
- The `+` button in the search field opens a floating editor for a
  structured search condition. Selecting a condition badge edits it in the same
  popover without moving the results.
- Cards start in the **Full** mode, which shows every detail. The **Simple**
  mode shows the cover, the title, and one line with
  the circle and voice actors. The cover carries quiet status only: file
  source marks, a thin bar for your listening progress, and your Quick mark as
  a small icon. The code, age rating, series, tags, rating and sales, price,
  recommendation score, and the action row (DLsite, lists, your rating, and
  Quick mark) are the card's details. With a mouse they appear over the cards
  below while the pointer rests on the card, and with a keyboard while the
  card or one of its controls has focus. On a touch screen the arrow at the
  end of the credit line opens and closes them in place.
- **Full** cards show everything at once: cover, title, code, Circle / Series
  on one ellipsized line, voice metadata, local availability, source tags, and
  quick listening marks when available.
- Library and Favorites cards carry your own rating beside the Quick mark, the
  same control as in [work detail](work-detail.md#current-behavior) without
  its **Rate** label: a star with its number, or an empty star while the work
  is unrated.
- Measures provider tags into at most two card rows. A `+N` badge opens hidden
  tags in a popover; personal tags remain a separate user-owned row.
- Shows compact DL sales and a five-segment non-numeric rating comparison in one
  metrics row. A playback-history icon appears when a persisted cursor exists.
- Shows a lyrics icon when a track of the work has lyrics: a lyrics file
  assigned in **Manage lyrics**, or one matched to the track by name. Other
  text files, such as a readme or a script, do not count. A work without
  tracks of its own takes the status of its other editions.
- Shows the current price when normalized commercial metadata is available and
  labels zero-price works as Free.
- Shows the signed-in user's work tags separately from metadata tags on unified
  work cards and detail. `mytag:` filters personal tags without changing the
  provider `tag:` search meaning.
- Keeps source availability visually separate from metadata tags.
- Shows known age ratings beside the circle name on work cards while retaining
  the complete age metadata in work detail.
- Uses the same responsive grid for work collections across the Library,
  Favorites, circle detail, and voice detail surfaces. Column choices are
  shared instead of being reimplemented per page.
- Persists the selected work-collection column settings locally and applies
  them across Library, Favorites, circle work collections, and voice work
  collections.
- Supports stable seeded random ordering. A seed keeps pagination consistent;
  reshuffling creates a new seed rather than reversing an order.
- Defaults new Library views to Recently added, newest first, while
  preserving restored browse choices. Canonical URLs retain the query and
  non-default listening status; explicit browse parameters are also read.
- The Recommended order is personalized. Listening and Want receive leading
  slots, Unmarked is the main discovery pool, Relisten and Finished receive
  bounded insertions, and zero-slot states follow scheduled states. Each state shows a bounded set of recommendation
  candidates first, then every remaining matching work in stable seeded
  exploration order. Exact search matches still lead, totals include all
  matches, and changing page size does not change the order. This order does
  not rank the complete result set by personal affinity.
- Affinity uses favorite, tag, voice, and circle evidence, excludes the
  candidate's own feedback, strengthens repeated positive evidence up to five
  favorites' worth, and discounts common tags. Your
  [rating](work-detail.md#current-behavior) is the main evidence: four and five
  stars count as liking a work, one and two stars as disliking it, and three
  stars as neutral. A rated work counts only by its rating. For an unrated
  work, a favorite counts fully, Relisten counts half, Shelved counts lightly
  against its tags and creators, and Finished alone is neutral. One disliked
  work is enough to lower similar works; shelved works lower them only once
  enough of them agree. Seeded discovery, variation, and
  creator diversity affect candidate ordering, while badges retain affinity.
  Ordinary-sort badges score only the current page. Explanations show real
  affinity even outside the candidate set; query-specific ranking adjustments
  appear only when the displayed recommendation context applies. If that
  context expires, the explanation keeps the original session's affinity and
  omits ranking adjustments.
- A browser tab or native-app launch freezes its preference profile, listening
  lanes, and shared metadata version in one generation. Navigation, filters,
  pagination, card mutations, and reshuffles reuse that profile. Live favorite
  and listening changes appear on cards immediately and affect ranking in a new
  session. Shared features update in background, so a new session uses the
  latest fully published version and may lag metadata edits. A reshuffle
  changes only the seed. Browse membership and filters remain live: additions,
  deletions, availability, permissions, or personal filters can move page
  boundaries, while the same visible data stays deterministic and complete.
- Ordinary browsing and playback stay available during initial recommendation
  indexing. Failed optional badges offer an independent Retry with cards
  retained; failed recommendation preparation offers Retry beside the last
  loaded cards. The global player keeps playing during both failures.
- Remote recommendation badges also score works that have not been imported,
  using known localized tags and creator aliases. Turning badges on scores the
  current page in one batch without reloading the remote source, then reveals
  badges progressively (with reduced motion respected). Every scored work
  shows its score; scores meeting your highlight threshold are emphasized and
  lower scores appear muted. A score failure leaves the works available
  and offers Retry. Remote scores use the same frozen session preference profile
  and do not import any works.
- Offers recently played works, ordered per user from the one cursor owned by
  each logical work family, with the latest track position. The **Recently
  played** button in the toolbar opens the list, as a popover on wide screens
  and a sheet on phones, on any page and source.
- The Library toolbar holds the source tabs, the search field, the sort
  button, the **Mark filter** button, **Recently played**, and **View**. The
  sort button names the current order and opens the orders in a menu; the
  button beside it flips the direction, or, for Recommended and Random, draws
  a new order. Recommended always lists the best match first.
  **Your rating**, also offered in Favorites, orders works by the stars you
  gave them, equal ratings by the public rating, with unrated works last;
  remote sources do not offer it.
  **Mark filter** opens the Quick marks; while one is set, the button turns
  primary and shows that mark, and **All** clears it. Remote sources have no
  Mark filter.
- **View** opens a panel with the display options, the recommendation score
  switch for orders other than Recommended, and **Select works** on a remote
  source. The panel stays open while you change several settings.
- On wide screens the source tabs start with **Source visibility**, which
  sets whether each source's tab shows automatically, always, or never.
- On phones the header holds, beside the app icon, a source button that names
  the current source and opens every source in a menu, followed by the result
  count and **Search**. One toolbar row holds the sort button, **Mark filter**,
  **Recently played**, and **View**, which opens its panel as a sheet.
  **Search** turns the header into the search field and moves the source button
  and count to the start of the row, in place of **Recently played**. The field
  stays open while it holds a query or a search condition; **Cancel** clears
  the search and closes it.
- Display options start with **Cards**, a choice of **Full**, **Simple**,
  **Compact**, and **Mini** that is stored with the column settings,
  separately for phones and wide screens. **Full** is the default. Automatic
  wide-screen columns fit up to 5 full or simple cards, 6 compact cards, or 7
  mini cards in a row, and fewer when the window is narrower. Choosing a
  different mode resets the other display options to that mode's starting
  point, which can then be adjusted: automatic wide-screen columns in every
  mode, 24 works per page with automatic cover source marks for **Full**,
  **Simple**, and **Compact**, and 48 works per page with no cover source
  marks for **Mini**. Phone columns keep their own setting.
  **Compact** shows each work as a row
  in one phone column: the cover beside the code, title, circle and voice
  names, rating, sales, and price, then one row of tags with personal tags
  first and the last listening position when there is one. Two phone columns
  and wide screens show short tiles with the price on the cover and no tag
  row. **Mini** shows only the cover and up to two lines of the title, without
  the code, credits, tags, ratings, price, recommendation score, or action
  row, and automatic columns on phones show two covers in a row. Cover source
  marks follow their own display option in every mode, and a card opens its
  work the same way in every mode. The choice applies to Local, Tracked, and
  remote sources in the Library, including the remote loading placeholders.
- Uses one shared query across Local, Tracked, and configured remote sources.
  Each source retains its own pagination, sort, and scroll state, while grid
  column settings remain shared. A source cannot restore stale query text after
  the user clears it elsewhere.
- Keeps the active Local, Tracked, or remote-source page size in the **View**
  panel's display options. Local, Tracked, and remote sources all offer 24,
  48, or 96 works per page. Wide screens show a compact top pagination with
  result context and page navigation when the results span more than one
  page, and only the result count when they fit one page. Phones show the
  result count after the source button in the header and change pages from the
  bottom pagination. The bottom pagination lists the first, last, current, and
  neighboring pages; an ellipsis between them opens a field that goes to a
  typed page number.
- Keeps database cleanup out of Library. Metadata -> DLsite works -> Needs
  attention provides paged search, source checks, and confirmed
  local-information deletion for logical families with no available source or
  media location.
- `/no-source` and `/library/no-source` links open Metadata -> DLsite works ->
  Needs attention; `/library/all` and `/library/remote` links open the
  Library.
- When `KIKOTO_MODE=demo`, backend list, detail, and media responses admit
  only all-ages, permanently free works. Local works use normalized commercial
  metadata, where unknown metadata and temporary free promotions are excluded.
  The simulated remote sources only republish admitted local works.
  Demo sessions can play admitted full media but cannot mutate library,
  settings, or workflow state. Recommendation scores are simulated random
  values, labelled "Demo score, randomly generated" in explanations. They stay
  stable for each work in a demo session across reshuffles and do not show
  preference contributions or ranking adjustments.

Work cards use the same summary model on every collection surface, including
voice credits when they are known. Compact cards show at most two voice names
and summarize additional credits without allowing metadata to grow the card
unboundedly.

Favorites keeps only entity/search intent in the canonical URL. Its selected
list, favorite filters, ordering, seed, pagination, selection, and work anchor are
restored from the current history entry with user-scoped session fallback.
`All Favorites` aggregates works with a Quick mark and works you added to any
list. Its **Any mark** status filter shows only the works whose Quick mark is
not Unmarked; a link to the Marked system list opens that filter.
Other lists are user-created and keep explicit membership. The list button on a
work card or on work detail, a list icon with a plus while the work is in no
list, opens **Add to list**: your lists with a search field. On a card in
Library, Favorites, or Discover, the button of a work in a list names that list
like the work detail button when the card footer has room for the name;
otherwise it shows only the lit list icon. Each list you
check or clear is saved at once, and typing a name no list has offers to create
that list with the work in it. A smart list that holds the work through its
rule says so, and clearing it keeps the work out of that list. **Change lists**
on selected Favorites works shows the change each list will make, such as how
many works it adds, and applies them together; a list that holds only some of
the works stays untouched unless you change it. Phones open both as a bottom
sheet.

A smart list fills itself from tags. When you add a list, choose **Smart list**
and sort tags from the shared metadata tags and your own tags into three
groups: **Required tags** a work must all have, **Any of these tags** of which
it needs at least one, and **Excluded tags** it must have none of. An empty
group is skipped, but the rule needs at least one required or any-of tag. The
editor counts the matching works as you go. Works that match appear in the list without becoming
favorites. You can still add other works by hand, which makes them favorites
like in any list, and remove a matching work, which keeps it out of the list
until you add it again. The list only gathers works already in your library.
When works start to match later, the shelf shows how many are new and marks
them **New** until you choose **Mark all as seen**; choosing the new-works
count shows just those works. **Convert to regular list** in the list's editor keeps the works the list shows now as
an ordinary list, makes all of them favorites, and removes the rule. A tag that
is later hidden or deleted stays in the rule, crossed out, and matches no work.

Switching lists keeps the
controls and works in place while results load, and Shelved is the final
listening-state option. Playback cursors alone never add a work to Favorites.
**Filters** holds both work filters. The listening status shows how many of the
shelf's works carry each mark. The resource narrows favorite works by the
availability their cards show: Available (Local, Cached, or Remote), Local,
Remote, or Missing. While a filter is set the button names it, and **Clear
filters** resets both. A work whose files belong to another language edition
counts with that edition. The resource filter reads stored availability and
does not request a live remote refresh.

Followed circles and voice actors are the **Favorite** view of the Circles and
Voice Actors pages; `/favorites?entity=circles` and `/favorites?entity=voices`
open that view.

On wide screens a shelf list beside the results names All (the whole
collection) and your lists with their counts, in the same column form as the
Settings list. Each user list can show
an icon chosen in its editor, which is what tells the lists apart at a glance;
the list icon also appears in the add-to-list menus. The open shelf has a
one-line header: its icon, its name, and the result count with the page in
place of a top page bar; a description shows as the name's tooltip. Search, the
sort button, **Filters**, and **View**, which holds the display options and
**Select works**, sit beside the header, or below it on a narrower page.
**Hide shelves** at the start of the header row
hides the shelf list so the works fill the width, and **Show shelves** brings it
back; this device remembers the choice. On phones the app header names the open
shelf (the page name stands for All), followed by its works count and
**Search**; the name opens a menu of every shelf with its count, then **Add
list** and **Edit lists**. The row below the header holds the named sort,
**Filters**, and **View**, which opens a sheet with the display options and
**Select works**. **Search** turns the header into the search field and moves
the shelf's name and count to the start of that row; the field stays open while
it holds a query, and **Cancel** clears the search and closes it. Display
options switch works between cards and a denser list with each work's resume
point.

**Add list** in the shelves or the phone shelf menu and **Edit list** on a list's shelf open one list's
editor: its name with the icon beside it, an optional description, the rule of a
smart list with **Convert to regular list**, and **Delete list**. A name another list already uses is pointed out
but allowed. **Edit lists** shows every list; **Move up** and **Move down**
reorder them at once without leaving the open shelf, and opening a list there
edits it and returns to all lists with **Back**.

## Identity

Library cards represent unified works, not per-source copies. Remote cards can
track or sync a work before it has local files, but the resulting state attaches
to the same unified work identity. Track also persists the selected source tree
and opens that source in Tracked.

A remote card for a work the library already holds shows the source marks and
personal tags of its Library card beside the mark of the source being browsed,
such as Local when the work has local files. Automatic cover source marks leave
off the browsed source and other remote catalogs, so only the library's own
marks remain. Selecting a personal tag on the card filters the source by that
tag.

A remote source can hold several language editions of one work. When the
library already knows that work's edition family, a remote tab shows the
editions it returns as one card. The card presents one edition: the code the
search names, otherwise the first of your metadata languages the source has,
otherwise the family's own code. The code, title, cover, DLsite link, Track,
and Fetch on the card all belong to that edition. When the source returned more
than one edition, the languages button in the card footer lists them and opens
the one you choose. Editions of a family the library does not know yet appear
as separate cards. A result that fits on one page counts its cards; a result
over several pages counts the source's entries.

## Source Tabs

Source tabs should help users answer where a work can be played or fetched from.
They are not separate libraries with separate metadata ownership. Local,
tracked, cache, and remote facts all point back to the same work model.

## Related Docs

- [Work detail](work-detail.md)
- [Sources](sources.md)
- [Core boundaries](../../architecture/core-boundaries.md)
