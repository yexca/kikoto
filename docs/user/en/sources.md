# Sources
[English](../en/sources.md) · [简体中文](../zh-Hans/sources.md) · [繁體中文](../zh-Hant/sources.md) · [日本語](../ja/sources.md) · [한국어](../ko/sources.md)

Sources describe where files come from.

## Source Types

- Local folder source.
- Kikoeru-compatible remote source.
- OpenList remote source.
- DLTree index source.
- Legacy Number178-compatible remote source for migrated existing records only.

A Kikoeru-compatible source has a work catalog: it lists works with covers,
tags, circles, and voice actors, ranks popular works, and can provide work
metadata. An OpenList source has no catalog; it only knows the work folders
it holds, so circle and voice actor checks, rankings, and recommendation
scores use only Kikoeru-compatible sources. A DLTree source has neither
files nor a catalog: it only says which works its server lists.

## OpenList Sources

An OpenList source reads an OpenList server through its API. **Add source**
offers it as a source type with these settings:

- **Server address**, the address the OpenList site is served at.
- **Root folder**, the server folder that holds the works, such as
  `/Media/ASMR`. Nothing outside it is listed, so a server whose root holds
  other categories needs no change.
- **Folder levels**, how many levels below the root are searched for work
  folders, 3 by default and at most 8. A work folder is found by the same
  rule as the local scan: the outermost folder whose name carries a catalog
  code as a word of its own. Kikoto does not look inside a work folder for
  other works.
- **Username** and **Password**, optional; without them Kikoto reads the
  server as a guest. The password is stored on the server and never shown
  again: leaving the field empty keeps it, and changing the username or
  address clears it.

The source tab lists the work folders in the source's index. A
card shows what Kikoto already knows about its code: the Library's metadata
for a work in the Library, otherwise a voice actor's or circle's catalog.
For the codes on the page shown that nothing describes, Kikoto asks DLsite
for the title, circle, cover, and tags one code at a time in the background,
with the request delay of a metadata sync, and the page fills in as they
arrive. A line above the cards counts the details still on their way. When
some cannot be loaded, **Try again** asks for them again; while DLsite limits
requests, the line names the time the page asks again by itself. Browsing
requests only the pages you open; an administrator can fill the rest from the
index panel, as [Work Cards](#work-cards) describes. A code DLsite does not
list keeps its folder name and is not requested again.

Search matches a work's code and folder name, and what its card shows: the
title, circle, tags, and voice actors. **Tag**, **circle**, and **voice
actor** filters and rating and sales minimums match only works that have a
card; excluding a tag, circle, or voice actor keeps the works without one.
Besides code and recently
changed, the tab sorts by release date, rating, or sales, with works whose
card lacks the value last. These details serve only this tab: they never
become a work's metadata and never reach the Library's tags, people, search,
or recommendations. [Remote card metadata](settings.md#database) removes
them. Browsing does
not add works to the Library; tracking, caching, and Fetch do, as for any
remote source. A work's page lists the source among its source tabs, with
the work folder's files to play, Track, cache, or Fetch.

### OpenList Index

Kikoto keeps an index of the folders below the root. Each folder in it is
listed, not listed yet, or failed on its own: a folder that cannot be listed
keeps the reason, such as **Sign-in refused**, **Timed out**, **Limited by
the server**, or **Too many entries**, and the other folders are not
affected. The index does not expire; it changes only when a run lists
folders. Browsing, work detail, and work checks read the index and never wait
for the OpenList server.

When a source is added or switched on, or its address, root folder, or
username changes, Kikoto lists only the root folder; listing the rest is up
to you. Changing only the password keeps the index. Changing **Folder
levels** keeps the folders still in range: more levels list the deepest
folders again to find what lies below them, and fewer levels drop the folders
beyond the new depth. Switching a source off stops its run and keeps the
index; deleting it deletes the index.

The source's card in System -> Library shows how many works the index holds
and whether every folder is listed, with **Index all** (**Continue** once a
run got past the root) or **Stop** while a run is active. **Open index** on
the card opens the index panel:

- On top, the index state, the run in progress with how many folders it has
  listed, has left, and failed, and why the last run stopped, with
  **Continue**, **Stop**, and **Rebuild**, which lists every folder again.
- The folders open level by level from the root. Each row shows its state,
  the works in it and below it, and how many folders below it are not listed
  or failed. **Problems only** keeps the branches with something left to list
  or fix.
- Selecting a folder shows when it was listed or why it failed, its work
  folders, and **Refresh this folder**, **Refresh this folder and below**,
  and **Index this folder and below**. When the OpenList server answers a
  refresh from its own cache, the panel says so beside these actions.

A source runs one index run at a time, in the background and outside
Workflows, and waits between requests as set under
[Download Pacing](#download-pacing). A refresh replaces a folder's
entries in place, so the index stays readable while it runs; works a folder
no longer holds leave the index once the folder lists again. **Refresh this
folder and below** and **Rebuild** mark the folders they cover as not listed
until they list each again, so the index stays incomplete while they run or
after they stop early. A folder that held works or folders but lists as
empty, and a root that lists as empty, fail and keep their works, because an
OpenList server lists a disk that is not mounted that way; when such a folder
really is empty, **Refresh this folder** on it lists it as empty. A run stops
early when sign-in is refused, the server limits requests, or listings keep
failing, and the folders left keep their state for **Continue**. A run
interrupted by a server restart resumes after startup; a run that stopped
early or that you stopped does not.

Until every folder is listed the index is incomplete, and a work missing from
it is not missing from the source. Above its works, the source tab says the
index is incomplete, not indexed yet, or being indexed, with **Open index**
for an account that manages sources; a source whose root was never listed
shows as empty, not as unavailable. A work check finds a work available when
the index holds it or another edition of it; any other work stays undecided
until the index is complete, and the source's check line in System -> Library
counts it as unknown.

Listing paths are relative to the folder the OpenList account is limited to;
download links use the full server path, so an account limited to one folder
works as well as one that sees the whole server.

### Work Cards

Once a source is indexed, its work cards can be filled for the whole index
instead of page by page. Under the index line, the source's card in
System -> Library and the top of the index panel show **Work cards**: how
many of the indexed works a card covers, how many DLsite does not list, and
how many failed, with **Fill N remaining** while works without a card are
left and **Retry N failed** while any failed, or **Stop** while a fill runs.
A work counts as covered
when the Library has its metadata or DLsite described it. Selecting a folder
in the panel shows the cards of that folder and the folders below it, with
**Fill this folder**. The source tab shows the share as a small **Cards**
badge above the works, which opens the index panel for an account that
manages sources.

Before a fill starts, Kikoto says how many works it asks DLsite about, the
most requests that takes, and about how long, and offers **Also cache
covers**, which saves each cover into the cover cache at the cost of one more
request per work.

A fill runs when you start it, or on its own for a source whose settings turn
on **Fill cards of new works automatically**, which is off until you turn it
on. Once the index has been listed completely, each time it finishes a run,
Kikoto then fills the cards of the works that run found new, caching their
covers too with **Also cache their covers**. The works the index already
holds stay for **Fill N remaining**, also when you turn the setting on, and
so do the works a new index finds while it is first built, or rebuilt after
the address, username, or root changes, and the works more **Folder levels**
reach until the index has been listed completely again: those were on the
server all along. While it runs, **Work cards** reads
**Filling cards of new works**; **Stop** ends it until the index's next run.
Works found while another fill runs wait for it instead of being dropped, and
a restart only interrupts it: once the server is back, Kikoto fills the new
works it left.

A fill asks DLsite one work at a time with the request delay of a metadata
sync. Pages someone is browsing go first, so a fill never slows browsing
down. While it runs, a progress bar shows how much of the source is done
with an estimate of the time left. While DLsite limits requests, refuses the
server's network, or cannot be reached at all, the fill pauses instead of
counting every work as failed, names the time it continues, and then
continues by itself without losing its place. The pause lasts five minutes at
first and doubles each time DLsite refuses again, up to 40 minutes; when
DLsite keeps refusing or stays out of reach for an hour, the fill stops. A
work DLsite does not list is recorded as not found and does not pause the
fill, and a work DLsite refuses while it answers the others only fails that
work. One source fills at a time;
a second source's fill waits for the first. A fill and its failures last
until the server restarts; starting a fill again then asks only for the
works still without a card. When a fill stops on its own, **Work cards** says
why: the folder it read changed, the index could not be read, automatic
filling was turned off, or DLsite kept refusing requests for an hour.

Cards keep what DLsite said when they were filled. **Refresh older cards**
asks DLsite again about the cards older than an age you choose, from 30 days
to a year, and **Recheck N not found** asks again about the works DLsite did
not list. Both confirm first with the same request count and time estimate,
and run, pause, and stop like a fill. Each card stays as it is until a new
answer replaces it, and a failed request never removes one.

Files are downloaded through the server's download links. When OpenList
redirects a download to the storage it reads from, that storage host follows
the source's outbound host rules, so a source restricted to its configured
origins needs the storage hosts listed under **Network and storage**.

## DLTree Sources

A DLTree source reads a DLTree index server, which keeps a list of work
codes. It tells you which works the server lists; it has no files to play,
Track, cache, or Fetch, so its works never appear in a source tab, a Track or
Fetch source picker, or the Library because of it.
[Availability Watch](discover.md#watch) reports a watched work it lists as
available. **Add source** offers it as a source type with these settings:

- **DLTree address**, the address the index server answers at. An address
  pasted with the API path `/work-index/v1` is saved without it.
- **Access token**, optional; the server decides whether it needs one. The
  token is stored on the server and never shown again: leaving the field
  empty keeps it, and changing the address clears it.
- **Sync automatically**, off by default, and **Sync every**, 24 hours by
  default and at most 168, shown while it is on.
- **Fill cards of new works automatically**, off by default, with **Also
  cache their covers**; see [DLTree work cards](#dltree-work-cards).

Kikoto keeps a copy of each source's list and reads only that copy for cards
and work pages, so browsing never waits on the index server. A new source
lists nothing until its copy is synced: **Sync now** on the source's card in
Settings syncs it at any time. With **Sync automatically** on, Kikoto also
syncs the copy once when the source is saved, and again once the interval has
passed since the last attempt. Saving such a source syncs it only when it is
switched on, its automatic sync is turned on, or its address or token
changes. Changing the address discards the copy, with or without automatic
sync, because it describes the old server. A sync reads only the changes
since the previous one when the server can answer them, and the whole list
otherwise; cards keep showing the previous copy while it is written. A sync
that fails or takes longer than 30 minutes keeps the last complete copy and
marks the source unavailable; the card shows how many works the copy lists,
when it was last synced, and why the last attempt failed. Entries whose code
is not a catalog code are skipped.

Work cards show **Listed in** with the source's name for a work an enabled
DLTree source lists. On a work's page, one line in Source info names the
sources that list it, and a work no source lists has no line. Select the line
to see each enabled DLTree source as **Listed** or **Not listed**, with the
listed title, circle, size, and when the list was synced. For a work without
any file source, the Directory says that no source is linked and names them
too. **Check now** behind the line, and **Check sources** in the Directory of a
work in the library, ask each source about that one work and keep the answer.
Reading listings needs Library access; both checks need the remote Track
permission; adding, editing, and syncing a source need source management.
[Listed](discover.md#listed) in Discover browses the listed works.

### DLTree Work Cards

A listed work that is not in the library shows what its work card holds: what
DLsite said about it, as for an [OpenList source](#work-cards). Kikoto fills
the cards of listed works as they are browsed, of new listings when
**Fill cards of new works automatically** is on, and of works you may like
when an account that manages sources starts that fill from
[Maybe like](discover.md#maybe-like). There is no fill for the whole list,
which can hold tens of thousands of works.

With the automatic fill on, each sync that adds works to a list the source
has synced completely before fills the cards of the works it added, caching
their covers too with **Also cache their covers**. Turning it off, or
changing the address, stops that fill.

Once the source lists works, its card in Settings shows **Work
cards** under the sync line: how many of the listed works a card covers, how
many DLsite does not list, and how many failed, with a progress bar while a
fill runs and **Stop**. **Retry N failed**, **Refresh older cards**, and
**Recheck N not found** work as for an OpenList source, with the same
confirmation of requests and time.

## Current Behavior

- Local scan detects supported work-code folders under the configured data root.
- Remote source tabs browse configured sources without importing every result.
- Work detail uses backend aggregate availability checks.
- Remote sync imports metadata and source file trees into the unified database.
- Remote cache materializes selected remote files under the cache root.
- Remote fetch promotes selected remote files into the local data tree. The
  default layout is `/data/<source_code>/<code_prefix>_<code_group>/<work_code>`;
  the `<source_name>` template token is accepted as an alias for the stable
  source code.
- A compatible source using a source-separated save template claims its Fetch
  root with a machine marker and a multilingual `README.md`. Its file changes
  do not trigger the local folder watcher because Fetch registers publication
  directly. A pre-existing non-empty root without a matching marker is shown as
  a blocking Fetch review conflict and is never adopted automatically.
- A root without a marker is recognized from an
  active `managed_fetch` folder location for the same origin source or a
  succeeded `remote_work_fetch` run whose succeeded plan records the same
  source and target root. Kikoto verifies the complete root against those exact
  historical targets and their ancestors, without traversing a proven work
  subtree. A regular root-level `README.md` is allowed, but unexplained entries,
  links, reparse points, and stale records with no target present keep the root
  in blocking review. Recognition is read-only; the next Fetch writes the
  marker and adds the multilingual README only when one is not already present.
- Cache and local deletion target concrete file locations, not the unified work.
  Mixed selections are submitted as one recoverable workflow; local deletion
  preserves work progress and listening marks.
- Remote source list and detail pages are source-scoped views; they do not
  replace the unified local work detail model.
- Compatible remote work responses map the source's current `price`. The value
  is not persisted as price history or treated as an authoritative regular
  price.
- Demo mode never contacts a remote server. It has one simulated source of
  each remote type: Remote Kikoeru, Remote OpenList, and DLTree Index. Each
  holds its own random selection of the admitted local works, answered in
  process, and the Library shows a notice above each browsable source saying
  so. See [Demo Stack](../../operations/docker.md#demo-stack).
- `kikoeru_compatible_number178` keeps its adapter for existing sources and is
  rejected by new source and configuration-seed inputs. A stored
  `kikoeru_compilable_number178` type is converted to
  `kikoeru_compatible_number178`.

## Permissions

Browsing a remote source, searching, sorting, recommendations, work detail,
the file tree, text previews, covers, and playback through this server are open
to every account that can read the Library. Tracking, forking, untracking,
and checking a work's sources now need `remote:track`; caching needs
`remote:fetch`, plus `remote:track` for a work that is not in the Library yet; Fetch also refreshes DLsite family metadata and requires both
`remote:fetch` and `metadata:sync`. [Users](settings.md#users) lists which
role holds each. With **Hide addresses from accounts that do not manage
sources** in [Library](settings.md#library), an administrator can hide every
source address from those accounts.

## Availability Checks

Startup and source-change batch checks first verify relevant source health. The
probe prefers `/api/health` and falls back to a one-item list request for
compatible sources that do not expose a health endpoint. An OpenList source's
probe signs in when it has a username and lists the first entry of its root
folder.

Administrators can run the same bounded probe manually from System -> Library with
`POST /api/file-sources/{id}/health-check`. The response reports health, check
time, and duration without returning the configured upstream address or raw
upstream error.

If a source is unreachable, Kikoto marks that source unavailable for the batch
and skips per-work checks. It does not mark every candidate work as missing.

## Download Pacing

Remote downloads wait for configured delay and retry temporary errors with
backoff. System -> Cache & Fetch also configures a bounded per-file media download size;
the default is 100 GB and the accepted range is 1–2048 GB. The limit applies to
Fetch and playback-cache materialization even when the source does not declare
a response size. Remote and DLsite covers use a separate fixed 20 MiB limit.
DLsite metadata sync also uses configured base delay and backoff for provider
product and cover requests.

When a source answers with a rate-limit or temporary-unavailable response,
Kikoto pauses requests to that source for the time it asks for, but never
longer than the **Maximum backoff** in System -> Cache & Fetch. Queued jobs for that source wait
for the pause to end without using up their retries, and jobs for other sources
continue.

Fetch planning uses complete persisted metadata and cached source availability.
When the requested code has no DLsite snapshot or edition relationship,
preparation performs a bounded targeted family sync before building the review;
this is why Fetch requires `metadata:sync`. A queued Fetch reuses the remote tree accepted during
submission instead of immediately requesting the same tree again. After Local
registration succeeds, cache objects promoted by that Fetch are removed;
unselected cache objects remain available.

## Related Docs

- [Work detail](work-detail.md)
- [Settings](settings.md)
- [Source presence](../../architecture/source-presence.md)
- [Reliability](../../operations/reliability.md)
