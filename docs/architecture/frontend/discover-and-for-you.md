# Discover and For You

How Discover's release feed, Rankings, Listed, and Watch views and the For you page
present works, follow their workflows, and keep their state in the address.

## Discover

The Discover page (`/discover`) is where to find what to listen to next. A
`/subscriptions` address redirects to it with its query, and `?view=for-you`
redirects to the For you page. It switches between four views, the release
feed, Rankings (`?view=rankings`), Listed (`?view=listed`, while the DLTree
summary reports an enabled source), and Watch (`?view=watch`, for accounts
that can run workflows; any other account sees the release feed), as tabs along the
top of the page with the page toolbar at the end of the same row (below the
tabs on a phone), and composes its settings as a dialog of one fixed height on
every tab, and as a sheet on phones; closing the dialog returns focus to the
settings icon. The page toolbar always holds the actions menu, the display
options, and the settings icon, in that order.

The feed, the subscription list, the schedule panel, and the subscribe button
that circle, series, and voice actor pages render live in
`features/subscriptions`; the Rankings view, its settings, and the shared
ranking state live in `features/rankings`; the Listed view lives in
`features/listed`; and the Watch view, the watch
configuration, and their shared state live in
`features/workflows/availability-watch`.

### Shared Cards

The views and For you compose the same card parts from shared code.
Their cards follow one display choice, kept apart from the Library's, offering
every card mode and starting with simple cards, in the shared work collection
grid. Each card is a fixed-height context strip above the layout card, with
the shared status badge and unread dot as its status vocabulary
(`components/work-card/WorkCardContext`), and the shared action footer orders
the actions and saves a rating or Quick mark. The shared section heading heads
the day groups, For you columns, Watch groups, and the dropped-out list. Each
view adapts its records to the work card view model itself, so the feature
folders do not import one another.

The release feed and Rankings offer the same actions on the works they show
(`components/work-collection/ShownWorksActions`): the page's actions menu
syncs their metadata or checks their sources, a status line in the view
follows the queued run with a link to it, the view reloads when the run ends,
and the source check's answers for codes without a work last for the visit.
Rankings names the recorded order the menu acts on to the page. The release
feed draws each day's families under a section heading.

### Rankings

Rankings shows one tracked ranking (`?list=`) as cards beside their rank,
under a two-row toolbar that sticks below the app header. The first row holds
segmented controls grouped by provider, in the fixed order of the lists, with
the annual lists behind one segment and a year choice, and the History and
refresh icons. The second row holds the order, the
filters with their counts, including the entries a remote source has, and a
status button that opens the update times and the comparison choice; on phones
both rows scroll sideways and the status wraps below them. A 30-day switch and a popularity or sales choice pick
the shown order (`?release=30d`, `?sort=sale`); each choice pushes a history
entry, and the last choice on each segment is a per-device preference that
names the order when it opens. A segment's unseen mark follows the order it
shows. The latest order is compared with a baseline
(`?compare=previous`, a snapshot id, or a time; the last visit when absent).
`?at=` shows the order in effect at a time instead, compared with the update
before it, chosen in the History popover by day and that day's updates in the
account's time zone, with a banner under the toolbar leading back to the
latest order; it does not record the ranking as seen. A card's context line
states a stay or best rank only when they add something, and the cover's
source marks say whether the library has the work. Ranking and release cards
share an icon Watch action, styled like the list and Quick mark actions
beside it, that is lit for a code already in Availability Watch. A finished annual ranking shows its ranks without movement. The
ranking settings show one line per ranking with its Show switch, relative pull
times, and a schedule summary that expands the row in place to edit the
interval and depth, pull it alone, or delete it after a confirmation; earlier
annual years and the history retention each collapse into one line.
Below the shared line, one line per pulling workflow states its latest pull.

### Listed

Listed (`features/listed`) browses the works enabled DLTree sources list,
through `lib/dltreeApi.ts`. The page reads the DLTree summary once: it decides
whether the tab shows, puts an unseen dot on it, offers a source picker in the
page toolbar when there are several sources, and gives the card coverage and
the optional list fields (a type filter needs `workType`). Opening the view
records the visit. The view stacks three sections, New listings, Maybe like,
and All, whose state lives in the address beside `view=listed`: `section`
(scrolled to once), `source`, `batch`, `newOwned`, and `newPage` for New
listings, and `browse=circles`, `q`, `ownership`, repeated `type`, `tag`,
`circle`, and `voice` terms (a leading `-` excludes), `order`, `desc`, and
`page` for All; `listedModel.ts` reads and writes them, leaving defaults out,
and leaving the view removes them. Filter changes replace the history entry,
and paging or browsing pushes one.

Items follow the rankings' work-or-fallback shape: a work renders as in the
Library, and any other code renders its fallback, with a listing-only badge
while the server fills its card. A page holding listing-only items reads
itself again every 10 seconds, at most six times. Maybe like keeps each
source's draw in memory for the tab, renders the For you reason label (the
`features/for-you` entry), and, for an account with `sources:write`, offers
the directed card fill the response proposes behind the OpenList fill
confirmation, then follows its progress, read again while it runs, with Stop. Circle tiles reuse the availability meter with a striped
listed segment and open the circle page with `?availability=listed` when the
circle is known. The page size (24, 48, or 96) is a per-device preference in
the display options.

The release feed and Rankings take a Listed only switch (`?listedOnly=1`)
while the view is available, and pass `listedOnly=true` to their endpoints. The
feed's switch leads the page toolbar; Rankings keeps its own beside its filters.

### Watch

Watch shows the Availability Watch pool: a summary with Add codes, whose
preview extracts codes from pasted codes, DLsite links, or mixed text; a
search, sort, and Select row; then the targets in groups (available, in
progress, waiting, failed checks, already in library). A target need not be a
work, so the shared card gets only its code, title, and cover; the context
line holds its state and, for a started Track or Fetch, View run, and the
footer keeps the shared order with Track and Fetch (the same buttons as New
releases' "Now available" cards), Check now, and Remove with its second-press
confirmation. Waiting and in-library targets fold to whole rows of the grid's
measured tracks unless a search is active. The page's Actions menu, the
selection bar, the cards, and the family dialog share one set of Track, Fetch,
Check now, Remove, and Clean up actions, and Fetch always passes through a
confirmation dialog that keeps the last extension exclusion in local storage,
scoped to the server.
Selection reuses the shared work selection bar, whose actions count what each
applies to.

`?target=<id>` opens a target's family dialog and `?dialog=ready` scrolls to
the available targets; with `&run=<id>` the page reads that run's newly
available codes and selects them. The page hands these to the view and
removes them from the address. `?panel=watch` without a view names the Watch
view, so a query the page writes with the Availability Watch settings open
always names its view.

### Discover Settings

The settings have three tabs: the subscription list with the refresh schedule,
the rankings with their pulls, and Availability Watch with its schedule and
source, which the workflows feature provides. Each tab starts with the shared
`ScheduleCard`: what a run does, the button that starts one, the Run
automatically and Interval rows, when it runs next, and the latest runs. A
ranking has its own interval, so its row holds the same two rows and the card
shows the soonest pull. Every choice saves as it changes. The Watch view and
its tab read one Availability Watch state, which loads when either is first
shown and polls while either is shown and the page is visible. A server
without a watch schedule leaves those rows out of the tab.

Each of the four Discover workflows (the two ranking pulls, the subscription
refresh, and Availability Watch) shows its latest run as one line in the card
of its tab: the run's state, when it ended, and a link to it in Workflows.
The line comes from the run list by workflow code, which includes every
trigger, read again every 4 seconds while a run is active and every 20 seconds
otherwise, merged with the run the panel's endpoint reports by keeping the
higher run id, so a run just requested shows before the list does. An account
without `workflows:run` has no run list: its line shows the endpoint's status
and no link. The panels take the permissions they need separately: the
subscription panel enables the schedule and **Refresh now** on `metadata:sync`
alone, and the subscriptions on `favorites:write`; Demo disables both. A
manual run's notice carries the run it queued.

`?panel=subscriptions`, `?panel=rankings`, or `?panel=watch` opens the
settings, and the settings button opens the tab of the current view; Listed
opens the subscriptions tab. `?page=`
names the feed page.

## For You

The For you page (`/for-you`, for accounts with `library:read`) composes
`features/for-you`, which holds the draws and their reason sentences, with
Discover's display choice; the display options and the settings icon sit at
the end of the temperature's row. It shows its three columns side by
side on a wide screen with row cards, and one after another with full,
simple, or mini cards, and a labelled random sample in the demo. One after
another, each column is a single row of as many whole cards as a row of the
card grid holds (`workRowColumnsClassName`). The row scrolls sideways and
snaps to whole cards, and the column heading holds two arrows that move it
while works lie past either end. `useWorksRow` measures the works in view and
keeps the row's position for the draw, so coming back from a work finds it in
place. While a simple card may have its details open, the row reaches down over
the next column, since a sideways scroller clips what hangs below it. Below the
three-column width, tabs choose the one column shown and replace its heading,
with that column's shuffle button beside them. Its settings are a dialog, a
sheet on phones, of one scrolling panel: the recommendation tuning of
`features/preferences` (`?panel=tuning`) followed by the recommendation
activity, which `?panel=activity` scrolls to. `/settings?tab=recommendation`
and `/maintenance?tab=recommendation` redirect to `/for-you?panel=tuning`.

The page draws every column on the first open, after a temperature change, and
after saved user preferences, and one column, without the other columns'
works, on its shuffle button. The settled draw is kept in
server-and-user-scoped session storage, with memory as the fallback, and
opening For you again in the same tab shows it without drawing; saved user
preferences clear it.

A column reports its works as shown once they are scrolled into view: when
half of its list is visible, or the list fills half of the usable screen,
whichever is less, so a column taller than the screen counts too. A column
that is one row reports only the works whose middle is in view, and the others
as the row moves to them. Only the list
of works counts, not the heading, and neither does what the fixed bars cover:
the list's scroll margin holds the bars at the top, and the page's scroll
padding the navigation and player at the bottom. A column its tab hides is
never in view. A new draw is reported at once where its column is in view, and
otherwise when it is scrolled to. The report is claimed by draw, column, and work in
the same session storage before it is sent, so scrolling back, a restored draw,
a tab switched back to, or a failed report never reports a work of a draw twice. A draw
without a `drawId` is not reported; see
[Recommendation Catalog And Generations](../data-model/recommendations.md).
