# Source Availability

How the backend checks whether remote sources offer library works, and how Availability Watch monitors them.

## Source Availability

Source availability is checked by the backend instead of frontend fan-out.
The local library scan does not check remote source availability. A remote
source that becomes usable, by being created enabled, switched on, or given
another API URL, queues one [source presence check](#source-presence-check)
with the default options and the trigger type `source_change`; renaming or
reordering an enabled source queues nothing, and a source that cannot answer
work checks is skipped. An OpenList source queues that check only once its
[index](#openlist-index) is complete.

A check reports a work `not_found` only when the source answered that it has no
such work: its lookup returned 404 and its search, which reports its
pagination and holds every match in the answer, holds no such code. A search
that fails, reports no pagination, or answers with fewer matches than its
reported total, as a source that caps its pages or whose search does not match
codes does, settles nothing: the listing is read page by page instead. A lookup answered 404 whose search and
listing cannot be read, a timeout, or any
other failure is an `error`, whatever the error text says. Only an answer
changes the work's stored `source` presence: `available` or `missing`. An
`error` keeps the presence the source last reported and only advances when the
work was last asked, recording `unknown` for a work the source never answered
for.

An OpenList source answers from its [index](#openlist-index): a code the
index holds is found, and a code a complete index lacks is not found. A code
an incomplete index lacks is looked up through the work's other editions, as
a source that answers 404 is: another edition the index holds makes the work
available, and finding none leaves the code neither found nor absent. That
lookup answers 409 `source_index_incomplete`; a check records it as an
`error` that marks the work as not checked because of the index, not as a
failure of the source, and leaves the source's health alone.

## OpenList Index

An OpenList source keeps an index of its folders in the database (see
[File Availability](../data-model/file-availability.md)). Browsing its tab and
work lookups read the index and never wait for the server; only a work's file
tree and the health probe ask the server. OpenList answers a storage that is
down as it answers a path it does not have, so a tree the server answers as
missing settles nothing alone: the nearest folder above it that the server
lists decides. While that listing still holds the work folder, or holds
nothing at all, as OpenList lists a storage whose disk is not mounted, the
work stays indexed and the tree read answers an error, not an absence. Once
it holds other entries but not the work folder, the work leaves the index,
its parent folder is marked pending, and a `refresh` run of that folder
starts unless another run is active, so the index is not complete until that
folder is listed again.
Search reads the index together with what describes each code: the Library
work's metadata when a work with a metadata snapshot has the code, otherwise
its `found` code card (see
[File Availability](../data-model/file-availability.md)). Each word matches
on its own a work's code, its folder name, or the description's title,
circle, tags, in any language their shared tags have a name in, or voice
actors; `tag:`, `circle:`, and `va:` clauses, their
exclusions, and rating and sales minimums match the description, so a code
nothing describes matches none of them and no exclusion removes it.
Library-only clauses such as `mytag:` filter pages read from the index up to
a fixed number of works, past which the search answers `search_too_broad`;
other catalog clauses, such as `lang:`, match no indexed work. The tab orders
by code, by when the folder last changed, or by the description's release
date, rating, or sales, with codes nothing describes last in both
directions; any other order lists by code and the answer says the order was
not applied. One query matches, orders, counts, and pages the source's codes,
so a page costs the same at any depth of a large index.

An index run lists folders level by level from the root down to the source's
folder depth. One folder's listing is written in transactions of 500 rows:
its work folders, which the local scan's rule finds and which are not listed
further; its new subfolders, as pending; and the removal of the work folders
and subfolder trees it no longer holds. The folder is marked `listed` last,
so a run stopped partway leaves it pending. Entry names are kept as the
server gives them, spaces included. A listing that fails marks the
folder `failed` with the kind of failure (`unauthorized`, `forbidden`,
`not_found`, `timeout`, `rate_limited`, `too_large`, or `unavailable`)
and keeps the rows it had. A listing is read page by page and each page
reports the folder's total; pages whose totals differ, or that together hold
another count, were read while the folder changed and may have skipped an
entry, so the folder is read once more and otherwise fails as `unavailable`.
A listing that holds nothing at all, of the root or of a folder that held
work folders or folders, fails as `unavailable` as well, since a storage
whose disk is not mounted lists that way; only a one-folder refresh asked in
Settings writes it as the folder's listing. A folder below the root answered
`not_found` is settled by the nearest folder above it that the server lists:
when that listing holds other entries but not the folder, it is written as
that folder's listing, which removes the missing folder's tree; otherwise the
folder is marked `failed`. A run stops at the first refused sign-in or
answer to send later, after five failed folders in a row, when the index
would hold more than 50,000 folders, or when it is stopped, and keeps what it
wrote. A run kind is one of:

- `root` lists the root folder alone.
- `continue` lists every pending or failed folder of a subtree, the root's
  by default.
- `refresh` lists one folder again, or with `recursive` each folder of its
  subtree, asking the server to bypass its cache (see
  [Outbound Requests](../backend/outbound-requests.md)), and replaces its rows
  in place. A recursive refresh first marks the listed folders of its subtree
  pending, so the index is not complete while it runs or after it stops
  early: a work folder moved from a folder it listed already to one it has
  not listed yet is in neither listing.
- `rebuild` refreshes every folder from the root.

One run per source runs at a time. A run never applies a source's settings;
only a save does, so a run asked under settings the index no longer follows,
by a caller that read the source before a save, does not start. A run asked
in Settings brings the index to the source's settings first. A run that
ends, other than by a shutdown, reports the codes of the work folders it
added that the index held in no folder before, whichever run it was, when the
index was complete under its current settings before the run, so not while a
deeper folder depth is still being listed; a source
with `config.autoFillCards` fills their cards (see
[File Availability](../data-model/file-availability.md)). A save that changes the address, username,
or root deletes the index, stops the source's card fill, and lists the new
root; one that changes only the
folder depth keeps what the new depth still covers, deleting the folders and
work folders below it or marking the folders at the old depth's last level
pending; a password change keeps the index. Disabling a source stops its run;
deleting it stops its run and its card fill and deletes its index. A source that is created or
switched on, or whose address, username, root, or depth changed while
enabled, records that a source change is waiting, and its source presence
check is queued once, when the index is next complete, or at once if it
already is. One that is created or switched on, or whose address, username,
or root changed, marks its root pending before listing it, so its check waits
for that listing rather than an index kept while the source was off; while
another run is active, the root is listed once that run ends, unless that run
is stopped. Starting from the job runner a minute after the server starts,
and after a running layout migration, a run that a shutdown interrupted
resumes where it stopped, and an enabled source without an index, or whose
root is not listed, lists its root.

The index endpoints require `sources:write` and answer 409
`source_not_usable` for a source that is not an OpenList source:

- `GET /api/file-sources/{id}/openlist-index` answers the index state: its
  status (`none`, `partial`, or `complete`), work and folder counts, last
  complete listing and attempt, why the last run stopped, the active run's
  progress, `followUp` while a run that just ended is still starting what
  follows it (the automatic card fill or a queued root listing), whether the
  server honored a refresh, and the source's `cards`
  (see [File Availability](../data-model/file-availability.md)).
- `GET /api/file-sources/{id}/openlist-index/dirs?path=` answers one folder
  and its subfolders, each with its listing status, counts, and its subtree's
  work, pending, and failed counts, and the card counts of the folder's
  subtree as `cards`. A folder the index does not hold answers 404.
- `GET /api/file-sources/{id}/openlist-index/works?path=&page=&pageSize=`
  pages the work folders directly in one folder, 50 a page by default and at
  most 200.
- `POST /api/file-sources/{id}/openlist-index/runs` with
  `{action, path, recursive}` starts a run of an enabled source and answers
  202 with the state; a refresh needs a path, a path the index does not hold
  answers 404, a source with a run answers 409 `index_run_active`, and one
  saved while the run was asked answers 409 `source_changed`.
- `DELETE /api/file-sources/{id}/openlist-index/runs/current` stops the run
  and answers the state.
- `POST /api/file-sources/{id}/openlist-index/card-fills` with
  `{path, cacheCovers, retryFailed, mode, olderThanDays}` starts the source's
  card fill, of the whole index or of `path`'s subtree, or of the codes whose
  fill failed with `retryFailed`, and answers 202 with the state. `mode`
  `refresh` asks again about the `found` cards fetched more than
  `olderThanDays` (30, 90, 180, or 365) ago, and `recheck` about the
  `not_found` cards; another mode or age answers 400 `invalid_request`. A
  path the index does not hold answers 404, an index without works answers
  409 `index_none`, and a source whose fill runs answers 409
  `card_fill_active`.
- `DELETE /api/file-sources/{id}/openlist-index/card-fills/current` stops the
  card fill after the code being requested and answers the state.

`GET /api/file-sources` gives an OpenList source an `openListIndex` with the
index status, counts, run, `followUp`, stop reason, and `cards`, and its
tab's works answer carries the same summary as `index`. A summary names no
path.

## DLTree Listings

A DLTree source answers only whether its server lists a code, so it takes no
part in source availability or presence checks. [Availability Watch](#availability-watch)
reads its mirror. Each source keeps a mirror (`dltree_entry`) that a sync brings to the server's
revision: it reads the health probe, stops when the revision and the declared
optional fields are unchanged, reads the changes since the stored revision or,
without one, when the server answers `since_expired`, when the server's
revision is below the stored one because its history started again, or when
it declares other optional fields than at the last sync, the snapshot, and
writes the listing after its last page. What a sync adds to a complete mirror
is marked new (see [DLTree Discovery](../backend/dltree-discovery.md)). The database has one writer, so the listing is written in
transactions of 500 rows with other writes between them; a snapshot deletes
the codes the server no longer lists instead of emptying the mirror first, and
the revision is recorded last. A sync stopped partway leaves rows of the new
revision beside the old revision's state, which the next sync settles by
reading the changes since that revision again, or a snapshot. A sync is
bounded at 30 minutes, and each request of it at 2 minutes, so a stalled page
ends that request and not the sync's budget. A sync that fails while reading or
reaches the bound changes only the attempt and the source's health. Every sync
runs under the server's lifetime, so a stop ends it and a sync cancelled at
shutdown records nothing. `POST /api/file-sources/{id}/dltree-sync` syncs any
enabled source; it finishes even if the request is dropped and answers with
the source, its health and sync state included. A source syncs on its own only
with `config.autoSync`, which a new source leaves off: after a save that adds
or enables it, turns `autoSync` on, or changes its address or token, and from
a job-runner check every 15 minutes once its interval has passed since its
last attempt. One sync per source runs at a time. Recording a lookup's answer
for one code waits only for a sync's writes, not for the pages it reads. The sync
state reports
`syncing` while a sync of the source is started or running in the process. A
save marks the sync it starts before answering, so its answer shows it and
Settings reads the source list again until the sync ends, as it does while a
work check runs, and shows the health each recorded. A save that changes the
address deletes the mirror and sync state in its transaction and again once it
has committed, which also ends the validity of every sync that read the source
before: such a sync writes and records nothing and reports that the source
changed, and a sync started by Sync now is read again against the new address
once. The next sync takes a snapshot of the new server, so no sync reports
success on the old server's revision or leaves its listing behind.

`GET /api/dltree-listings?codes=...` reads the mirrors of enabled sources for
up to 500 codes and says whether any DLTree source is enabled, so card badges
stop asking when none is. `GET /api/works/{code}/dltree-listings` lists every
enabled source with its row for the code; the `POST` form first asks each
source's lookup and records the answer. Visitors limited to local content
reach none of these routes.

## Source Presence Check

`source_presence_check` asks one remote source whether library works exist
there. Its options are:

- `sourceId`: an enabled source whose type supports work lookups and that has
  an API endpoint. A run request or trigger that names any other source is
  rejected, and a queued run whose source changed fails without a retry.
- `library`: `local` (the default) selects works with an available local
  presence; `all` selects every work with a primary code.
- `filter`: `no_remote_source` (the default) selects works without an
  available source or tracked presence and without an available remote stream
  location; `all` applies no filter.
- `limit`: the most works one run checks, from 1 to 1000 (default 100).

When more works match than the limit, works the source has never been asked
about come first, then the works it checked longest ago, so repeated runs
cover the whole selection. The selection is fixed when the run starts and kept
in its checkpoint.

The run first probes the source with the same helper and 10-second timeout as
the manual **Check health** action in source settings and records its
`health_status`. An unavailable source fails the run before any work is
checked, so an outage never marks works missing. Each selected work is then
looked up once through the source's paced crawl lane, as a per-work
[source availability](#source-availability) check does, and an answer is
recorded as that work's `source` presence (`available` or `missing`). A
failed lookup changes no stored presence. The run
never creates works. After five failed lookups in a row it stops and leaves
the remaining works for a later run; a lookup an incomplete OpenList index
cannot answer is counted apart and does not add to that streak.

The run `succeeds` when every lookup answered, is `partial` when any lookup
failed or an incomplete index could not answer one, and `fails` on an
unavailable source or an internal error. The summary records the source, the
options, and the selected, checked, available, missing, failed,
index-incomplete (`index_incomplete_works`), skipped, and unchecked counts. Upstream errors, which can
name the endpoint, go only to the server log.

One run per source is queued or running at a time: a manual start, retry, or
trigger dispatch for that source while one is active returns that run. Manual
runs (`POST /api/workflow-runs/source-presence-check`), retries, and Startup
and interval triggers require `workflows:run` and `sources:write`; a trigger
stores the run options, its `sourceId` included, in its config. Each source
has at most one Startup and one interval trigger, in place of the one Startup
trigger per workflow that other workflows keep, and the workflow trigger API
answers 409 to a second one of a kind for the same source. No trigger is
seeded.

The check is configured on its source, not on the Workflows page. `GET
/api/file-sources` lists, for each remote source that answers work checks, a
`presenceCheck` with the source's latest run (id, status, when it ended or
started, and its checked and available counts), the soonest next run of its
enabled interval trigger, the `options` Run and its triggers share, and its
`startup` and `schedule` checks: whether each is on, the interval, and why a
switched-off one was paused. `PUT /api/file-sources/{id}/presence-check`
requires `workflows:run` and `sources:write` and replaces the options and
both checks of that source in one transaction, answering with the same
`presenceCheck`. A check switched on is created or updated, one switched off
keeps its stored trigger paused, and a later duplicate of a kind, from a
database that held several, is removed; until then the oldest supplies the
interval and options and any enabled one switches the kind on. Switching a
check on requires a source a run could check; saving options or switching
checks off does not. An interval check that stays on at the same interval
keeps its next run.

Source settings show the check's line under the source and read it again every
few seconds while a check is queued or running. The source's check dialog
keeps one set of options for Run and the automatic checks and saves every
change through that request, so a failed save changes nothing.
Disabling a source pauses its triggers like every other source dependency;
deleting a source deletes its source presence check triggers, which would have
nowhere left to show.

## Availability Watch

Availability Watch is one instance-level system workflow with a shared
monitoring pool, rather than one watch per user. It only monitors: a check
reports which watched works a source offers and never tracks or
fetches. Authorized users edit the pool of normalized work codes, and its
settings select a compatible remote source or a DLTree source, or any source,
and hold its schedule. A change to either records the user whose permissions
govern the scheduled checks.

It has one fixed interval trigger, like the
[subscription refresh](catalog-refresh-and-subscriptions.md#creator-subscriptions):
on or off, and an interval from 1 to 168 hours (24 by default), set with
`PUT /api/availability-watch/schedule`. Startup plans its first run. A due
check runs for the account that last configured the watch and is skipped while
the pool has nothing to check. While a subscription refresh or another check
is queued or running, it waits in steps of five minutes, so the works a
refresh adds to the pool are in the check that follows. **Check now** on the
Discover page queues a check directly, for the whole pool or for listed
targets (`POST /api/availability-watch/run` with optional `targetIds`). The
run lists show its runs and link to that page; no page edits or deletes the
trigger.
Each execution snapshots the active targets it checks and records a normal
workflow run, node runs (pool, family metadata, availability check, available
works), and a durable job; only one check is queued or running at a time.
Before checking a waiting or failed target, the run synchronizes the code's
DLsite family metadata when it has not been refreshed within a day; a watched
code is an explicitly requested metadata root, so this may create its edition
works. A metadata failure marks only the metadata node partial and the check
uses the family already known; a code DLsite does not list is checked alone.
The target is available when a source offers any edition of its
family: the watched code first, then the other editions and provider-declared
edition codes, at most 32. The healthy remote sources are asked first; when
none offers an edition, the mirrors of the enabled DLTree sources are read,
without a request to their servers. The target records which source and
edition was found, and Track, Fetch, and opening the remote work use that
edition. Results never materialize new `work` rows.

A DLTree source has no files, so a target available there has no Track or
Fetch (`availableHasFiles` is false in the view), and every check asks the
remote sources about it again until one offers it or the library has the
work. It then moves to that source without being reported a second time; one
its DLTree source no longer lists waits again. A target a remote source
offers is not checked again.

A target waits only when every source in scope answered that it has no
edition. When a source did not answer, no other offers the work, and no
DLTree source lists it, the check of that target failed and the run is
partial. The target's error says why: a remote source failed its health
probe, the check failed, or the index of an OpenList source is incomplete,
since a code such an index lacks may be in a folder it has not listed.

An OpenList source's index and a DLTree source's mirror are stored lists.
After an index run that ends other than by a shutdown, and after a sync that
changed the mirror, the targets no source offers are looked up in that list,
as are the ones only a DLTree source lists when the list is an index. When it
holds any, a check of those targets is queued with the trigger reason
`source_list_updated:{sourceId}` for the account that last configured the
watch. That check reads the list alone: it refreshes no family metadata,
probes no source, and leaves a target the list does not hold as it is. A
watch set to another source ignores the list. A list that changes while a
check is queued or running is looked up when that check ends; the ones still
to look up are kept in memory, so after a restart the next check covers them.

Because a check refreshes DLsite metadata, the settings, target
edits, cleanup, and checks require `workflows:run` and `metadata:sync`. A
scheduled check re-checks the configuring account's permissions.

A successful check that finds new available works creates a notification for
every enabled account that holds `workflows:run`, which opens the Watch view
at its available targets with that run's newly available codes selected, and
adds each newly available work to those accounts' release feeds.

Track and Fetch of available targets are started by hand. `POST
/api/availability-watch/track` and `POST /api/availability-watch/fetch` take
at most 100 `targetIds`, and Fetch an `excludeExtensions` list. They need the
permissions of a bulk Track or Fetch (see
[Workflow Permissions](workflows-page.md#workflow-permissions)): `remote:track`, or
`remote:fetch` with `metadata:sync`. Each queues one `remote_bulk_action`
run per source for the listed targets that are available on a remote source,
are not in the library, and have no run of that action queued or running, acting on the
edition each target found. In
the same transaction the targets reference the bulk run; when the bulk run
starts a target's Track or Fetch, the target references that run instead, and
a failure leaves the target on the bulk run with a reason. The view reports
each referenced run's status.

The Watch view groups targets by these rules: a target with a Track or Fetch
queued or running is in progress; otherwise one whose watched code or found
edition has local, cached, or tracked remote files is in the library (the
rule of a ranking's in-library works); otherwise one with a finished or
failed run is in progress; otherwise an available target is available, a
target whose last check failed has failed, and the rest wait.

`PUT /api/availability-watch/targets` replaces the pool;
`POST /api/availability-watch/targets` adds codes without deactivating
targets added by someone else; a code added again after removal starts over
with a new added time. `DELETE /api/availability-watch/targets/{id}` removes
one target and `POST /api/availability-watch/targets/remove` the listed ones.
`POST /api/availability-watch/targets/clean-up` removes, in one statement,
the listed targets that are in the library or whose Track or Fetch succeeded
and have no Track or Fetch queued or running, so a target that no longer
qualifies stays; nothing removes targets on its own. The view returns each target's title and cached cover (its own, or the
family original's), its known family editions with their titles and
languages, when it was added, its release date when known, whether it is in
the library, and the status of its Track and Fetch runs. The view also names
the enabled DLTree sources as `indexSources`, since the library source list
leaves them out.
