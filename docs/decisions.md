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
