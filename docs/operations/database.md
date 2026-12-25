# Database

Kikoto uses SQLite.

## Migration Model

The schema lives under `backend/migrations/` and is embedded in the executable,
so production containers do not need a migrations directory. An empty database
starts from the highest released baseline; an existing database applies only
the next numbered migrations, so user data and backfills are preserved.
Startup refuses a changed migration checksum, a future schema, or application
tables without migration history, and a failed migration leaves a dirty marker
that is retryable once the cause is repaired.
[Migrations](../development/migrations.md) defines the chain, the baselines,
the `schema_state` row, and the release rules.

## Runtime Location

A direct backend run uses `KIKOTO_DB_PATH`; see
[Configuration](configuration.md) for its default. In Docker, the database is
mounted at:

```text
/config/kikoto.db
```

## Concurrency

A file-backed database opens two connection pools:

- **Writer**: one connection. Statements run with `Exec`, write transactions,
  and leased connections use it. SQLite admits one writer at a time, so other
  writes wait for this connection in the server, where a request deadline or
  cancellation ends the wait, instead of each holding a pooled connection
  while SQLite waits for the write lock. The waiting writes take the
  connection by priority: an API request's writes first, then other server
  writes, then the writes of workflow jobs, and within one priority the
  longest waiting first. A write that has waited two seconds goes ahead of
  every priority, so a steady stream of requests never stops a job.
- **Readers**: `KIKOTO_DB_READ_CONNECTIONS` connections, 8 by default.
  Queries and read-only transactions use them. They are query-only, so a
  write sent to a reader fails instead of waiting for the write lock; a write
  that returns rows outside a transaction uses the writer explicitly. Because
  of WAL, readers keep reading the last committed state while a write is in
  progress or queued.
- **Commit watch**: one further query-only connection, open only while a
  client holds the server event stream. It reads SQLite's `data_version` once
  a second, which changes when another connection commits. After commits the
  server reads one stamp of what the header bell is decided from, at most
  every 2 seconds for all streams together, and a stream reads its bell only
  when the stamp changed, or once a minute while other commits keep coming;
  a running job's heartbeats and progress leave the stamp as it was. The
  connection is never taken from the reader pool.

The writer uses an immediate lock for explicit write transactions. A writer
therefore waits before establishing a read snapshot, avoiding failed
snapshot-to-write upgrades under concurrent workflow, heartbeat, and request
traffic.

Keep network requests and other slow I/O outside database transactions. Read
endpoints should not reconcile metadata on every request; required indexing or
sync writes belong at an explicit ingestion boundary. Busy timeouts are a
fallback, not a substitute for short and intentional write transactions. The
timeout is generous because a short commit can still stall for several seconds
when the host's storage is saturated, for example while Fetch stages large
files through Docker Desktop bind mounts; a waiting writer should outlast that
stall rather than fail its workflow.

## Connection Settings

Every writer and reader connection applies:

| Pragma | Value | Purpose |
| --- | --- | --- |
| `foreign_keys` | `1` | Enforce declared references. |
| `journal_mode` | `WAL` | Let readers continue while one writer commits. |
| `busy_timeout` | `30000` ms | Wait for a competing writer, including a commit stalled by slow storage. |
| `synchronous` | `NORMAL` | Sync at WAL checkpoints rather than every commit. |
| `cache_size` | `-16000` (about 16 MiB) | Page cache per connection, about 144 MiB in total with the default eight readers and one writer. |
| `mmap_size` | 256 MiB | Memory-mapped reads per connection; address space, not resident memory. |

With WAL, `synchronous=NORMAL` keeps the database consistent after an
application or operating-system crash. A power loss can roll back only the most
recently committed transactions. Reader connections are also query-only. An
in-memory database uses one connection for reads and writes and the same
settings where they apply.

## Maintenance

Cleanup -> Database lists the record types that the database cleanup can
remove. Manual cleanup runs after confirmation and writes a `database.cleanup`
audit entry.

Three of those tasks also run automatically: expired sessions, old workflow
runs, and old ranking history. The workflow coordinator runs them two minutes
after startup and then every 10 days, with the same retention rules as the
manual task. An old run is
kept while a Fetch record, review candidate, metadata issue, or cleanup
provenance still refers to it, and the latest run of each workflow is always
kept. Automatic cleanup writes its results to the server log instead of the
audit log. Sessions are also rejected and removed when an expired one is
presented.

**Compact database** queues a `database_optimize` workflow run and returns
`202 Accepted` with its run ID. Only one optimization can be queued or running;
a repeated request returns the active run. The workflow executor then runs
`VACUUM`, a query planner statistics refresh, and a truncating WAL checkpoint. The run appears in
Workflows. On completion, the run summary and a `database.optimize` audit entry
record the database size before and after compaction.

Query planner statistics are also refreshed without compaction: at startup,
every 24 hours, and after committed scans, metadata sync, media indexing,
remote tracking, and Fetch publication. Change notifications merge into one
background worker: the first burst settles for one second and later passes
wait at least 30 seconds. Each automatic pass has a five-second context budget
and yields to a busy writer after at most 100 ms of SQLite lock waiting;
failed passes retry through the same cooldown. Shutdown cancels pending work.
A refresh
runs `PRAGMA optimize=0x10002` with `analysis_limit=400`, which analyzes only
tables whose statistics are missing or whose size changed substantially, so it
is short on an unchanged library. Without statistics SQLite can pick a full
table scan over an index.

`VACUUM` still holds the write lock while it rewrites the file. Other writes
wait for the busy timeout and may fail during a long compaction, so run it
when the instance is quiet. It builds the compacted copy among the
[temporary files](configuration.md#temporary-files) on the cache volume before
rewriting the database. The job is not resumed after a restart: an
interrupted optimization fails and can be started again.

## Backups

Kikoto writes verified database backups to `KIKOTO_DB_BACKUP_DIR`, which
defaults to a `backups` directory beside the database (`/config/backups` in
Docker). Backups stay on the durable configuration volume, never in the
disposable cache or the media library. Each backup is written with
`VACUUM INTO` from one consistent snapshot, checked with `PRAGMA quick_check`,
restricted to its owner, and only then renamed to its final name, so a listed
backup is always complete.

| Kind | When | Kept |
| --- | --- | --- |
| `pre-migration` | At startup, before the first pending numbered migration of an existing database | 3 |
| `scheduled` | By the workflow coordinator when the newest routine backup is older than 24 hours, checked hourly | 7 |
| `manual` | **Back up now** in Cleanup -> Database (`POST /api/maintenance/database/backups`), or **Retry** on a failed backup run of either kind | 5 |

A fresh install and an up-to-date database start without a pre-migration
backup. Because numbered migrations cannot be reverted, startup stops without
changing the schema when the pre-migration backup fails; free space on the
configuration volume and start again. A direct backend run can instead point
`KIKOTO_DB_BACKUP_DIR` at a writable directory; the Compose stacks always use
`/config/backups`. Routine
backups run as `database_backup` workflow runs and appear in Workflows; a
manual backup also writes a `database.backup` audit entry. A backup of either
kind that succeeds clears the earlier failures from Needs attention. Only one backup can
be queued or running. Cleanup lists backup names, kinds, sizes, and times
without revealing the backup directory. An in-memory or URI-configured
database has no default backup directory and is backed up only when
`KIKOTO_DB_BACKUP_DIR` is set.

Backups contain password hashes and session digests; protect them like the
database.
They share the database's disk, so copy them to another disk or host to
survive a drive failure.

To restore, stop Kikoto, move `kikoto.db`, `kikoto.db-wal`, and
`kikoto.db-shm` aside, copy the chosen backup to `kikoto.db`, and start the
application image whose schema matches it. A pre-migration backup's file name
records the schema versions of the upgrade (`v047-to-v059`, for example); it
matches the release that ran the first schema, which
[Migrations](../development/migrations.md) maps to releases. Back up the cache and data directories separately if they are
important for your deployment.

Restoring only the database does not roll back Fetch staging, backup, or trash
directories in the media storage. A storage-mode change stops when those
directories have no corresponding Fetch record in the restored database. Stop
the service and review the unmatched data before retrying; preserve any files
for recovery rather than deleting transaction directories blindly.

If startup reports a dirty or checksum-mismatch state, do not delete
`schema_migration` or `schema_state` to force progress: restore the backup or
use the compatible binary, then inspect the protected logs and retry the
recorded migration.

## Related Docs

- [Data model](../architecture/data-model.md)
- [Migrations](../development/migrations.md)
- [Configuration](configuration.md)
