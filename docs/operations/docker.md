# Docker

Kikoto is designed to run locally with Docker Compose.

## Default Stack

The production Compose file uses the published Docker Hub image and does not
require the source tree or a local image build:

No `.env` file or password is required to start:

```sh
docker compose up -d
```

On first start, open the web app and create the administrator with the
one-time setup token from `docker compose logs kikoto` or
`config/setup-token`. See
[Administrator setup and recovery](security.md#administrator-setup-and-recovery),
which also covers resetting a forgotten password and defining the root account
in `.env` with `KIKOTO_ROOT_ACCOUNT_MODE=environment` instead.

The production service uses `restart: unless-stopped`, so Docker restarts it
after process failures and host or daemon restarts unless it was explicitly
stopped. These automatic restarts and `docker compose restart` reuse the current
container image. The stack leaves `pull_policy` unset, so `docker compose up -d`
uses Compose's default `missing` policy: it pulls images absent from the local
cache, and the `latest` tag is always pulled.
To upgrade a fixed version, change `KIKOTO_IMAGE` to the new tag or digest,
then run `docker compose up -d`.

It defaults to `yexca/kikoto:latest`, which is updated by the public release
workflow. The install and upgrade command above therefore selects the
latest public release. Release images are built for `linux/amd64` and
`linux/arm64` hosts, including ARM NAS devices and 64-bit Raspberry Pi OS, and
Docker pulls the one that matches the host. Override `KIKOTO_IMAGE` with a reviewed version or digest
when reproducible deployment is required:

```sh
KIKOTO_IMAGE=yexca/kikoto:X.Y.Z docker compose up -d
KIKOTO_IMAGE=yexca/kikoto@sha256:d51500d0155694908e392e6f936c24610eac23e16072bcef7b03c229d89953ca docker compose up -d
```

The container serves the web app and API together on port `7659`, and the
default Compose mapping publishes it as host port `7655` on every host
interface. For a
host-only instance, change it to `127.0.0.1:7655:7659`. Otherwise protect the
port with a host firewall, trusted VPN, or reverse proxy. Production requires
sign-in by default; enabling anonymous access under System -> Users intentionally
exposes Library and media reads to every client that can reach the port.

Default mounts:

- `./config:/config`
- `./cache:/cache`
- `./data:/data`
- `./record:/record`

## Container Isolation

The production image runs as the container root user. Production and Demo
Compose drop all Linux capabilities, enable `no-new-privileges`, and use a
read-only root filesystem with a bounded writable `/tmp`.

Production Compose adds back `DAC_OVERRIDE` alone. Without it the container's
root user follows ordinary permission bits, so on a Linux host a mounted folder
that belongs to another user, such as an existing media library, is read-only
or unreadable, and deleting, Fetch, and scans of it fail with a permission
error. Demo adds no capability: give the root user (uid 0) write access to its
config and cache folders and read access to its data folder.

`/config`, `/cache`, and the production `/data` and `/record` mounts remain writable; durable
Fetch transaction directories stay on the target storage filesystem, and large
[temporary files](configuration.md#temporary-files) go to `/cache` rather than
`/tmp`. Demo keeps its data mount read-only. Limit host access to the
dedicated runtime mounts described above.

## Configure with `.env`

Copy [`.env.example`](../../.env.example) to `.env` beside `docker-compose.yml`,
or create one with only the settings you need. Run Compose from that directory.
Every variable in the production service's `environment` section supports
substitution from `.env`; an exported shell variable takes precedence. Unset or
empty values use the Compose defaults.

For example:

```dotenv
KIKOTO_LOCAL_SCAN_DEPTH=5
KIKOTO_DB_PATH=/config/library.db
```

The [configuration reference](configuration.md#environment-variables) describes
runtime settings. The production stack uses these deployment defaults:

| Variable | Production Compose default |
| --- | --- |
| `KIKOTO_IMAGE` | `yexca/kikoto:latest` |
| `KIKOTO_HTTP_ADDR` | `0.0.0.0:7659` |
| `KIKOTO_DB_PATH` | `/config/kikoto.db` |
| `KIKOTO_DATA_ROOT` | `/data` |
| `KIKOTO_RECORD_ROOT` | `/record` |
| `KIKOTO_CACHE_ROOT` | `/cache` |
| `KIKOTO_STATIC_DIR` | `/app/static` |

Path variables refer to paths **inside the container** and do not change host
bind mounts. Keep the database and its backups under `/config`, durable audio
media and Fetch staging/backup/trash under `/data`, the independent record
library under `/record`, and disposable cache under `/cache`. The record root
is not a storage pool and must carry its `.kikoto-record` marker before scans
can index it. In storage pool mode, mount each disk or cloud drive at its own
first-level folder such as `/data/disk1`; Fetch then keeps its staging, backup,
and trash inside that pool, so a pool must be one filesystem that supports
renames. See [Storage pools](../user/en/getting-started.md#storage-pools). Keep
`KIKOTO_STATIC_DIR=/app/static` to use the bundled frontend; a custom directory
must contain its replacement assets. If you change a container mount path or
the HTTP listen port, update `volumes` or `ports` in Compose to match. Changing a
path does not move existing data.

After editing `.env`, validate and apply the configuration:

```sh
docker compose config --quiet
docker compose up -d
```

`docker compose restart` does not apply changed environment variables. To apply
configuration while reusing an already installed image, use
`docker compose up -d --pull never`.

## Hardware Video Encoding

Converted video can be encoded by an Intel GPU instead of the CPU, which
matters most on a low-power host. It is off by default; decoding, scaling, and
audio stay on the CPU either way. The `linux/amd64` image includes the Intel
VA-API driver (`intel-media-va-driver`) and `vainfo`; the `linux/arm64` image
has no Intel driver.

1. Pass the GPU's device folder to the container in `docker-compose.yml`, or
   in a `docker-compose.override.yml` beside it:

   ```yaml
   services:
     kikoto:
       devices:
         - /dev/dri:/dev/dri
   ```

   The container runs as root, which owns the render node, so it needs no
   extra group. A service started with a different `user:` also needs the
   host's `render` group, for example `group_add: ["<gid of render>"]` with
   the number from `getent group render`. The dropped capabilities and the
   read-only root filesystem do not affect the device.
2. Run `docker compose up -d`, then check that the driver opens the GPU:

   ```sh
   docker compose exec kikoto vainfo --display drm --device /dev/dri/renderD128
   ```

   The list should include `VAProfileH264Main` or `VAProfileH264High` with
   `VAEntrypointEncSlice` or `VAEntrypointEncSliceLP`.
3. In **System → Cache & Fetch**, choose **Intel VA-API** as the hardware
   encoder and save. Change the render device only when the host has several
   GPUs; `ls /dev/dri` on the host lists them.

Saving, and every start, runs a short test encode, first in the encoder's
normal mode and then in its low-power mode, which some GPUs and the free
driver offer alone. Converted video uses the GPU only after a test encode
succeeds and cuts its segments on the playlist grid; otherwise the status
names the reason and playback stays on the CPU. A GPU encode that fails during
playback sends that file to the CPU encoder for an hour, and the same request
is answered by the CPU encode.

Prefer **Intel VA-API**. **Intel Quick Sync Video** reaches the same encoder
through the Intel Media SDK runtime that the image's FFmpeg uses, which does
not cover every recent GPU; the image does not include the newer oneVPL
runtime. When its test encode fails, use VA-API.

## Upgrade

Back up `config/` before upgrading. Keep the existing `data/` mount in place;
the version upgrade does not require copying it. For a live SQLite database,
follow the consistent backup guidance in [Database](database.md#backups).
Then refresh the configured image and recreate the service:

```sh
docker compose up -d
```

For a fixed version, update `KIKOTO_IMAGE` before running `up`. If you
intentionally reuse a mutable non-`latest` tag, pull and recreate as separate
steps:

```sh
docker compose pull
docker compose up -d
```

Recreating or stopping the container sends `SIGTERM`. Kikoto then ends open
playback and event streams, drains other requests, and returns running
workflow jobs to the queue before it exits. The
Compose files set `stop_grace_period: 30s`, longer than the default
`KIKOTO_SHUTDOWN_TIMEOUT_SECONDS=20`; keep that order if you change either value
or run the image under another orchestrator. Docker's default 10-second grace
period can kill the process before the drain finishes, and the interrupted work
is then recovered at the next start.

## Windows Helper

On Windows, [Kikoto Helper](https://github.com/yexca/kikoto-helper) deploys and
manages Kikoto and runs local speech recognition and translation for it. It is
developed and released in its own repository; follow its README to install it.

The PowerShell helper in [`kikoto-helper/`](../../kikoto-helper/README.md) is
unmaintained and receives no new features. When it starts and in its main
menu, it shows a notice that points to Kikoto Helper. The folder stays in this
repository because existing `kikoto-helper.cmd` launchers download their
language script and check for updates there.

## Development Stack

Use `deploy/compose/dev.yml` when working on local development behavior that
needs local builds. Run this command from the repository root, or use
`make docker-up`:

```sh
docker compose --project-directory . -f deploy/compose/dev.yml up -d --build
```

Keep `--project-directory .` in direct Compose commands. It preserves the root
`.env` lookup, build contexts, default project name, and relative host mounts
even though the Compose file lives under `deploy/compose/`. The Makefile's
development and smoke targets set the project directory automatically.

## Demo Stack

Use `deploy/compose/demo.yml` for a public, read-only Demo deployment. It
pulls `yexca/kikoto:latest` by default. Run these commands from the repository root:

```sh
docker compose --project-directory . -f deploy/compose/demo.yml pull
docker compose --project-directory . -f deploy/compose/demo.yml up -d
```

Set `KIKOTO_DEMO_IMAGE` to a reviewed version or digest when reproducibility is
required.

It publishes host port `7655` on every host interface by default, so open
`http://127.0.0.1:7655` locally. Override the host port with
`KIKOTO_DEMO_PORT`. Demo never seeds or contacts a real remote source:
`KIKOTO_REMOTE_SOURCES_ENABLED` and `remote-sources.yml` are ignored in Demo
mode.

The stack deliberately uses separate mounts:

- `./demo/config:/config`
- `./demo/cache:/cache`
- `./demo/data:/data:ro`

Put candidate folders containing a supported work code under `./demo/data`.
On every container start, the synchronous `demo_library_scan` workflow reuses
the local folder scanner, fetches current DLsite metadata, best-effort caches
the accepted covers, and indexes only works that are both all-ages and
permanently free. It also collects provider-declared language-edition metadata
only after each edition independently passes the same policy; a language
sibling reached from another folder remains metadata-only, and only a
discovered local folder receives local media records. The workflow never
follows origin or base-product links and never recurses through a sibling
response. Adult, paid, temporary-free, unknown, duplicate, and
metadata-fetch-failed candidates or language editions are not admitted or
indexed. Restart the container after changing `./demo/data`; live filesystem
watching remains disabled.
Provider eligibility is verified at startup; a continuously running Demo does
not automatically revalidate a provider's later age or price changes.

After that scan, Demo replaces any remote source in its database with one
simulated source of each remote type, each at a reserved `.invalid` endpoint.
On every start each source draws its own random half of the admitted local
works, up to 24:

- **Remote Kikoeru**, a Kikoeru-compatible source at
  `https://remote-kikoeru.invalid`, holds its draw as its catalog. Up to four
  of those works fill the Library's Tracked tab.
- **Remote OpenList**, an OpenList source at `https://remote-openlist.invalid`,
  holds its draw as work folders below `/Voice Works`, grouped in one folder
  per release year. Demo rebuilds its index at startup, so the index is
  complete before the first request.
- **DLTree Index**, a DLTree source at `https://dltree-index.invalid`, lists
  its draw with each work's title, circle, and size. Demo syncs its mirror at
  startup.

An admitted work outside a Kikoeru or OpenList draw is recorded as not found
on that source; the DLTree source records no presence, as no DLTree source
does. Browsing, work details, directory trees, and playback for Remote Kikoeru
and Remote OpenList run through the normal remote-source code path, but an
in-process transport answers them from the admitted local files and refuses
every other destination, so no request leaves the container. Syncing or
checking the DLTree source is a change, which Demo refuses. The Library shows a
notice above each browsable source stating that it is simulated and not a real
server. Demo also refreshes a completed example
for each workflow, Translate with AI, file editing, database backup and
optimization, and subscription refresh included, plus one running and three
attention-needed examples with illustrative jobs. The example Fetches and
subscription refresh also appear under the Demo account's Updates. These run details are synthetic; no example job is
executed. The running example has no live elapsed-time clock or job event
stream, so it can remain visible during a long-lived Demo deployment. Actual
`demo_library_scan` runs stay in the isolated database
but are not exposed through the public workflow-run API. Repeated starts replace
the examples and remove Tracked examples that no longer pass admission.

Demo also offers Record over a library it generates itself. On start, with
`ffmpeg`, it writes a fixed set of short test-pattern videos, a subtitle
sidecar, gradient and fractal photos, and sine-tone audio files to
`./demo/cache/demo-record`, initializes that folder as the record root, scans
it, and reads its media details. `KIKOTO_RECORD_ROOT` is ignored in Demo mode
and no `/record` mount is read, so Record never shows an operator's own
videos or photos. A start that finds the set already generated leaves its
files and cached thumbnails as they are. A file or folder in it, or in the
`demo-record.partial` folder beside it, that Demo did not generate keeps Demo
from scanning or replacing that folder, so Demo starts with Record turned off
and leaves the folder as it is; remove what was added, or the whole folder, to
get the samples back. Generating the set again replaces only the samples, so
the record marker, Record's trash, and NAS or desktop metadata in the folder
stay. Demo also starts with Record
turned off when the set cannot be made, and logs the end of `ffmpeg`'s error
output. The Demo account's Continue
watching lists two samples it left part way, and the Record page states above
the library that its files are generated samples.

Demo rejects every write, so no visitor's listening is recorded. Insights
instead shows a simulated listening history of the Demo account over the
admitted local works: plays, listening days, and hours of the day for the last
400 days, with ratings on the works it plays most. It names no work of its own;
it plays whichever works pass admission. Each day's listening depends only on
its date, so the past stays the same across restarts, and a running Demo
extends the history every hour. Insights states above the dashboard that the
history is simulated.

Demo contacts no LLM provider either. The Translation page shows fixed sample
runs and items over the first admitted works instead: a run translating and
one queued, items waiting for review, stopped items, and applied ones, each
result marked as a sample, with a notice above the page. They are not stored,
and Demo refuses to accept, discard, resend, or cancel them. **System → Users**
lists sample accounts of each role beside the Demo account; they exist only
in that list.

`./demo/config` contains the isolated Demo SQLite database. `./demo/cache` contains only isolated or sanitized assets; startup
may add covers after the provider eligibility check and writes the generated
Record samples. Never point a public Demo
deployment at production or personal runtime directories. The
service creates a reserved passwordless `__demo__` identity in the Demo
database and ignores supplied login sessions. That identity still reports only
library-read and playback permissions, but Demo GET/HEAD/OPTIONS requests may
read every administration, workflow, activity, source, and user surface so the
deployment can be demonstrated. Mutation requests are rejected before the
handler runs; the remote recommendation POST only computes read-only
[simulated scores](../architecture/data-model/recommendations.md#recommendation-catalog-and-generations).
The frontend exposes workflow editing and Fetch selection as
local previews; Save, Delete, Publish Fetch, health checks, and other writes
never reach the backend.

Stop it with:

```sh
docker compose --project-directory . -f deploy/compose/demo.yml down
```

## Runtime Data

Docker mounts may contain private media, SQLite databases, cached covers, and
source configuration. Keep them out of source control.

## Related Docs

- [Getting started](../user/en/getting-started.md)
- [Configuration](configuration.md)
- [Troubleshooting](troubleshooting.md)
