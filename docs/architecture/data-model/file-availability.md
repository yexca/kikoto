# File Availability

File sources, locations and availability tables, plus the independent record library.

Important tables:

- `file_source`
- `file_source_endpoint`
- `file_source_credential`
- `work_source_presence`
- `work_folder_location`
- `media_item`
- `media_file_location`
- `media_lyrics_assignment`
- `media_item_display_name`
- `work_folder_display_name`
- `media_lyrics_ai_source`

A source's JSON settings, `file_source.config_json` and
`file_source_endpoint.allowed_host_patterns_json`, are decoded in one place,
`internal/filesource`. A source whose stored settings do not decode is not run
on defaults: no request, Fetch, check, or metadata lookup uses it, lists of
sources to use leave it out, and the scan depth minimum and Fetch folder
exclusions skip its save template. The source list in Settings shows it as
unavailable, with the settings that did decode, until an administrator saves
it again. A protected log names the source and the setting.

`file_source_credential` holds the sign-in of a source that signs in, an
OpenList source's username and password or a DLTree source's token in the
password column, apart from its settings: the source API returns the username
and whether a password is set, never the password. A source without a row
reads as a guest.

`dltree_entry` mirrors the codes one DLTree source lists, keyed by the source
and the normalized catalog code, with the display fields the server sent and
the optional ones it declared (`voice_actors_json`, `sale_date`,
`work_type`, `listed_revision`; see
[Work Index API](../backend/work-index-api.md#optional-fields)). Its title,
circle, and voice actors are also kept folded (`search_title`,
`search_circle`, and `search_voices`, whose names are joined and wrapped in
newlines so one name matches whole); the search index worker folds a row whose
folded columns are still empty. `added_at` is when a sync added the code to a
mirror that was complete before it, and stays empty for the codes a mirror was
built with (see [DLTree Discovery](../backend/dltree-discovery.md#new-listings)).
`dltree_sync_state` keeps each source's last complete revision, its last
success and attempt, the attempt's status, the mirror's entry count, and the
optional fields the server declared (`fields_json`). A mirror row is not
presence: it never creates a `work`, never writes `work_source_presence`,
and is deleted with its source.

`dltree_listed` holds each code an enabled DLTree source lists once, merged
from the mirror rows of the enabled sources that list it: each display column
the value of the first source, by priority and then id, that gives one, each
folded column from the source of its display column, and `added_at` the
earliest addition, or empty when any of the rows has none. A write to a mirror
merges the codes it changed again in its own transaction, one statement per
batch; triggers on `file_source` merge a DLTree source's codes when it is
turned on or off or given another priority, or before it is deleted.

An OpenList source's folder index lives in three tables, each keyed by the
source and deleted with it. `openlist_index_dir` holds one row per folder
below the root and above the folder depth, the root included: its parent and
depth, its listing status (`pending`, `listed`, or `failed` with an
`error_kind`), when it was last listed and last attempted, and how many
subfolders and work folders its last listing held. `openlist_index_work`
holds one row per work folder: its path, parent, catalog code, name,
modification time, the work id derived from the code, and `added_at` when
a run of the complete index added it with a code the index held in no folder
before, so a code in several folders has several rows. `openlist_index_state` holds the settings
the rows were listed under (`scope_key`, a fingerprint of the address,
username, and root, and `scan_depth`), the last complete listing and last
attempt, how the last run ended, whether the server honored a refresh, a
source change waiting for the index to be complete, and the run a shutdown
interrupted. The index is complete when its root and every folder row are
`listed`. Like a DLTree mirror, an index row is not presence: it never
creates a `work` and never writes `work_source_presence`.

`code_card` describes a catalog code for a card when no work does, such as a
work folder of an OpenList source. It is keyed by the normalized code alone
and holds the title, circle, release date, age rating, tags, voice actors,
rating, sales, and price DLsite gave, or `status = 'not_found'` for a code
DLsite lists no product for, `fetched_at` for the last answer, and
`cover_cached` when the card fill saved the product cover into the cover
cache. Its title, circle, tags, and voice actors are also kept folded the way
search folds text (`search_title`, `search_circle`, `search_tags`, and
`search_voices`), so a source tab matches them without folding each row; the
search index worker folds a card whose folded columns are still empty, in
batches of 500.

`tags_json` holds the tag names as DLsite answered them, and
`genre_ids_json` the DLsite genre id of each, in the same order, with 0 for a
tag without one. A card names its tags when it is shown: by the
[shared tag](metadata-tags.md#shared-metadata-tags) of the genre id in the
viewer's language priority, for a tag without an id by the shared tag that has
its name, and otherwise by the stored name. Cards only read shared tags and
the genre dictionary; they never add to them, so a genre no Library work has
taught keeps the stored name. A tag or text search also matches a card by any
name, in any language, of the shared tags it shows. A card whose
`genre_ids_json` is empty gets its ids from the learned genre names when the
search index worker folds it; a name nothing has taught by then keeps 0 and
follows its name. A card read from a voice actor's catalog has no
ids and is named by the localized names in the source's stored answer.

A card that waits to be folded is shown as any other, but a text search does
not match its title, circle, stored tag names, or voice actors. A `circle:`,
`va:`, or `tag:` clause matches it only by the folded columns it already has,
and a tag also by its shared tag's names.

Cards are filled one code at a time by one in-memory worker with two lanes, so DLsite sees one card request at a
time, each request with metadata sync's request delay: a code DLsite does not
list is asked of every candidate site in every language, and each of those
requests waits the delay too. The page lane holds the codes of the pages viewers open, at most 200,
the newest page first; its cards always cache their cover. The source lane
holds the card fills an administrator starts from an OpenList source's index
panel, for the whole index or one folder's subtree, a DLTree source's refresh,
recheck, and retry fills and the directed fill of
[DLTree Discovery](../backend/dltree-discovery.md#picks), and the automatic
fills described below, one source at a time in the order they started. A fill reads the indexed codes that have neither a
card nor a work with a metadata snapshot in batches, by code after a cursor,
so it is bounded by the index rather than by the page lane, and caches covers
only when the administrator chose so. A refresh reads instead the `found`
cards fetched before a chosen age, and a recheck the `not_found` cards
fetched before it started, both leaving out codes a described work covers.
Each writes DLsite's new answer over the card; a refreshed code DLsite no
longer lists keeps its found card and only moves `fetched_at`, and a failed
request leaves the card as it was. Before each code the worker takes the
page lane first. A failed page code waits ten minutes before a page queues it
again; a failed fill code is kept, per source, for a retry fill, which asks
again as a refresh where the failed request was one, until any fill of the
code succeeds. A rate limit, a refusal (401 or 403, which DLsite gives a
network it does not serve), or a request that gets no response, such as a
failed DNS lookup or a refused connection, ends the code's request at once,
without asking another candidate. Any of those, a timeout, or a retryable
server error (502, 503, or 504) is DLsite's failure rather than the code's,
and pauses both lanes instead of failing the code, for five minutes the first
time and twice as long after each refusal in a row, up to 40 minutes: the
page lane is dropped, while a fill waits and then asks for the same code
again. A refused code may be that code's alone, so a fill holds it aside and
asks the next code after the pause; once DLsite has answered a request since,
the held code is asked again, and refused again it fails on its own without
another pause. Once DLsite has refused for an hour in a row, every fill and every
automatic fill waiting stops with `provider_unavailable`, which names the
category and never the failure itself; any answer from DLsite, a code it
does not list included, ends the streak, and a fill started again first
waits out the pause. A fill that cannot
read its next codes stops with `set_changed` when the index no longer holds
its folder or the source's settings changed, or `read_failed` otherwise; a
stopped fill keeps `canceled`, and the reason lasts until the source's next
fill starts. Nothing about a fill is stored: a restart ends it, and a fill
started again reads only what is left.

An OpenList source with `config.autoFillCards`, which a source leaves off,
fills the codes of the work folders whose `added_at` is set, kept to those
with neither a card nor a described work. A run of an index that was complete
before it sets `added_at` on the work folders it adds whose code the index
held in no folder before; the runs that build an index set none: the first
listing, the one after a change of address, username, or root, and those
after a deeper folder depth, which clears the last complete listing when it
leaves folders to list, until the index is complete again. The save
that turns `autoFillCards` on clears every mark of the source, so the fill
reads only codes added after it was turned on. It never reads the rest of the
index, so turning it on fills nothing the index already holds, and it never
refreshes or rechecks a card. The automatic fill starts when such a run ends,
other than by a shutdown, whatever started the run and whether or not it
added a code, and once for each enabled source after the server starts
unless a run resumes, which starts it when it ends. While another fill of the source runs, the codes join a
running automatic fill or wait for the other fill to end, so none is refused
or dropped. An automatic fill runs, pauses, and stops like any fill, caches
covers only with `config.autoFillCovers`, and keeps, before each batch of
100, only the codes the index still holds that are still uncovered. A
restart forgets the running fill, and the marks bring back what it left.
Stopping it leaves the setting on, so the next run's codes start
another. Turning `autoFillCards` off stops it with `auto_off` and drops one
waiting for another fill, and a save that drops the index stops the source's
fill at once with `set_changed`. A DLTree source with `config.autoFillCards`
fills the codes each sync marked new the same way, without marks of its own
to resume from (see
[DLTree Discovery](../backend/dltree-discovery.md#source-cards)).

A source's card progress is counted from the tables: its distinct indexed
codes, those a described work covers, those with a `found` or `not_found`
card and no described work, the rest, and for each refresh age (30, 90, 180,
and 365 days) the `found` cards older than it as `foundOlderThan`. The counts
are kept in memory per source, folder, and index state for up to 30 seconds.
While no source's card fill runs, a stored card drops them at once; while
one runs, they are kept for the 30 seconds whatever it stores, and so is the
count of what it still asks for until it reads its next batch, so they are
exact again once the last fill ends. The cleanup task drops them at once.
The index state, the source list, and a source tab's index summary carry
them as `cards`, with
the running fill's kind (`fill`, `refresh`, `recheck`, or `retry`), whether
it is the automatic fill (`auto`), folder,
current code, codes asked and codes left, the seconds a pause still holds,
the source's failed codes, the last fill's stop reason, and an estimate from
the recent fill times; a folder of the index panel carries the counts of its
subtree. A stop reason names only its category, never the upstream error. A page reports its pending and
failed cards and the seconds a pause still holds as `cardMetadata`, a
duration rather than a time so a viewer whose clock differs from the
server's still waits it out, and its `retryCards` request lifts the
ten-minute wait but never the pause. The page reads itself again every few
seconds while cards arrive, less often while none do, and offers a retry once
none has arrived for two minutes. A card is not a metadata snapshot: it never
creates a `work`, metadata sync ignores it, and its tags and voice actors
never reach the tag or people tables, recommendations, or library search.
Only the source tab that lists the code matches and orders by it, as
[Source Availability](../workflows/source-availability.md) describes. The
`code_cards` database cleanup task deletes every card and the cached covers
of codes no work has.

Presence can describe that a source knows about a work. Concrete playback,
download, local, and cache paths belong in media file locations.

`work_folder_location` binds a work to one concrete folder root on a file
source, unique per source and root path, separately from the aggregated
presence row, so cleanup and the directory UI address a stable folder identity.
`role` is `external` for a scanned folder or `managed_fetch` for a folder a
Fetch published; `state` is `active`, `missing`, or a review-driven cleanup
state (`pending_cleanup`, `ignored`). A scan marks only folders it could
observe as missing, together with the available file locations below such a
folder that lie in no folder it found.

A work may have several active folders: a scan that finds one work code in
several folders records each of them for that work. The local presence names
one of them, the folder flagged `is_primary`, and keeps naming it while that
folder exists, so repeated scans do not move the work between its folders.
Every active folder's files are indexed as media of the work, and each file
belongs to the folder its path lies in. Several folders are a state the work
detail offers to tidy up, not an error.

A media read (the work detail with media and `GET /api/works/{id}/media`)
gives each local location the `folderId` of the work folder that holds it and
its `relativePath` below that folder's root. The folder is the deepest of the
media work's recorded folders, in any state, on the location's file source
whose root contains the path, compared after the same normalization and with
the same case sensitivity as scans and cleanup, so a folder need not be named
after the work code and two roots that differ only in case are two folders. A
location no recorded folder holds carries neither field. The work detail
groups, lists, and names folder files by these fields; every folder edit,
deletion, and cleanup still checks its paths on the server.

A local path of a work has one location, on one media item. A scanned file's
item is the one its path is already recorded on, such as the remote item a
Fetch published the file under; that item leaves any remote folder and takes
the file's `local:<code>:<work-relative path>` fingerprint unless another item
holds it. Only a path with no record goes to the item with that fingerprint,
which the file's copies in the work's other folders share, or to a new one. A
Fetch registers a target path on the item that holds it in the same way. A
remote sync likewise refreshes a source path's remote location on the item
that holds it, and leaves an item a scan has made local as the scan recorded
it; only a path no item holds goes to the item with the
`remote:<source>:<code>:<path>` fingerprint.

A work folder is the outermost folder within the scan depth whose name carries
a work code. A folder inside it whose name carries a code, such as a bonus or
disc folder named after its own product, is part of that work folder, and its
files are files of the outer work. A code in a folder name is a word of its
own: a letter or digit right before it, or a digit right after it, makes it
part of a longer word or number, so `XRJ00000001` carries no code. A folder named `Lyrics - <language> - <code> - <date>-<time>`, the
name a remote lyrics download gives a folder after the edition it read, names
no work: it stays part of the work folder that holds it.

## Independent Record Library

The record library is a separate local-file model for home videos, audio files,
and images.
`record_root` stores the configured root and, in `marker_id`, the identity its
`.kikoto-record` marker carries;
`record_folder` stores the normalized directory tree with each folder's chosen
poster and backdrop; `record_asset` stores one row per regular file and its
discovery/probe state; both keep the natural-order `sort_key` of the name,
computed for the collation `record_root.derived_version` names; `record_asset_progress`
stores per-user playback position; `record_asset_state` stores per-user
favorite, watched, and note state; and `record_folder_state` stores per-user
favorite folders. Every column that references a
`record_asset` row is indexed, so deleting files, as forgetting a catalog or
trashing a folder does, checks each reference through an index. These tables
do not reference `work`,
`media_item`, or `primary_code`. See [Record library](../record-library.md) for
scan and serving rules.
