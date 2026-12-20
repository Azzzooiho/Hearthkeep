# Decision log

Significant technical decisions, newest last. Each entry records the context, the decision and the
reason, so later contributors can tell whether the reasoning still holds.

## D1. Project name and licence (2026-12)
- **Name:** Hearthkeep. It is original and does not use "AMP" (a CubeCoders mark).
- **Licence:** AGPL-3.0-or-later. Hearthkeep is a network service, and the AGPL makes people who
  run modified versions for others share their changes.

## D2. Backend in Go, single binary
Go (1.26, the version current dependencies require) has low idle memory (~20–40 MB), a first-class Docker SDK, easy static binaries and a large
contributor pool. The React UI is embedded with `go:embed`, so there is one binary per release.

## D3. SQLite (pure Go driver) with goose migrations
`modernc.org/sqlite` needs no CGO, which keeps cross-compiling and packaging simple. WAL mode with
a single writer connection avoids `SQLITE_BUSY` under concurrent requests. Migrations are embedded
SQL files run at startup by goose.

*Deviation from the original plan:* queries are hand-written in small store packages instead of
being generated with `sqlc`. The schema is small, and this avoids a CGO-based code generator in
the toolchain. This can be revisited if the query count grows a lot.

## D4. Code-first OpenAPI with Huma v2
The OpenAPI 3.1 spec is generated from Go handler types, so it cannot drift from the code. The UI
uses only this API (typed client generated from the spec), which makes the API scriptable.

## D5. Controller/agent split over Connect-RPC, in-memory in v1
The node agent (Docker, files, metrics, SFTP) is a Connect service defined in `proto/agent/v1`.
In v1 the controller reaches it over an in-memory HTTP/2 (h2c) pipe in the same process. This
keeps the boundary honest: no shared structs or direct calls. Multi-node later means serving the
same API over TCP with mTLS.

## D6. Docker per instance, supervision in the panel
Each instance is one container, created with restart policy `no`. The panel supervises crashes
(backoff, crash-loop detection) and adopts running containers by label after a panel restart, so
upgrading the panel does not stop game servers.

## D7. Container hardening
Game containers run as the `hearthkeep` user's UID:GID with all capabilities dropped and
`no-new-privileges` set. They have no Docker socket. Only player-facing ports are published;
RCON/admin ports are reached on the container's internal IP. Docker-published ports bypass `ufw`,
so publishing fewer ports is the main control we have.

## D8. First-run setup token
The first-run wizard requires a random token stored in the data directory (mode 0600), printed in
the journal and shown by `hearthkeep setup-token`. Without it, anyone who reaches the port first
could claim the admin account.

## D9. Sessions and CSRF
Sessions are server-side (random 256-bit ID, only its SHA-256 stored), in an `HttpOnly`,
`SameSite=Lax` cookie that is `Secure` when served over TLS. Mutating requests from the browser
must carry an `X-CSRF-Token` header matching the session's CSRF token. Requests using a bearer API
token (later milestones) are exempt, because browsers do not send those automatically.

## D10. Secrets at rest
Secrets (Steam credentials, API keys, RCON passwords) are encrypted with AES-256-GCM under a
32-byte key in `/etc/hearthkeep/secret.key` (0600). This protects database and backup copies, not
a compromised host, because the key lives on the same disk.

## D11. Packaging with nfpm, releases with plain workflow steps
The `.deb` is defined once in `nfpm.yaml` and built by `make deb` locally, in CI and in the
release workflow. Releases are published with `gh release create` together with a
`checksums.txt`, which `install.sh` verifies before installing. goreleaser was considered but
would duplicate the package definition. A signed apt repository follows in milestone 7.

The package *recommends* `docker-ce | docker.io` rather than depending on it, so people who
manage Docker themselves are not forced into a package. `install.sh` installs Docker CE from
Docker's repository because Debian 12's `docker.io` (20.10) is older than we support.

Every tool in `make tools` must build with the Go version in `go.mod`, because CI runs with
`GOTOOLCHAIN=local`. nfpm is therefore pinned to v2.48.0: v2.49.0 and later need Go 1.27.4.
Raise the pin together with the Go version.

## D12. systemd sandboxing
The service runs as the unprivileged `hearthkeep` user (in the `docker` group) with
`ProtectSystem=strict`, a `@system-service` syscall filter, `NoNewPrivileges` and only
`CAP_NET_BIND_SERVICE`. `systemd-analyze security` rates it 1.9 ("OK"). The Docker group is
still root-equivalent; the sandbox limits what a bug in the panel process itself can touch.

## D13. Frontend toolchain
React 19 + Vite + TanStack Router/Query + Tailwind v4. TypeScript is pinned to 5.9 because
`openapi-typescript` and `typescript-eslint` do not yet support TypeScript 6/7. API types are
generated from the committed OpenAPI document; CI fails if they drift (`make check-generated`).
The UI is served with a strict Content Security Policy (`default-src 'self'`), so no CDN assets.

## D14. Login throttling
Per-IP token bucket (10 attempts, refill one per 30 s) plus per-username exponential lockout
after 5 failures (1 min doubling to 1 h). Locking per username stops distributed guessing, at
the cost that someone can keep an account locked; acceptable for a small private panel, because
lockouts live in memory (a service restart clears them) and `hearthkeep reset-password` recovers a
lost password from the host's shell. Unknown
usernames take the same time and get the same error as wrong passwords.

## D15. Game servers run from stock images, configured by templates
Templates are declarative YAML; the logic that cannot be data (finding the download for
"Paper 1.21.4", Forge's installer) lives in small Go installers the template names. Minecraft runs
on the official `eclipse-temurin:<major>-jre` images, with the Java major version taken from
Mojang's per-version metadata rather than a hand-kept table. No Hearthkeep-built images are needed
yet, so nothing to build, sign or keep patched; our own images arrive with SteamCMD, Wine and
Proton. The agent knows nothing about games: it creates hardened containers, streams consoles
and serves files; templates are interpreted by the controller.

## D16. Container port equals host port
Inside its container a game listens on the same port number as on the host. Games often
advertise their own port to players, master servers or cross-play services (ARK, Bedrock), and
a mapping such as 27015→7777 breaks that. Each instance has its own network namespace, so equal
numbers never collide inside containers; conflicts are checked on the host.

## D17. Never run game containers as root
Containers run as the panel's own UID/GID, and the agent refuses to start one if that is root
(e.g. when someone runs `hearthkeep serve` with sudo). Files a game writes are then owned by the
panel, so the file manager, SFTP and backups work without root, and a game exploit lands in an
unprivileged process with no capabilities. The panel's service user being in the `docker` group
remains root-equivalent; that is Docker's design and is stated in the README.

## D18. File manager jail via `os.Root`
All file operations go through Go's `os.Root` (Go 1.24+), which resolves paths relative to an open
directory and refuses to leave it, including through symbolic links and races where a directory
is swapped for a link. This replaces hand-written path checks, which are easy to get wrong.
Archives are extracted through the same root, so a zip entry such as `../../etc/x` cannot escape
(zip-slip).

## D19. Config files are the source of truth for game settings
A setting with a `target` lives only in the game's own config file. The panel reads it from the
file and writes back just that key, keeping comments, order and unknown keys. So edits over SFTP,
in the raw editor or by the game itself are never overwritten by a stale copy in the database,
and the form and the raw view cannot disagree. Keys the panel must control (ports, RCON) are
`managed` and rewritten before every start. Milestone 2 only needs Java properties files; INI
(with repeated keys) and UTF-16 JSON come with ARK and ACC.

## D20. Console and status over one WebSocket (`coder/websocket`)
`coder/websocket` is maintained, context-aware and has no dependencies. One socket per open
console carries output, state changes and commands, so the page needs no polling while open. The
handler checks the `Origin` itself (cross-site WebSocket hijacking), because browsers do not apply
CORS to WebSockets and the session cookie would otherwise be sent from any site.

## D21. Raw-byte uploads as the one CSRF exception
Mutating requests must have a JSON body, which a cross-site HTML form cannot send. Uploads need
raw bytes, so `PUT …/files/upload` alone also accepts `application/octet-stream`; it still
requires the `X-CSRF-Token` header and a same-origin request, which a cross-site form cannot add.
Uploads are chunked (8 MiB per request) so large worlds survive slow links and stay under the
body-size limit, and the file only appears under its name after the last chunk.

## D22. RCON: send the end marker only after the first reply
The usual way to detect the end of a multi-packet RCON response is to send an empty marker
packet right after the command. Minecraft reads each packet with a single `read()` and drops the
connection when two packets arrive together (seen against a real 26.4 server). The client now
sends the marker after the first reply arrives; the test server mimics Minecraft's behaviour.

## D23. `/tmp` in game containers allows exec
Docker mounts tmpfs `noexec` by default. Netty (used by Minecraft and most Java servers) unpacks
its native transport library into `/tmp` and loads it from there, which fails under `noexec`.
`/tmp` keeps `nosuid` and `nodev`, is limited to 512 MiB and the root filesystem stays read-only.

## D24. Metrics in SQLite
CPU, memory and player counts are sampled every 5 s and kept in memory for 10 minutes; per-minute
averages and peaks go to SQLite for 7 days and hourly rollups for 90 days. That covers the graphs
a small panel needs without a time-series database. Docker's stats stream provides CPU and memory;
players come from RCON every 30 s while the server runs.
