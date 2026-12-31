# Stack and Packages

The backend stack, the internal package map, and the layering rule between HTTP composition and domain code.

## Stack

- Go standard `net/http`.
- SQLite.
- Embedded SQL migration catalog and generated fresh-install baselines in
  `backend/migrations/` (see [Migrations](../../development/migrations.md)).
- Docker-first runtime.

## Main Packages

- `backend/internal/httpapi`: HTTP handlers and feature orchestration.
- `backend/internal/account`: user identity, password credentials, sessions,
  and role permission expansion.
- `backend/internal/accesspolicy`: the stored anonymous-access policy and its
  cached effective value.
- `backend/internal/library`: persisted work browsing: search parsing, list
  queries and projection, batch enrichment, and recommendation sessions. It
  also finds the canonical work behind a work code and decides from that work
  whether Demo may show an edition.
- `backend/internal/record`: the independent record root marker, folder and
  asset scanner, safe path resolution, artwork selection, streaming,
  per-user playback progress, and moving deleted files to the record trash.
  Record assets never enter the work or media-item identity model.
- `backend/internal/demorecord`: the sample Record library Demo generates
  with bounded `ffmpeg` runs, which never serves or replaces a folder holding
  anything it did not make.
- `backend/internal/storagepool`: storage pool layout below the data root and
  the marker that distinguishes an online pool from an empty mount point.
- `backend/internal/localfs`: local folder discovery.
- `backend/internal/download`: the bounded atomic download writer, cover
  publication, and raster image type detection.
- `backend/internal/dlsite`: DLsite client and parsing. Its product decoder
  accepts both array and numeric-keyed object forms of `language_editions`,
  and splits comma-separated provider language values when family sync matches
  an edition or its availability status.
- `backend/internal/circleseries`: the stored DLsite series of a circle and
  their works, including the ones a manual override assigns, and which series
  the last pull could not read.
- `backend/internal/kikoeru`: Kikoeru-compatible client, including the
  account and SQLite readers used by personal data import.
- `backend/internal/metasync`: metadata sync.
- `backend/internal/filesource`: reading stored file sources: a
  `file_source` row with its endpoint, the decoded and normalized
  `config_json` and allowed host patterns, and the API URL fallback a client
  uses. A stored setting that does not decode is reported on the record, never
  replaced with defaults; see [File Availability](../data-model/file-availability.md).
- `backend/internal/worksource`: what the database records about several
  works on file sources, read in one statement each: a source's recorded
  answer about a code, and the works' available files and presences.
- `backend/internal/remotemetadata`: remote source metadata ordering,
  bounded snapshot decoding, and reconciliation for the opt-in fallback.
- `backend/internal/metadatatags`: shared metadata tag concepts, projection,
  and selection, independent of provider snapshots and personal tags.
- `backend/internal/contentpolicy`: shared deterministic ASR/LLM content
  assessment and service receive maxima, plus the separate Demo admission policy.
- `backend/internal/llm`: bounded translation protocols, endpoint configuration
  and lyrics templates. HTTP composition
  binds these to work identity, review persistence, file scope and workflow jobs.
- `backend/internal/asr`: speech recognition service configuration, the
  OpenAI-compatible transcription protocol, timed segments rendered through
  `timedtext`, and quiet cut points between transcription chunks.
- `backend/internal/timedtext`: the reader of lyrics and subtitle text (LRC,
  WebVTT, SubRip, ASS and SSA) as timed lines or WebVTT, and the WebVTT
  writer; see [Timed Text](media-playback.md#timed-text).
- `backend/internal/kikotohelper`: the Kikoto Helper task endpoints shared by
  `asr` and `llm`: the info probe, the translation task path and the helper's
  error codes.
- `backend/internal/metadatatitles`: display-title selection from edition,
  declared remote, and manual titles without changing provider data.
- `backend/internal/outbound`: the shared outbound transport policy, forward
  proxy dialing, and proxy failover.
- `backend/internal/proxyconfig`: outbound proxy configuration validation and
  per-scope proxy resolution.
- `backend/internal/storage`: database opening, migrations, and retries of a
  busy database.
- `backend/internal/sqlutil`: shared `database/sql` helpers with no application imports.
- `backend/internal/panicguard`: panic recovery and restart for background
  goroutines, with no application imports.
- `backend/internal/textvalue`: shared string helpers with no application
  imports.
- `backend/internal/modellist`: validation of the enabled and default models,
  shared by `asr` and `llm`.
- `backend/internal/languageedition`: the key reader of the numeric-keyed
  `language_editions` object, shared by `dlsite` and `kikoeru`.
- `backend/internal/workflow`: workflow persistence helpers, every write that
  starts or settles a job, its nodes, and its run while the job holds its
  lease (`FinishJobTx`), lease-based settlement of orphaned jobs, and release
  of jobs interrupted by a service stop (recoverable jobs requeue from their
  checkpoint, others fail).
- `backend/internal/ranking`: tracked rankings: the lists and their orders,
  pull schedules and runs, recorded snapshots with their retention, and the
  comparison and timeline a page reads. HTTP composition adds the works a page
  shows and the client that asks a provider; see
  [Rankings](../workflows/rankings.md).
- `backend/internal/watchpool`: the targets of the shared Availability Watch
  pool as a check reads and settles them. HTTP composition asks the sources and
  runs the workflow; see [Availability Watch](../workflows/source-availability.md#availability-watch).
- `backend/internal/personal`: account-owned tag changes, favorite lists with
  their smart rules and membership, durable listening history, and
  transactional personal data transfer. One function,
  `refreshFavoriteFlagsTx`, writes the `favorite` flag derived from list
  membership.

## Code Organization

HTTP handlers own transport concerns: authentication context, request decoding,
response encoding, and status mapping. Reusable domain state transitions,
filesystem transactions, source adapters, and workflow persistence should move
behind focused packages or services as they become independently testable.

A set of tables that describes one domain has one package that reads and
writes it for the handlers. The tables of a domain that has its own package,
such as rankings and favorite lists, are out of reach for `internal/httpapi`,
which `make backend-sql-ratchet` enforces.

Avoid adding unrelated orchestration to already broad handler files. Extract by
cohesive behavior rather than moving a large file mechanically, and keep
dependencies directed from HTTP composition toward domain and storage code.
