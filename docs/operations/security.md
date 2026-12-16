# Security

Kikoto is a personal media server that requires sign-in by default. A super
administrator can deliberately expose read-only Library browsing and playback
to anonymous clients. Authentication always protects personal state,
configuration, and mutating operations; while anonymous access is enabled, it does
not make the Library or its media private. Use network access
controls when an instance must be private.

For privately reporting a vulnerability, see the repository
[Security Policy](../../SECURITY.md).

This document is for operators. For vulnerability reporting, use the
[Security Policy](../../SECURITY.md); for implementation rules, use [Secure
Development](../development/security.md).

## Network Exposure

The default Compose mapping publishes port `7655` on every host interface. If
the instance should be reachable only from the Docker host, bind it explicitly:

```yaml
ports:
  - "127.0.0.1:7655:7659"
```

For LAN or remote use, restrict access with a host firewall, trusted VPN, or
authenticated reverse proxy. CORS controls browser origins; it is not a network
firewall or an authentication mechanism for non-browser clients.

## Runtime Modes

- `production` uses normal session authentication, creates its first
  administrator through a one-time setup token unless the root account is
  environment-managed, and starts with anonymous access disabled.
- `development` authenticates every request as the configured root user. Use it
  only on a trusted local development machine.
- `demo` is an isolated read-only showcase. It exposes sanitized read surfaces,
  rejects HTTP mutations, and filters local content to verified all-ages,
  permanently free works. Never reuse production config, cache, or data
  directories for a public Demo.

The Demo container has a read-only root filesystem and data mount. Its isolated
`/config` and `/cache` mounts remain writable for SQLite state and accepted
cover assets, so they must contain only sanitized Demo data.

## Administrator Setup and Recovery

`KIKOTO_ROOT_ACCOUNT_MODE` selects who owns the root administrator:

- `setup`, the default, creates the first administrator in the web app and
  manages it there like any other account. The rest of this section describes
  this mode.
- `environment` makes `KIKOTO_ROOT_USERNAME` (default `root`) and
  `KIKOTO_ROOT_PASSWORD` define the root account on every start. See
  [Environment-managed root account](#environment-managed-root-account).

A new production instance has no administrator. Until one exists, Kikoto
writes a one-time setup token to its log at startup and to `setup-token` beside
the database, which is `config/setup-token` with the default Compose mounts.
The web app then shows **Set up Kikoto**, and creating the first administrator
requires that token. A client that can reach the port but cannot read the
server log or the config directory therefore cannot claim the instance. The
token changes on every start until setup completes and is deleted afterward;
later setup requests are rejected. Every new password must have at least 8
characters and must not be a value from the documentation.

To reset a forgotten administrator password, run the reset command in the
running container:

```sh
docker compose exec kikoto /app/kikoto admin reset-password
```

It prints a new random password for the initial administrator. Pass
`--username NAME` for another account, or `--password-stdin` to supply the
password on standard input. The account becomes an enabled super
administrator and is signed out everywhere, and the reset is recorded in the
audit log.

The reset never guesses its target. When the initial administrator has been
deleted, or an upgraded instance has none recorded, it stops, lists the
existing super administrators, and asks for `--username`. A named account must
already exist, so a mistyped name cannot create a new super administrator. The
only exception is `root`, which is created when it does not exist; use
`--username root` if no usable administrator is left. The account you reset
becomes the recorded initial administrator when the previous one is gone.

When a shell in the container is unavailable, for example in some NAS
interfaces, use the one-shot environment reset. Set the switch and a new
password in `.env`:

```dotenv
KIKOTO_ROOT_PASSWORD_RESET=true
# Enter a new password of at least 8 characters after the equals sign.
KIKOTO_ROOT_PASSWORD=
```

Run `docker compose up -d` to recreate the service and sign in. Then set
`KIKOTO_ROOT_PASSWORD_RESET=false`, clear `KIKOTO_ROOT_PASSWORD`, and run
`docker compose up -d` again. `KIKOTO_ROOT_USERNAME` selects the account and
follows the same rules as `--username`: when it is empty the initial
administrator is reset, startup stops if none is recorded, and only `root` is
created when missing. Each username and password
pair is applied only once, so a restart with the switch still enabled does not
undo a password changed later in Settings. Kikoto logs a warning while the
switch stays enabled, and ignores `KIKOTO_ROOT_PASSWORD` with a warning when the
switch is off. Anyone who can inspect the container environment can read that
password, so remove it after use.

### Environment-managed root account

For unattended or scripted deployments, set the root account in `.env`:

```dotenv
KIKOTO_ROOT_ACCOUNT_MODE=environment
KIKOTO_ROOT_USERNAME=root
# Enter a password of at least 8 characters after the equals sign.
KIKOTO_ROOT_PASSWORD=
```

Every start makes that account an enabled super administrator with the
configured password, so no setup token is issued. A changed password replaces
the stored one and signs the account out everywhere; an unchanged one leaves
its sessions alone. Kikoto refuses to start when the password is missing,
shorter than 8 characters, or a documentation value. In the app, that
account's password, role, and enabled state cannot be changed and it cannot be
deleted, so the app and the environment never disagree. To change its password,
edit `KIKOTO_ROOT_PASSWORD` and run `docker compose up -d`.

`KIKOTO_ROOT_PASSWORD_RESET` is ignored with a warning in this mode, and the
reset command refuses the environment-managed account; other accounts can
still be reset with `--username`. Switching back to `setup` keeps the account
and its current password, and the account becomes manageable in the app. The
password stays readable to anyone who can inspect the container environment.

## Authentication and Cookies

A super administrator can change **Browse and play without an account** under
`System -> Users -> Instance access` in production or development. The setting is stored in
SQLite and recorded in the audit log. In production it takes effect without a
restart. When disabled, unauthenticated clients can reach only health,
authentication bootstrap and initial setup, library migration status, and
runtime-setting endpoints before the frontend
presents the sign-in page. That unauthenticated runtime response contains only
the deployment mode and access-policy state, not operational settings. When enabled,
unauthenticated `GET` and `HEAD` requests, and the read-only player queue
resolve `POST /api/playback/queue/resolve`, may browse and play Library content;
state-changing methods still require an authenticated account and permission.
They reach local content only until the separate **Browse remote sources
without an account** setting, off by default and audited like the first, is
turned on, because remote reads can reveal the remote source configuration.
Until then `/api/remote-sources/`, `/api/remote-track-runs/`,
`/api/library-sources`, a work's source availability, a voice actor's
`/api/voices/{id}/remote-matches`, and streams and files of remote or cache
locations answer `401`; a work without a local folder in its family answers
`401` as well; and work, voice actor, and circle lists and details show only
works with a local folder, their local locations, and local source counts.
The remote-browsing setting applies only while anonymous browsing is on, and
Settings offers it only then. Turning anonymous browsing off also turns remote
browsing off, and a change to both settings is saved together or not at all.
Development exposes the same control for production-feature debugging, but its
automatic root identity means every development request remains authenticated.
Demo mode neither exposes nor uses the setting.

### Sign-in Throttling

Failed sign-ins are throttled in memory and reset when the process restarts.
Lockouts apply only to clients: an IPv4 address, or an IPv6 /64. After 5
failures for one username from one client, or 20 failures from one client
across any usernames, that client receives `429 Too Many Requests` with a
`Retry-After` header. The first lockout lasts one minute and doubles with
each further failure, up to 15 minutes for one client and username or 30
minutes for the client. A locked sign-in is rejected without checking the
password, even when the password is correct. A username is never locked, so
failures from other clients cannot lock its owner out. After 5 failures for
one username across all clients, each later attempt on it waits before its
password is checked: one second, doubling with each further failure up to
eight seconds, and forgotten after an hour without failures. Attempts on one
username take turns, so parallel attempts each wait out their delay in order
rather than all at once; the username is still never refused. A successful
sign-in clears the username's delay and its client-and-username counter, but
not the client counter. Unknown usernames are counted, delayed, and timed like
real ones, so neither a lockout, a delay, nor the response time reveals
whether an account exists.

Passwords are hashed with Argon2id using 19 MiB of memory and two passes per
check. By default at most eight checks run at once, about 152 MiB in total;
set `KIKOTO_LOGIN_CONCURRENCY` to change that limit. A sign-in that cannot
start a check within five seconds receives a retryable `503` instead of
queueing without bound. A password stored with older, more expensive
parameters still works and is rehashed with the current parameters after the
next successful sign-in. Until that happens, verifying that password takes longer than
verifying the password of an account that does not exist.

Kikoto identifies the client by its direct peer address and groups IPv6 clients
by `/64`. Behind a reverse proxy every request arrives from the proxy, so all
clients would share one throttle. List the proxy address or network in
`KIKOTO_TRUSTED_PROXIES`, for example:

```dotenv
KIKOTO_TRUSTED_PROXIES=192.0.2.10
```

Kikoto then reads `X-Forwarded-For` only from those peers and uses the nearest
address that is not itself a trusted proxy. Configure the proxy to append the
connecting address to `X-Forwarded-For`, and never list an address range that
untrusted clients can connect from directly, because they could then choose
their own throttle key.

### Cookies

Browser sessions use HttpOnly, SameSite cookies. When HTTPS terminates at a
reverse proxy, set:

```dotenv
KIKOTO_SESSION_COOKIE_SECURE=true
```

List each exact trusted browser origin in `KIKOTO_ALLOWED_ORIGINS` when the
browser origin differs from the API origin. When TLS terminates at a reverse
proxy and the proxy connects to Kikoto over HTTP, Kikoto treats a request as
same-origin only if it knows the browser used HTTPS: list the proxy in
`KIKOTO_TRUSTED_PROXIES` and have it set `X-Forwarded-Proto`, or list the
public HTTPS origin in `KIKOTO_ALLOWED_ORIGINS`. Kikoto reads the nearest
`X-Forwarded-Proto` value, so a proxy chain must pass the browser's scheme
along rather than overwrite it with its own. Otherwise browser requests that
send an `Origin` header, such as drawing For you, are refused with
`origin not allowed`. Do not use an open or reflected origin policy at the
proxy.

## HTTPS and Mobile Apps

The Android client permits cleartext HTTP for trusted local-NAS deployments and
stores a bearer session for the configured server. Use HTTPS or a trusted VPN
across shared, wireless, or public networks. Clearing the configured server in
the app also clears its stored session. The app opts out of Android cloud
backup and device-to-device transfer, so that session stays on the device; a
restored or transferred install signs in again.

The Android client loads audio and video streams with a media ticket in the
URL's `ticket` query parameter instead of the bearer session, so a reverse
proxy's access log that records query strings holds these tickets. A ticket
reads only media streams with `GET` and `HEAD`, as the account it came from,
for at most 12 hours; signing out of that session, disabling the account, or
restarting Kikoto ends it. Treat such logs as private, or leave the query
string out of them.

The iOS client also permits cleartext HTTP. It keeps its bearer session in the
Keychain with this-device-only access, so a backup restore or a new device
signs in again.

## Runtime Secrets and Private Data

Keep credentials and real source details outside the repository. Use local
environment variables or mounted configuration files. Kikoto stores
remote-source and proxy secrets in its database without application-level
encryption.

Do not commit:

- `.env` files with real values.
- SQLite databases.
- Remote source URLs with private tokens.
- Session cookies or bearer tokens.
- Local media.

Treat `/config/kikoto.db` as sensitive. It contains password hashes, session
digests (not usable session tokens), user preferences, private source
configuration, workflow history, and local media metadata. Restrict host
permissions and include it in protected backups.

## Remote Sources and Outbound Requests

Administrators can configure HTTP(S) source endpoints, and compatible sources
can return media and cover URLs that Kikoto requests from the server. Configure
only trusted sources, prefer HTTPS, and use host or network egress rules when
the Kikoto container must not reach private infrastructure.

The administrator-configured endpoint and source-returned URLs have different
trust levels:

- A configured endpoint may intentionally be a private LAN or NAS address. It
  is trusted operator configuration and should not be editable by an untrusted
  account.
- Media, cover, and other URLs returned by that endpoint are remote input. Do
  not assume they remain on the configured origin merely because the source
  itself is trusted.

The outbound transport accepts only HTTP(S) URLs without embedded credentials.
Every redirect hop is checked and credentials remain removed throughout the
chain after an allowed origin change, including a later return to the original
origin. DNS answers are validated as a complete set and the connection is made
to one of those same validated addresses. Built-in public metadata destinations
reject private and reserved addresses, while administrator-configured source
origins retain the intentional private-LAN exception.

Remote sources use public-host compatibility mode by default: source-returned
media, cover, and text URLs may use a different origin, but unconfigured
destinations must resolve only to public addresses. Enable **Restrict outbound
hosts** on a source when it should stay on the configured API, public-site, and
fallback origins. Strict sources may also list exact public hostnames or a
leading wildcard such as `*.media.example.invalid`; that wildcard permits
subdomains only and does not permit `media.example.invalid` itself. Additional
allowed hosts never receive the private-LAN exception.

The hardened outbound transport does not inherit ambient `HTTP_PROXY`,
`HTTPS_PROXY`, or `NO_PROXY` settings; the **Bypass proxy** list below takes
the place of `NO_PROXY`. Administrators instead configure
forward proxies under `System -> Proxy`: an ordered list of up to
eight `http`, `https`, `socks5`, or `socks5h` proxies with an explicit host and
port and an optional username and password. **Proxy scope** routes built-in
DLsite requests, remote-source requests (with per-source direct or proxy
overrides), LLM provider and speech recognition requests, and other built-in
requests such as the update check. An LLM provider or speech recognition
service on Kikoto's own machine is reached at an address only that machine
resolves, so it always connects directly.
Destination names are resolved and validated locally, including for `socks5h`,
except built-in DLsite hostnames behind an `http`, `https`, or `socks5h`
proxy: those fixed public names go to the proxy, which resolves them, so the
proxy must only reach public destinations for them.
**Bypass proxy** lists up to 64 hostnames, `*.domain` suffixes, IP addresses,
and networks that every scope reaches directly; it starts with loopback, the
container host names, private and link-local networks, and `*.local`,
`*.lan`, `*.internal`, and `*.home.arpa`. A network matches the locally
resolved address, so a hostname resolving into it bypasses the proxy too. A
bypassed request dials the address already validated for it, under the same
private-address rule, so the list never widens what a request may reach.
HTTP(S) proxies use CONNECT tunnels for both HTTP and HTTPS destinations.
CONNECT and SOCKS carry the validated numeric address for locally resolved
destinations or the hostname for DLsite destinations resolved by the proxy.
The original HTTP Host and HTTPS certificate verification remain intact. A
proxy must support CONNECT to the required destination ports, and the container
must be able to resolve source hostnames other than proxied DLsite ones. A
refusing proxy fails closed.
The proxy's configured private-address exception does not extend to
source-returned URLs. Personal Kikoeru account imports keep their separate
direct-only route. A request
tries its proxies in priority order and moves to another route when a proxy
produced no response, the request is still live, and its body can be replayed.
A rejected local DNS answer for a fixed DLsite hostname limits further
attempts to proxies that resolve that hostname themselves. Other policy
rejections end the request. A request that is not
idempotent, such as a translation or transcription POST, moves on only when it
was never written, so a proxy that drops it mid-request cannot make the
destination receive it twice. A proxy that failed stays
behind the others for 30 seconds. If every proxy fails, the request fails
closed rather than connecting directly unless **Direct connection fallback** is
enabled. That opt-in switch, off by default, places a direct route last in the
failover order, under the same destination policy and its
public-address checks; enable it only when reaching the destination directly
is acceptable. An unusable stored proxy configuration always fails closed.

A proxy is trusted administrator configuration and may be a private LAN
address. A **Local machine** proxy connects to the host that runs Kikoto: inside
a container that is `host.docker.internal`, which the Compose files map to
Docker's `host-gateway`; outside a container it is `127.0.0.1`. Set
`KIKOTO_HOST_PROXY_HOST` to override that address; the settings API cannot
change it. Destination URLs and each redirect hop must match the request's
destination policy across proxy and direct routes. Proxy passwords
are stored in the SQLite settings table, are write-only through the settings
API, and are never returned or included in validation errors.

Only accounts with `sources:write` see source addresses while **Hide addresses
from accounts that do not manage sources** in `System -> Library` is on, which
is the default; other accounts and anonymous readers get covers, image
previews, playback, and text through Kikoto itself. Accounts that can make the
server reach remote sources on demand are limited to roles holding
`remote:track` or `remote:fetch`; see
[Users](../user/en/settings.md#users) for the roles.

Container or host egress rules remain useful defense in depth, especially on a
host that can reach cloud metadata endpoints or unrelated private services. Do
not treat source configuration as safe input from an untrusted tenant.

When diagnosing remote access, do not paste an authenticated URL into a public
issue. Record the configured-origin and redirect relationship using reserved
domains or sanitized host labels instead.

## Filesystem and Container Boundaries

Kikoto expects `/config`, `/cache`, `/data`, and `/record` to be dedicated
runtime mounts. `/data` contains the audio library and storage pools; `/record`
contains the independent home video and image library and is not a storage pool.
Do not mount a host root, home directory, Docker socket, or unrelated sensitive
tree into those locations. Avoid symbolic links that leave the configured data,
cache, or record roots.

Local scans and record scans ignore symbolic-link files, and media processing,
record serving, and Fetch source copies reject stored paths whose resolved target
leaves the configured root.
The check compares against the root's own resolved location, so a root that is
itself a symbolic link, or sits below a linked directory, holds its files.
Media processing opens the resolved location it checked, and refuses a
dangling link.

Inside the data root, scans do not descend into a linked folder, and Fetch
refuses to stage, publish, or back up through a linked folder or Windows
junction, so Fetch writes only where a scan can see. Mount another disk inside
the data root, for example as a storage pool, instead of linking to it.

The production image runs as the container root user. Production and Demo
Compose drop Linux capabilities, enable `no-new-privileges`, and use a read-only
root filesystem. Limit the container's host access through narrow bind mounts:
production keeps the one capability that lets it write to mounted folders
regardless of their owner, so host permission bits do not restrict it inside a
mount. See [container isolation](docker.md#container-isolation) for that
capability and the writable runtime mounts.

Work media assets only render recognized passive raster images inline. Other
files, including HTML, SVG, or an HTML file named as an image, are served as
downloads with `nosniff` and a sandbox CSP, and only a recognized raster image
is scaled down into a work image thumbnail. Record image previews also require
the declared raster signature to match the file before they are served inline;
an invalid record image is unavailable. Text previews remain JSON data rendered
as text by the application. The application shell loads packaged scripts under
a CSP that blocks inline scripts, frames, and plugins. FFprobe and FFmpeg accept
only local file and pipe protocols for local media processing, so embedded
network URLs cannot bypass the shared outbound policy.

## Logs and Diagnostics

Server logs and workflow runs may contain local paths, configured endpoint
details, and upstream errors. Redact them before sharing a bug report or support
request. Never attach a real database, session token, source credential, or
media file to a public issue.

## Related Docs

- [Configuration](configuration.md)
- [Docker](docker.md)
- [Security Policy](../../SECURITY.md)
- [Contributing](../../CONTRIBUTING.md)
