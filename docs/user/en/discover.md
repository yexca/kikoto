# Discover
[English](../en/discover.md) · [简体中文](../zh-Hans/discover.md) · [繁體中文](../zh-Hant/discover.md) · [日本語](../ja/discover.md) · [한국어](../ko/discover.md)

Discover is where you find what to listen to next beyond your own library.
**New releases** collects new works from the circles, series, and voice
actors you subscribe to, and works that Availability Watch finds on a
source; **Rankings** follows popular rankings and shows how they change;
**Listed** browses the works your DLTree sources list; and **Watch** holds the
works Availability Watch waits for. The switch at the top chooses the view,
and `/discover` opens **New releases**; a dot on **Rankings** means a ranking
changed since you last looked at it, and a dot on **Listed** that works you
do not own were newly listed since you last opened it. On a phone the switch
scrolls sideways. **Listed** is shown while at least one DLTree source is
enabled, and **Watch** to accounts that can open Workflows. Links to `/subscriptions` open
Discover. Draws from your own library are [For you](for-you.md), a page of
its own.

## Cards and Display Options

The views show works the same way, as [For you](for-you.md) does.

- A line above each card says why the work is there: what happened in New
  releases and through which subscription, how long a
  work has stayed in a ranking and its best rank, or a watched work's state.
  It leaves out what the card itself already shows. Green marks a work that
  is available, amber a check that failed, and a dot a new release you have
  not seen yet.
- **Display options**, at the top right, hold the **Cards** choice and the
  cards per row for every view. Discover and For you keep one choice,
  apart from the Library's, and start with **Simple**: the cover, the title, and the
  circle and voice actors, with the other facts and the actions on demand, as
  described in [Library](library.md). **Compact** puts a small cover beside
  the facts, in up to three columns, **Full** shows the Library's large cards,
  and **Mini** only the cover and title. Two phone columns of **Compact**
  cards show short tiles.
- The bottom of a card holds its actions, always in this order: DLsite, then
  **Watch**, the view's own actions such as **Track** and **Fetch**, your
  favorite lists, your rating, and **Quick mark**. Each appears only where it
  applies: **Watch** for a work your library has no files for (no local or
  cached files, and not tracked from a remote source), and the personal
  buttons for a work Kikoto knows.
- A work Kikoto has no metadata for shows its code on the cover, the title
  and circle the ranking, catalog, or list gives, and no rating line.
- The top right always shows **Actions**, **Display options**, and
  **Discover settings** in the same places.
- Each group of cards, such as a day of New releases or the available works
  in Watch, starts with a heading that counts its works.

## Subscribing

- Circle and voice actor pages have a bell beside **Favorite**; a series has
  one beside its DLsite link.
  Subscribing is separate from Favorite: a favorite records a preference, a
  subscription adds new works to **New releases** in Discover. Subscriptions
  are personal.
- A subscription starts with the catalog as it is: works already in the
  catalog are never counted as new. When the catalog was pulled recently, the
  subscription starts at once. Otherwise subscribing asks first: an account
  that may sync metadata can pull the catalog now, and the subscription starts
  when that pull succeeds; anyone else, or **Pull at next refresh**, waits for
  the next scheduled refresh. Until then the bell reads **Subscribed; waiting
  for the first catalog pull**.
- A circle subscription includes the circle's series. The bell on a series of
  a circle you subscribe to is unavailable, and subscribing to a circle lists
  the series subscriptions it replaces before it removes them.
- A voice actor's catalog comes from remote sources, so subscribing to a voice
  actor needs an enabled compatible remote source.
- Select the bell again to turn **Watch availability** on or off, open
  **Manage subscriptions**, or **Unsubscribe**. With **Watch availability** on,
  new works from that subscription are also added to Availability Watch when
  your account may edit its pool.

## New Releases

- **New releases** groups works by the day they reached your feed, newest day
  first, with one card per work family. Each day starts a new row, and its
  heading shows the date and how many works it has. Above each card are what
  happened and the subscriptions it came through; a circle or voice actor the
  card's credit line names is not repeated. The events are:
  - A new release: a new work appeared in a subscribed catalog. Most of the
    feed is new releases, so they carry no label.
  - **New edition**: a new language edition of a work released long before,
    such as a translation.
  - **Now available**: Availability Watch found the work on a source.
    Every account that can open Workflows receives these. While the library
    does not have the work and the source has its files, its card offers
    **Track** and **Fetch**, as in [Watch](#watch).
  A family with several events keeps one card, on the day of its newest event.
- **Display options** also choose how many days a page holds: 5, 10 (the
  default), or 15. Days without new works are skipped, so a page holds that
  many days that have works. A day starts at midnight in the time zone chosen
  in **Settings → Time zone**, or the device's when that is
  **Automatic**.
- A card shows the work once metadata knows it, or the catalog's title,
  circle, and code until then. Accounts that can run workflows and sync
  metadata can select the eye icon, **Add to Availability Watch**, to add a
  work the library does not have to Availability Watch; on a work already in
  the watch pool the eye is lit.
- **Actions** syncs the metadata of the works on the page or checks their
  sources; see
  [Syncing and checking shown works](#syncing-and-checking-shown-works).
- **Listed only**, at the top right while a DLTree source is enabled, keeps the
  works an enabled DLTree source lists. The address keeps the choice.
- Cards added since you last opened the feed are marked with a dot. The
  navigation shows how many there are, and opening the feed clears the count.
  A refresh that adds entries to your feed also sends one notification.
- Newly discovered works enter the release feed only when their release date
  is known and no more than 30 days before the refresh. Older or undated
  catalog discoveries add no release entry. A discount does not make an old
  work a new release.

## Rankings

- **Rankings** follows DLsite voice rankings and the popular lists of
  compatible remote sources. Every account sees the same rankings. The toolbar
  above the list stays in reach while you scroll, so you can switch ranking,
  order, or filter from anywhere in the list.
- The toolbar's first row chooses the ranking, grouped by where it comes from:
  **DLsite** with **24 hours**, **7 days**, **30 days**, **Annual**, and **All
  time**, then each remote source with its **Popular** list, in the sources'
  order. A dot on a ranking means the order it shows changed since you last
  opened it. The annual rankings share **Annual**, with a **Year** choice
  beside it. On a phone, the row scrolls sideways.
- **Popularity** and **Sales** choose how a DLsite ranking is ordered, and
  **Released in the last 30 days**, on the 24-hour, 7-day, and 30-day
  rankings, keeps only those works. Each choice is a ranking
  of its own, with its own updates, history, and seen state. The address keeps
  the choice, so a link opens the same order and Back returns to the previous
  choice; each ranking opens in the choice you last made on it on this device.
- **All**, **New**, **Moved**, **Not in library**, and **On a source**, beside
  the order, narrow the list and show how many works each keeps. **Not in
  library** keeps works your library has no files for: no local or cached
  files, and not tracked from a remote source. **On a source** keeps works a
  remote source is known to have. While a DLTree source is enabled, **Listed
  only** beside them keeps the works an enabled DLTree source lists, and the
  address keeps it. On a phone, the order and the filters share one row that
  scrolls sideways.
- The status at the end of the toolbar, such as **Updated 12:31 PM · vs your
  last visit**, says when the ranking was last updated and what it is compared
  with. Select it for the full times and **Compare with**: your last visit,
  the **Previous update**, or **Another time**. Opening the latest update
  records it as seen. Accounts that may sync metadata can pull the shown
  ranking again with the refresh button.
- Each work's card sits beside its rank. Under the rank, **New** marks a work
  that was not in the ranking before, **Back** a work that returns after
  leaving it, and an arrow how many places a work moved; a work that did not
  move shows nothing there. The line above the card states only what is worth
  knowing: how many days a work has stayed in the ranking when that is more
  than one, and its best rank when it once ranked higher. The cover's source
  marks show whether your library has the work. **Dropped out** at the end
  opens the works that left, with their former rank.
- A work Kikoto knows shows its title, cover, rating, and tags and opens as in
  the Library. Any other work shows the title and circle the ranking lists,
  and the cover when Kikoto already has it. Open a work to look it up, or
  select the eye icon to add a work that is not in the library to
  Availability Watch; a lit eye marks a work already in the watch pool. A
  work from a
  remote source's list opens on that source.
- Updating a ranking only records its order: it never adds works, syncs their
  metadata, checks sources, or tags them. **Actions**, at the top right of
  Discover, does that for the order shown when you ask; see
  [Syncing and checking shown works](#syncing-and-checking-shown-works).
  **On a source** then keeps the works a source has.
- When the latest update failed or a remote source is unavailable, the
  ranking keeps showing its last successful update and says so.
- A finished year of the annual ranking shows its final order: ranks without
  New, Back, or movement, the days in the ranking, or best ranks, with **All**,
  **Not in library**, and **On a source**. The toolbar says when the final
  order was recorded.

### History

- **History**, the clock beside the refresh button, shows a ranking as it was
  at an earlier time. Choose a **Date**, then one of that day's updates, or
  step with **Previous update** and **Next update**. While an earlier time is
  shown, a banner under the toolbar says so, and **Back to latest** returns to
  the current order. The address keeps the time, so a link opens the same
  view.
- A past order is compared with the update before it, and the days in the
  ranking and best ranks are hidden. Looking at history does not mark a
  ranking as seen.
- Times and days follow the time zone chosen in **Settings → Time
  zone**, or the device's when that is **Automatic**, as in New releases.
  History shows when the order was pulled and last confirmed. When no pull ran
  between that confirmation and the chosen time, it says so.
- For dates before the full history, only the order at the end of each day is
  kept, and History says so.

## Listed

**Listed** browses the works your enabled
[DLTree sources](sources.md#dltree-sources) list, owned or not, in three
sections from top to bottom: **New listings**, **Maybe like**, and **All**.
Every account that can open the Library sees it while a DLTree source is
enabled. With more than one DLTree source, **List source** at the top right
chooses one source or **All sources**; a work several sources list shows
once. The address keeps the section, the source, and every filter, so a link
or Back opens the same view.

- A work Kikoto knows shows as in the Library. Any other work shows what its
  card holds: the facts DLsite gave when the card was filled, or, until then,
  the title and circle the list gives, with a dashed badge that names the
  source and **Filling card**. Kikoto fills those cards as you
  browse, and the cards update on their own. A work DLsite does not list
  shows **Not on DLsite**.
- Opening **Listed** records your visit, which clears the dot on the switch.
- Works count as owned when the library has local or cached files for them.
  The **Ownership** choice keeps **Not owned** works (the default),
  **Not owned or remote**, which adds works only a remote source holds, or
  **All works**.
- **Display options** also choose how many works a page of **New listings**
  and **All** holds: 24, 48, or 96.

### New listings

**New listings** shows the works a sync added to a list since the source's
first complete sync, one batch at a time: works the source listed together
form a batch. The chips above the cards choose one of the latest 12
batches, the first labelled **Latest** with its day; the heading counts the
batch's works. Batches the list already held when the source first synced
have no date: they come last and read **Before first sync**, numbered when
there are several. Until a sync brings a dated batch, New listings is hidden
and **Listed** opens on **Maybe like** and **All**. It shows works you do not own; **Include owned** adds the
others. **View all** opens **All** ordered by the date works were listed,
newest first. A source's first sync, and the sync that follows a change of
its address, add no new listings.

### Maybe like

**Maybe like** draws a few listed works you do not own, with the reason
above each card, as in [For you](for-you.md): a circle or voice actor you
like, or a high rating. A draw holds at most two works of one circle unless
there are too few others to fill it. Until your listening says what you like,
it picks by DLsite rating and sales, and the heading says so. **Draw again**
draws other works; the draw stays the same while the tab stays open.

Tags and ratings come from cards, so works without a card can only match by
circle or voice actor. When many works by circles and voice actors you like
have no card yet, an account that manages sources sees how many and **Fill
cards**. It confirms first with the number of works, the most DLsite requests
that takes, and about how long, and offers **Also cache covers**; the fill
then runs like a source's [work card fill](sources.md#work-cards). While it
runs, also after a reload, the section shows its progress and **Stop**.

### All

**All** lists every listed work, by code with the newest first. The toolbar
searches titles, circles, voice actors, and codes, and chooses **Browse by**
**Works** or **Circles**, the order, and **Ownership**. Works can be ordered
by **Code**, **Listed date**, **Release date**, **Rating**, or **Sales**.
**Type** filters by work type when a DLTree source provides it.

Above the works, a bar shows how much of the list a card describes: through
a library work, a DLsite card, or DLsite not listing the work. Tag and rating
filters and orders match only works with a card.

**Circles** shows the circles of the listed works as tiles, ordered by
**Most not owned**, **Most listed**, **Name**, or **Latest work**. Each tile
counts the circle's listed works and those you do not own, and its bar shows
local works, remote works, and, striped, listed works you do not own. A tile
for a circle Kikoto knows opens its circle page with the **Listed** filter;
any other tile lists that circle's works in **All**, with a chip that removes
the filter.

## Watch

**Watch** shows the Availability Watch pool, which every account that can
open Workflows shares. Availability Watch only monitors: it reports when a
source offers a watched work and never tracks or fetches on its own.
Each check first refreshes the code's DLsite family, and any edition of the
family on a source makes the work available. What to do with an
available work is your choice, here.

A [DLTree source](sources.md#dltree-sources) counts as well, although it only
lists works and has no files. A work found only there is **Available**
without **Track** and **Fetch**, and checks go on looking until a source that
has its files offers it. When a DLTree sync or an OpenList index run finds a
watched work, the work becomes available then, without waiting for the next
check.

- At the top are how many works the pool watches, how many are available, in
  progress, waiting, or failed their last check, and when it last checked
  one. To watch more works, paste codes, DLsite work links, or a mixed list
  into the field beside them. Before anything is added, the field lists the
  new codes, those already watched (including another edition of a watched
  work), and the text that is not a code; **Add** adds only the new codes.
- Below them, search the pool by code or title, choose **Date added** or
  **Release date** to order it, newest first, and **Select** works.
- The works come in five groups, in this order:
  - **Available**: a source offers the work, or another edition of
    its family, and the library does not have it.
  - **In progress**: a Track or Fetch was started. The line above the card
    says whether it is queued, running, failed, or done, with **View run**.
  - **Waiting**: no source has the work yet.
  - **Check failed**: a source did not answer the last check, and no other
    has the work; the line above the card says why. An OpenList source whose
    [index](sources.md#openlist-index) is incomplete cannot answer for a work
    the index does not hold yet.
  - **Already in library**: the work has local or cached files or is tracked
    from a remote source, the same rule as a ranking's **Not in library**.
    These stay in the pool until you clean them up.

  **Waiting** and **Already in library** show their first two rows of cards,
  or more rows on a narrow screen, and **Show all**; a search shows every
  match.
- A watched work need not be in the library, so its card shows the code and
  the title and cover Kikoto knows for its family. The line above it shows
  its state, then the source for an available work, with the edition
  found when it is another edition of the family, when it was last checked
  for a waiting work, or why the last check failed.
- The bottom of a card holds, after DLsite, **Track** and **Fetch** on an
  available work whose source has its files, as on a remote source's cards.
  When a source offers only another edition, the buttons name that edition's
  code and Fetch shows it, since that is the code tracked or fetched. A
  waiting or failed work, and one found only on a DLTree source, has
  **Check now**, which checks only that work. Every card has **Remove**,
  which removes the work from the pool after a second press.
- Select a card to open the work's family: every known edition, which one a
  source offers, and **Open**, **Track**, **Fetch**, **Check now**, and
  **Remove from watch**. A work found only on a DLTree source has **Open**
  once Kikoto has its metadata.
- **Select** turns on checkboxes on the cards and a bar with **Fetch**,
  **Track**, **Check now**, and **Remove**. Each action counts the selected
  works it applies to; in a mixed selection it says so, such as "3 of 5 can
  be fetched", and acts only on those. Removing several works asks first.
- **Actions** at the top right has:
  - **Check now**: checks every waiting work, failed check, and work found
    only on a DLTree source.
  - **Fetch all available**: fetches every available work whose source has
    its files.
  - **Clean up**: removes the works already in the library and the works
    whose Track or Fetch is done, after a confirmation that counts both.
- Fetch asks first. The confirmation states how many works it fetches, which
  ones a source offers only as another edition (shown as the watched code
  and the edition fetched), the sources they come from, and which file
  extensions to leave out. That exclusion is remembered on the device for the
  next Fetch. One Fetch takes at most 100 works through the same bulk Fetch a
  remote source's selection uses, one run per source; the rest stay available
  for the next Fetch. Each work then shows its own Fetch run.
- Adding, removing, cleaning up, and **Check now** need the permission to sync
  metadata. **Track** and **Fetch** need their own remote permissions; without
  one, the button stays in place, disabled, and its tooltip says why.

## Syncing and checking shown works

**Actions**, at the top right of Discover, works on the works New releases or
Rankings shows, only when you ask. Each action takes only the works that still need it, at
most 100 at a time, and says so when none does.

- **Sync metadata**, for accounts that may sync metadata, syncs DLsite metadata
  for the works without it and those synced more than a day ago. Works Kikoto
  does not know yet are added with their title, cover, rating, and tags, but
  without files, so a ranking still shows them as **Not in library**.
- **Check sources**, for accounts that may track remote works, asks each
  enabled compatible remote source which works it has. It skips works with
  files, works already known to be on a source, and works checked in the last
  day. A source that has a work shows on its card. For a work Kikoto knows,
  the answer is kept as its source; for the others, it lasts until you leave
  the page.

Both run in the background. A line above the works shows the run with **View
run**, and the page reloads when it ends.

## Discover Settings

The settings icon at the top right, **Discover settings**, opens the
settings with three tabs: **Subscriptions**, **Rankings**, and **Watch**. They
open in a dialog, or a sheet on a phone, on the tab of the view:
**Subscriptions** from New releases and Listed, **Rankings** from Rankings, and
**Watch** from Watch. Close them with the `×`, Escape, or by selecting outside.

Every account shares the schedules, so each tab starts with one in the same
form:

- What one run does, and a button that starts one now. Its notice has **View
  run**.
- **Run automatically** and **Interval**, which save as you change them. Each
  ranking has these in its own row.
- When it runs next, and how the last run stands, such as **Running**,
  **Succeeded · 2 hr. ago**, or **Failed**. The last run opens in Workflows,
  where a failure's details are; the time and the link need the permission to
  open Workflows.

Accounts that may sync metadata change the schedules and start runs; the
others can read them.

The **Subscriptions** tab holds:

- **Refresh schedule**: one refresh pulls each subscribed catalog once, syncs
  the metadata of new works, and adds them to the subscribers' feeds. A
  catalog pulled in the last six hours, for example by a detail page refresh,
  is not pulled again, and one refresh syncs at most 60 new works; the rest
  wait for the next refresh. The interval is 1 hour to 7 days, 24 hours by
  default, and **Refresh now** starts a refresh at any time. Neither needs
  permission to change subscriptions.
- Your circle, series, and voice actor subscriptions with their state
  (**Active** or **Waiting for first pull**), when the catalog was last
  pulled, and their **Watch availability** option.

## Availability Watch

- The **Watch** tab of the settings holds the watch's own
  **Check schedule**, from 1 hour to 7 days, 24 hours by default, and the
  **Source** it checks: **Any healthy source**, or one remote or DLTree
  source. The works it watches, and what to do with them, are in the
  [Watch](#watch) view. The tab is shown to accounts that can open Workflows.
- **Check now**, in the tab and in Watch, checks at any time. A check that
  falls due during a subscription refresh starts when the refresh ends, so it
  includes the works the refresh added to the watch. An empty pool is not
  checked.
- **Latest check** shows the last check, on schedule or started by hand;
  Workflows keeps the watch's run history.
- A notification about newly available works opens **Watch** at its
  **Available** works with the works that check found already selected, so
  **Fetch** in the selection bar fetches them.

## Ranking Settings

The **Rankings** tab lists every ranking Kikoto can follow. Accounts that may
sync metadata change them; others can only read them.

- **Pull schedule** shows when the next ranking is pulled; each ranking has
  its own interval, in its row. **Refresh all** pulls every shown ranking now;
  its notice has **View run**, or **View runs** when it queued several pulls.
  **Latest DLsite pull** and, once a remote source's list is shown, **Latest
  remote source pull** show how each last ended, such as **Failed · 2 hr.
  ago**.
- **DLsite voice rankings** has, in the order of the Rankings toolbar, a row
  for 24 hours, 7 days, and 30 days, **Annual** for the year in progress,
  **Earlier years**, and **All time**. A pull of a DLsite ranking pulls each
  of its orders. **Remote source popular lists** has a row for each enabled
  compatible remote source.
- Each row starts with its **Show** switch, followed by when the ranking was
  pulled and is next pulled, such as **Pulled 12 min. ago · next in 48 min.**,
  and a warning when the last pull failed or the source is unavailable.
  Showing a ranking for the first time starts it and queues its first pull. A
  ranking that is not shown is dimmed and keeps only its switch.
- The summary at the end of a shown row, such as **Every hour · Top 100**,
  opens the row in place: **Run automatically**, its **Interval**, how many
  places to keep (**Top 10** to **Top 100**), **Pull now** for this ranking
  alone, and **Delete with history…**, which asks before it deletes the
  ranking and every update recorded for it.
- A refresh requested during a pull is queued for the next run. Cancelling a
  pull stops that run; automatic pulls continue on their schedule.
- Each ranking is pulled on its own schedule:

  | Ranking | Default | Choices |
  | --- | --- | --- |
  | 24 hours | 1 hour | 20 minutes to 24 hours |
  | 7 days | 6 hours | 1 hour to 7 days |
  | 30 days | 24 hours | 6 hours to 7 days |
  | Annual, year in progress | 7 days | 24 hours to 30 days |
  | All time | 7 days | 24 hours to 30 days |
  | Remote source popular list | 24 hours | 1 hour to 7 days |

  DLsite updates its 24-hour ranking every 20 minutes, its 7-day ranking
  hourly, and its 30-day ranking daily. A failed pull, or one in which some
  orders failed, is tried again after an hour, then two, and so on, never
  later than the ranking's interval; an order that failed keeps showing its
  last update. An order that did not change adds no new update.
- From 3 January in Japan, the final order of the annual ranking of the year
  in progress is pulled once, by popularity and by sales, and kept. With
  **Continue with the next year**, in its opened row and on by default, the
  next year's ranking then starts with the same settings.
- **Earlier years** lists the years already added on one line and opens their
  rows. **Add years** adds earlier years, which are pulled once and kept as
  their final order.
- **History** states how long history is kept, such as **Every change for 30
  days, then daily for 1 year**. Select it to choose **Keep every change for**
  (30 days by default) and **Then keep each day's order for** (1 year by
  default, or **Forever**). The daily order is the one at the end of each day
  in Japan. Finished annual rankings, the latest order, and the update each
  account last viewed are always kept. Older updates are removed by the
  [Database records](settings.md) cleanup.

## Demo

Demo shows a sample feed, subscription list, and sample rankings with a
short history and obviously fictional names and codes. Nothing can be
subscribed, refreshed, or opened.
