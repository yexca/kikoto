# DLTree Discovery

How the backend shows what the enabled DLTree sources list beyond the library:
the newly listed works, every listed work with filters, the listed works by
circle, and picks from the account's affinity profile. The server side of the
contract is the [Work Index API](work-index-api.md); the mirror's tables are in
[File availability](../data-model/file-availability.md).

A listed code never becomes a `work`. A code a work describes shows that work;
any other shows its `code_card`, else what the mirror says, and the card fill
asks DLsite for it as a page shows it.

## New Listings

A sync marks a code new (`dltree_entry.added_at`, the sync's time) only when it
adds the code to a mirror that was complete before the sync, whether it reads
the changes or a snapshot. The snapshot that builds a mirror, including the one
after the source's address changed, marks nothing, and a code whose title or
other fields change keeps its mark or its absence. A live lookup of one code
marks nothing either. After a sync that marked codes, the store calls
`OnNewCodes` with them, in code order. A sync stopped after it wrote its rows
but before it recorded its revision calls nothing; the next sync that finishes
also reports the codes marked after the last finished sync, so those reach
`OnNewCodes` once.

The new listings come in batches: a source whose server declares
`listedRevision` is batched by that revision, which also places the codes the
mirror was built with; any other source by the sync that marked them, and its
codes from the mirror's first snapshot are in no batch. A sync's batch holds
only codes such a source marked, so a code that only a revision-batched source
marked in the same second is in its revision batch alone, and a batch lists
the codes its total counts. A batch key is
`r:<source>:<revision>` or `t:<sync time>`; clients pass it back unread. The
latest 12 batches are listed, newest first, a revision batch from before the
mirror was built last.

Each account keeps when it last saw the new listings
(`user_preference.dltree_new_seen_at`); the summary counts the unowned codes
marked new after it, for the switcher's dot.

## Ownership

A listed code is owned locally when a work with the code has an available
local or cached file, and owned remotely when it has none but a tracked remote
location or an available presence on an enabled source. The `ownership`
filter keeps the unowned codes (`unowned`, the default), also the remotely
owned ones (`remote`), or every listed code (`all`).

## Reading Listed Codes

A list reads one enabled source's mirror rows when the request names the
source, and otherwise the merged listing (`dltree_listed`, see
[File Availability](../data-model/file-availability.md)), where each code an
enabled source lists is one row however many sources list it. Several sources
that list the same codes therefore cost what one does. A code whose sources
give it different values shows, and is found by, the value of the first source
by priority that gives one, as its details show it, including its work type.

Browsing reuses `codecard.Browse` over the mirror as a folder set with
fallback columns: text, circle, and voice actor terms and the release order
read the described work, else the found card, else the mirror's folded title,
circle, voice actors, and sale date. A tag, rating, or sales term reads only a
work or a card, since a mirror has none. The `added` order is the time a sync
marked the code; codes from a mirror's first snapshot sort as unmarked. A
`type` filter reads the mirror's `work_type` and keeps nothing on a server that
does not declare `workType`.

A page's codes that no work and no card describe are handed to the card fill's
page lane, as a folder source's page is (see
[Outbound Requests](outbound-requests.md)); the item says
`described: "listing"` until the card answers.

## Circles

The circle view groups every listed code by the folded circle of its found
card, else of its mirror row, and counts its local, remote, and unowned codes.
Grouping reads every listed code, so the groups are kept for a minute per
source and sync state, and a stored card ends them at once while no card fill
runs. A group names a circle page (`circleId`) only when its folded name
matches exactly one circle with a DLsite maker id, by display, manual,
provider, or alias name; `followed` is that circle's favorite. `affinity` is
what the account's profile adds for the circle, and breaks ties in every
order.

## Picks

Picks draw from the listed codes the account does not own, the way For you
draws its Maybe like column. The profile's 30 strongest liked circles, voice
actors, and tags, by what each adds to a work's affinity, are matched in SQL
against the circle and voice actors each code is listed with, read as the
list reads them (see Reading Listed Codes), so a disabled source's mirror
never matches, and the cards' circle, voice actors, and tags; at most 2,000
matches, best rated first, are scored in Go with the profile and drawn at the
account's temperature, each with its For you reason. For you's circle limit
counts the listed circle by its folded name, since the profile may not know the
circle. A profile with no feedback, or one no listed code matches, draws a cold
start instead: the codes whose card DLsite rated, else the newest codes. A draw
records nothing, so it has no impressions or rotation.

The directed fill asks DLsite for the cards of the unowned listed codes whose
listed circle or voice actors the profile likes, so picks can match them by
tag and rating too. It needs `sources:write`, runs on the card fill's job lane
as one job for the server, and is estimated before it starts: the matched
circles and voice actors, the codes without a card, and one request per code
at the configured request pacing.

## Source Cards

A DLTree source's cards count the codes its mirror lists. An administrator
refreshes or rechecks them, or asks again for the codes whose fill failed;
there is no fill of every listed code. A source with `autoFillCards` hands the
codes each sync marked new, of those no card and no described work covers, to
the job lane, as an OpenList source does with its index; turning it off stops
the automatic fill with `auto_off`, and a change of address stops every fill
of the source with `set_changed`. Unlike an OpenList index, the mirror keeps
no mark of what a sync handed over, so a restart drops an automatic fill that
had not finished.

## Listed Filters Elsewhere

The circle and voice actor pages' catalog works take the availability
`listed`: works no source plays that an enabled DLTree source lists, by their
logical code. Their detail counts them as `listedWorks` while a DLTree source
is enabled. The release feed and a ranking page take `listedOnly=true`, which
keeps the codes an enabled DLTree source lists and the ones the library plays;
the feed's unread count still counts every family, and a ranking item keeps
its rank in the whole list.

## Endpoints

Reads need `library:read`; the fills need `sources:write`.

| Request | Answer |
| --- | --- |
| `GET /api/dltree/summary` | Enabled sources with their declared fields and card coverage, the union of fields, the account's seen time, and the unseen new count. |
| `POST /api/dltree/new/seen` | Marks the new listings seen now; answers the summary. |
| `GET /api/dltree/new?source=&batch=&ownership=&page=&pageSize=` | The batches and one page of a batch, the latest by default, newest code first. |
| `GET /api/dltree/works?source=&q=&tag=&circle=&voice=&type=&ratingMin=&salesMin=&ownership=&order=&desc=&page=&pageSize=` | One page of listed codes; `tag`, `circle`, and `voice` repeat and exclude with a leading `-`; `order` is `code`, `added`, `release`, `rating`, or `sales`. |
| `GET /api/dltree/types?source=&ownership=` | Work types by count. |
| `GET /api/dltree/circles?source=&q=&ownership=&order=&page=&pageSize=` | One page of circles; `order` is `unowned`, `total`, `name`, or `latest`. |
| `GET /api/dltree/picks?source=&count=&exclude=` | Up to 12 picks with reasons, whether they are a cold start, and the directed fill's estimate for an administrator. |
| `POST`, `GET`, `DELETE /api/dltree/picks/fill` | Starts, reads, or stops the directed fill; answers its cards. |
| `POST /api/file-sources/{id}/dltree-cards/fills` | Refreshes or rechecks a source's cards, or retries the failed ones; answers the source. |
| `DELETE /api/file-sources/{id}/dltree-cards/fills/current` | Stops the source's card fill; answers the source. |

Page sizes are 24, 48, or 96. A DLTree source's `sync` carries the fields its
server declared and its `cards`, in the shape of an OpenList source's cards,
or null while its mirror is empty.
