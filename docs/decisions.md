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

## D25. Permissions: roles, per-server grants, invites
A role is a named set of permissions; a grant gives a user a role on one server or on all of
them. Administrators bypass grants. Four built-in roles (Viewer, Operator, Manager, Server
creator) cover the common cases and custom roles cover the rest. A user who cannot see a server
gets `404`, not `403`, so server IDs do not leak. Invites are single-use links (the database
keeps only a SHA-256 of the token) that expire after 7 days by default (at most 30), optionally
with a role on one server; deleting the server deletes its open invites. Disabling a user ends
their sessions at once.

## D26. Crash supervisor in the panel, not Docker
Docker's restart policy is off: it would restart forever and hide crashes. Any exit the panel did
not ask for counts as a crash, whatever the exit code, because games exit with 0 after a fatal
error as often as not. The panel waits 10 s, then doubles up to 5 min; 3 crashes within 10
minutes is a crash loop, which stops the restarts and shows a warning until someone starts the
server. A run of 10 minutes resets the streak. If a backup or install is still running when the
restart is due, the restart waits until it is done. Servers marked "start with the panel" start one
after another, each waiting (up to a limit) for the previous one to be ready.

## D27. Backups: tar + zstd, written atomically, kept by count and by day
Archives are written by the agent to `<data_dir>/backups/<server>/` as `.part`, synced, then
renamed, with mode 0600 because they contain the RCON password. Pure Go (`archive/tar` +
`klauspost/compress/zstd`), so no host tools are needed. While a server runs, the template's save
hooks pause autosave and flush the world first (`save-off`, `save-all flush`, then `save-on` even
if the archive fails), so the copy is consistent. Retention keeps the newest N (default 7) plus
the newest backup of each of the last D days (default 7); pinned backups are never removed, and a
failed backup is kept only until a newer one succeeds. A restore needs the server stopped, can
take a safety backup first, swaps directories so a failed restore leaves the old files, and then
re-applies the panel's own ports and RCON password, since the archive may come from an older
setup. An update first takes a backup and does not start if that fails.

## D28. Scheduler in the panel with countdown warnings
Tasks use 5-field cron in the host's time zone (`@daily`-style names too; `@every` is refused so
schedules stay readable). They are checked once a minute; runs missed while the panel was down
are skipped rather than run late, because a restart at the wrong time is worse than none.
Creating, editing or running a task needs the `schedule` permission *and* the permission for its
action (e.g. `power` for a restart, `console.write` for a command), so scheduling never grants
more than the user already has. Restarts, stops and updates can warn players in game at a chosen
lead time and at the fixed points that follow (60, 30, 15, 10, 5, 3, 2 and 1 minutes, 30 and 10 seconds);
cancelling a run during its countdown aborts it. "Only when empty" skips the task when players are
online *or* when the player count cannot be read, so an unreadable count never kicks anyone.

## D29. Built-in SFTP with panel accounts
An in-process SSH server (`x/crypto/ssh` + `pkg/sftp`) on port 2022 means no OpenSSH users,
keys or `sshd` configuration on the host. Users sign in with their panel username and password,
through the same login throttling as the web panel, and each attempt is audited. The root shows
one folder per server the user may read (`files.read`), writable only with `files.write`;
access is re-checked every few seconds, so a revoked grant takes effect during an open session.
Every operation goes through `os.Root`, symbolic links cannot be created or followed out, and
`chmod` is ignored. Only the `sftp` subsystem is offered: no shell, exec or port forwarding.
Without a host in `sftp.listen`, SFTP binds to the same address as the web panel, so a panel
reachable only over a VPN keeps SFTP there too. When 2FA arrives (milestone 7), password-only
SFTP would bypass it; SFTP will then need an app password or an SSH key for accounts with 2FA.

## D30. Bedrock uses the host's network
Bedrock tells players which addresses to connect to, and consoles find LAN games by broadcast;
behind Docker's private network both break. So the Bedrock template sets `runtime.network: host`.
**Cost:** the container shares the host's network namespace, so it can reach services that listen
only on `127.0.0.1` of the VM (including the panel itself) and its ports are not isolated by
Docker. It still runs as the panel's user with no capabilities, `no-new-privileges` and a
read-only root filesystem, and it has no Docker socket. The port allocator still reserves its
ports so other servers do not collide. Prefer a dedicated VM if you also run sensitive services
on localhost. Only built-in or trusted templates should set `network: host`.

## D31. Bedrock: official download, CA certificates in the image
The version list and download links come from Mojang's links API
(`net-secondary.web.minecraft-services.net`), with a browser-like user agent because the API
refuses some others. The server (1.26.x) uses the system's CA certificates for its own HTTPS
calls, so the image is `buildpack-deps:bookworm-curl` rather than a bare `debian:bookworm-slim`.
In online mode the server must reach Minecraft services; if it cannot, it says so and exits
after about a minute, which the panel shows as a crash.

## D32. Hot backups for Bedrock: `save hold` / `save query` / `save resume`
Bedrock keeps writing while it runs, and its world is a LevelDB that is only safe to copy at the
lengths the server reports. The template's `save.query` sends `save query` until the server
prints that files are ready, then reads the list of files and byte lengths that follows. The
backup copies exactly those files, truncated to those lengths, then sends `save resume` (even if
the archive fails). This was checked against a real 1.26 server: the list follows the line
"Data saved. Files are now ready to be copied." with paths relative to `worlds/`.

## D33. Program files are left out of backups and kept on restore
`backup.program` lists the files and folders the installer puts there (the Bedrock binary, its
vanilla packs and definitions). They are skipped when backing up, which takes a typical Bedrock
backup from about 335 MB to about 35 KB, and kept in place when restoring, so a restore never
mixes an old binary with new data. They come back from the installer on the next update.

## D34. Player lists without RCON
Not every game has RCON. A template can now read players from the console log (join and leave
regular expressions, with the limit from a setting) or from an HTTP status page on a private
port (AssettoServer's `/INFO`). The panel remembers names it has seen (`players_seen`) so the
allow list editor can suggest them.

## D35. Assetto Corsa: two templates, official server upload-only for now
`assetto-corsa-assettoserver` downloads AssettoServer from its GitHub releases (native Linux, no
Steam account). `assetto-corsa` runs Kunos' `acServer`, which needs a Steam account that owns the
game to download; logging in to SteamCMD (with Steam Guard) arrives in milestone 5, so until then
you upload the `server` folder from your own game install. The official template lists the facts
I could not test without a copy of the server as `UNVERIFIED` in its comments. Both templates
share the content upload (cars and tracks from zip files) and the entry list editor, which also
keeps `CARS` and `MAX_CLIENTS` in `server_cfg.ini` in step with the grid.

## D36. RCON: stop waiting for the end marker after one second
Our RCON client sends an empty marker packet after each command to know when a long reply has
ended. AssettoServer never answers that marker. After the first reply arrives, the client now
waits at most one second for the marker and then returns what it has, so commands no longer
time out on servers like that; Minecraft still answers the marker and is unaffected.

## D37. Packs and content are staged inside the server's folder
Uploads go through the normal file manager into `.hearthkeep/uploads/` in the server's folder, and
are unpacked into `.hearthkeep/packs-<id>/` before being moved into place. Staying inside the
server's folder keeps the same path confinement, quotas and permissions as every other file
operation. Packs replace an installed pack with the same UUID; `.mcpack` files nested in an
`.mcaddon` are unpacked too.

## D38. Wine, Proton and SteamCMD images are built on the host
The Windows-only servers need Wine (ACC) or Proton (ARK), and every Steam download needs
SteamCMD. Instead of publishing images to a registry (which needs an account, a signing story and
a release process before milestone 7), the Dockerfiles live in `images/`, are embedded in the
binary, and the agent builds them the first time a server needs one. The tag is a hash of the
build files (`hearthkeep/proton:<hash>`), so an upgrade that changes an image builds it again and
templates can just say `hearthkeep/proton`. The cost is a few minutes and about 2 GB of downloads
on first use, from Debian, Valve and GitHub. Proton is pinned to GE-Proton10-17 and checked
against its published SHA-512; the SteamCMD bootstrap comes from Valve's CDN over HTTPS without a
published checksum (it updates itself from Steam anyway).

## D39. Debian's Wine instead of WineHQ's
The Wine image uses Debian 12's own `wine`/`wine64` (8.0) rather than WineHQ's repository: one less
signing key and repository to trust, and a smaller image. The community ACC images used a newer
Wine; whether 8.0 runs the current `accServer.exe` is flagged UNVERIFIED in the image and the
template. If it does not, switching to WineHQ is a change to `images/wine/Dockerfile` only.

## D40. SteamCMD is driven through its prompt, not its command line
Passing `+login user password` on SteamCMD's command line would put the password in the
process list and in Docker's container settings. Instead the task's standard input stays open and
the panel types each command at the `Steam>` prompt: the login with the password, then the Steam
Guard code when Steam asks for one (the server page asks the person installing, and the install
waits up to 10 minutes). The agent hides the password and the code from the console. Prompts end
without a newline, so the agent passes on a partial line after half a second of silence.

## D41. One SteamCMD folder per Steam login
Each saved account (and "anonymous") gets `/var/lib/hearthkeep/steam/<login>/`, mounted as the
task's home. SteamCMD keeps its own updates there, and the "remembered machine" token Steam issues
after a Steam Guard code, so later updates of any server using that account neither download
SteamCMD again nor ask for a code. Deleting the account deletes the folder. The folder is outside
every server's folder, so file managers, SFTP and backups never see the token.

## D42. Saved Steam accounts are chosen per server
Steam accounts are saved once by an admin (password sealed with the panel key, bound to the
account's row) and chosen in a server's settings. Only administrators may choose an account,
because the account is theirs even though nobody sees the password; others with the `settings`
permission can only clear the choice. A cloned server keeps its account (the admin chose it for
the original).

## D43. Config files the game rewrites are locked while it runs
ACC and ARK write their config files when they stop, which would silently undo an edit made while
they run. Templates mark such files `lockedWhileRunning`: the panel refuses setting changes and
editor saves for them while the server runs, and says to stop it first. ACC's JSON files are
UTF-16 LE; the panel reads any of UTF-8, UTF-8 with BOM and UTF-16, edits as UTF-8, and writes
back in the file's own encoding.

## D44. ARK clusters share a node folder
ARK moves characters between servers through a shared folder. A template can name one with
`runtime.cluster`; servers with the same name get the same `/var/lib/hearthkeep/clusters/<name>`
mounted at `/cluster`. It lives outside the servers' folders, so deleting one server keeps the
cluster's data, and it is not in backups (a later milestone can add it). Cluster IDs should be hard
to guess, because ARK also uses them to find clusters across servers.

## D45. Players counted from logs and line-per-player replies
ACC only logs how many clients are online, and ARK's `ListPlayers` answers one line per player.
Player tracking gained `players.log.count` (a regular expression with an `online` group) and
`players.each` (a pattern matched against each line of an RCON reply).

## D46. The official Assetto Corsa server can now be downloaded
With Steam logins in place, `assetto-corsa` uses SteamCMD (app 302550) when a Steam account is
chosen, and the uploaded files otherwise (replacing D35's upload-only).

## D47. SteamCMD gets Docker's seccomp profile plus `socketcall`
SteamCMD is a 32-bit program. 32-bit x86 programs make their network calls through the
`socketcall` system call, which Docker's default seccomp profile does not allow (it allows only
`socket`, whose arguments it can filter). In CI (Docker 29.4.2) SteamCMD therefore said "needs
to be online to update" in every configuration except with seccomp turned off. SteamCMD tasks now
run with a copy of Docker's default profile
([moby/profiles](https://github.com/moby/profiles/blob/main/seccomp/default.json), Apache-2.0,
copied December 2026) with `socketcall` added; everything else in that profile, and every other
protection (no capabilities, non-root, read-only root), stays. The cost: a 32-bit program in a
SteamCMD task can open socket types that Docker's filter would refuse, which widens the kernel
surface it can reach a little. Game containers keep Docker's own default profile. The copy needs
refreshing when Docker changes its profile.

## D48. Mod records live in the server folder, not the database
The panel records what it installed (site, project, version, file) in
`<mods dir>/.hearthkeep-mods.json` inside the server's folder. Backups, restores, clones and SFTP
copies then always agree with the files, and a restored backup brings back its own mod list.
Files without a record are shown as added by hand. A mod is turned off by renaming it to
`.disabled`, which Fabric, Forge, NeoForge and Paper all skip.

## D49. Mod downloads only from the sites' download hosts, with checksums
Install requests carry a site and project ID, never a URL. The panel asks the site for the file,
accepts only HTTPS URLs on `cdn.modrinth.com`, `hangarcdn.papermc.io`, `edge.forgecdn.net` or
`mediafilez.forgecdn.net`, and the agent checks the site's checksum (SHA-512 for Modrinth,
SHA-256 for Hangar, SHA-1 for CurseForge). Versions only on an external site (some Hangar
plugins, CurseForge mods whose authors forbid third-party downloads) are listed as unavailable
rather than fetched from wherever they point. Required dependencies are installed up to three
levels deep.

## D50. CurseForge is optional and partly unverified
CurseForge's API needs a key from its studio console; without one it answers 403, so its
response shapes, class and loader IDs, and download hosts come from its public documentation
and community clients, and are marked UNVERIFIED in `internal/controller/mods/curseforge.go` and
the Minecraft template. The key is panel-wide, set by an admin, stored encrypted like Steam
passwords and never returned. ARK servers download their own mods by ID, so ARK works without a
key; the key only adds names to the list.

## D51. Mod icons are the one outside resource the browser loads
The Content-Security-Policy allows images from `cdn.modrinth.com`, `hangarcdn.papermc.io` and
`media.forgecdn.net`, and the web UI shows an icon only when its URL is on one of those hosts.
Loading them tells those sites the viewer's IP address, which the panel's own downloads already
do for the server. Scripts, styles and connections stay same-origin.

## D52. Two-step login is TOTP with recovery codes, and the policy is a gate
TOTP (RFC 6238: SHA-1, 6 digits, 30 seconds, one step either side) works with every common
authenticator app and needs no outside service. The secret is sealed with the panel key like
Steam passwords; the last used time step is stored so a code cannot be replayed. Recovery codes
are random, single-use and stored as SHA-256 hashes (they have enough entropy that a slow hash
adds nothing). Wrong codes count toward the same per-account and per-IP sign-in limit as wrong
passwords. The "who must use it" policy is enforced by middleware: a signed-in user who is
required to enrol but has not may use only `/api/v1/auth/...` and `/api/v1/status` until they
do, and SFTP refuses them. Turning the requirement on needs the admin's own two-step login, so
it cannot lock the only admin out; `hearthkeep reset-2fa` is the shell fallback. WebAuthn
(security keys, passkeys) would be stronger; it is left for later because it needs HTTPS and a
stable domain, which many home installs do not have.

## D53. Let's Encrypt through autocert, not certmagic
`golang.org/x/crypto/acme/autocert` is maintained with the crypto module we already use, so it
adds one small dependency (`golang.org/x/net`) instead of certmagic's tree. It answers
TLS-ALPN-01 on the HTTPS port and HTTP-01 on port 80 when that port is free, which covers a
panel on port 443 with or without port 80 forwarded. It does not do DNS challenges, so a panel
that is not reachable from the internet (LAN or VPN only) cannot get a Let's Encrypt
certificate this way; those installs should use self-signed certificates or a reverse proxy.

## D54. Updates: a daily check and the same install command, not an apt repository
A signed apt repository would make updates arrive with system updates, but needs a signing key
that the maintainer must keep safe and that every install must trust forever. For now the panel
asks GitHub's releases API once a day (`updates.check`, on by default, sends only the version in
the User-Agent) and shows admins a banner; re-running `install.sh` downloads the newest `.deb`,
checks its SHA-256 against the release's `checksums.txt`, and installs it over the old one.
Prereleases use `~` in the Debian version so they sort before the final release. Releases carry
GitHub build provenance attestations, so anyone can check that a `.deb` was built by this
repository's workflow (`gh attestation verify`).

## D55. Activity log is kept for a year
The audit table grows with every action; it is pruned to one year during housekeeping. That is
long enough to investigate a break-in noticed late, and keeps the database small on a home
server.

## D56. Signed updates installed by a separate root helper
This replaces the "no signing key" part of D54. "Update now" in the web page needs two things v1
did not have: proof that a release is genuine, and root for a moment.

- **Signature:** the release workflow signs `checksums.txt` with a minisign (Ed25519) key kept as
  a GitHub secret and by the maintainer, never in the repository. The public key is compiled into
  the panel and the helper and written in `install.sh`. The signed comment holds the version, so
  an old, vulnerable release cannot be served as a new one. A minisign key was chosen over GPG
  because it is one line and is checked with Go's standard Ed25519 plus BLAKE2b, and over GitHub
  attestations because checking those needs GitHub to be reachable and a large dependency.
  Signing runs in its own job, so no build tool or npm package ever shares a machine with the key.
- **Root:** the panel stays unprivileged and sandboxed (D12). `hearthkeep-helper` is a second
  binary, started by a systemd socket that only the `hearthkeep` user's group can open. It has a
  fixed list of typed jobs and never runs a command it is given. It treats everything from the
  panel as untrusted: it copies the staged files into its own root-only folder without following
  links, and checks signature, checksum, package name, architecture and "newer than installed"
  on that copy.
- **Rollback:** the update runs in its own systemd unit, so restarting the panel cannot kill it.
  It stops the panel, copies the database, installs with apt, and waits for `/readyz` to stay good
  for 10 seconds. If that fails (2 minutes, or 4 crashes in a row) it puts the old database and
  then the old package back. The unit also runs at boot and does the same if the power went out.
- **What it does not protect from:** someone who controls the GitHub account can publish a signed
  release, because the workflow can use the key. Signing by hand would prevent that at the cost of
  a manual step for each release; the maintainer chose automatic signing and should use two-step
  login on GitHub. Access to the Docker socket is still root-equivalent (D12); the helper does not
  add to what a hijacked panel could do, and it does not widen the panel's own sandbox.
- **Losing the key** (secret and spare copy) means a new key and one manual run of the install
  command on every machine.

## D57. Changing the Minecraft version is a checked, confirmed and undoable step
In v1, "latest" plus an update (or a scheduled update) could move a server to a new Minecraft
version and leave plugins behind that do not work with it.

- **One way in.** An installed Minecraft server only changes version or server type through
  `version-check` and then `version`. The check gives every plugin a verdict (works, update
  available, no version yet, unknown) and returns a confirmation value: a hash of the server, the
  versions and each verdict. The change is worked out again when it is confirmed and refused with
  `409` if anything differs, so what happens is exactly what was shown. `actions/install` refuses
  to change the version.
- **Scheduled updates** of Minecraft: Java Edition install the newest build of the *same*
  Minecraft version and report that a newer version is waiting. Nobody is there at 4 AM to confirm.
  Bedrock still updates by itself, because players' games update by themselves and must match, but
  it never goes back to an older version that way.
- **"Works" means listed.** A plugin works when its site lists the installed file for the new
  version. Many plugins work without being listed; the panel cannot know that, so it offers
  "change anyway", which turns them off (renames to `.disabled`) instead of leaving them to break
  the start. Files added by hand and sites that do not answer are "unknown" and stay on.
- **Undo.** New plugins are downloaded before anything is touched. The swap is a list of renames,
  written to `.hearthkeep/update/journal.json` first; the replaced files stay in that folder until
  the new server is installed. A failed step undoes the renames, and so does the next start if the
  panel was stopped half way. This is separate from the backup v1 already makes before an update.
- **Downgrades** need a second, explicit acceptance, because Minecraft does not support opening a
  world in an older version. Older and newer follow the order of Mojang's version list.
- **"Most plugins support this"** is an estimate: the newest stable version for which Modrinth
  lists at least 85% as many plugins (or mods, for the loader) as for the best version. It is
  worked out from the 16 newest versions and remembered for a day. Nothing about the server is sent.
- **"Latest" can be older than Minecraft's newest version.** It is the newest version that is
  stable for the server type; Paper, for example, first publishes test builds for a new version.

## D58. Reaching a server from outside: what the panel does, and whom it asks
- **The check runs in order and stops at the first problem**, because later answers mean nothing
  when an earlier step fails. "Could not tell" is a result of its own: the panel never turns a
  missing answer into "good" or "broken".
- **Asking the router:** PCP and NAT-PMP first, then UPnP, written in Go in `internal/portmap`
  without a dependency. It only talks to the default gateway's own address, so another device
  cannot pose as the router and send the panel elsewhere. It never takes a port that is forwarded
  to another device. Leases last an hour and are renewed (routers that only know
  permanent UPnP rules get one of those); what was opened is stored, so
  it is closed after a restart too. The panel's web and SFTP ports are refused in the code that
  opens ports, not only in the page.
- **The firewall** belongs to root, so it is a job of `hearthkeep-helper` (D56): check, open or
  close one port of 1024 or higher that is not the panel's. It changes ufw rules only, marks them
  "Hearthkeep" and removes only marked ones. For rules written by hand in nftables or iptables it
  shows a command, because it cannot know what they are meant to do. Docker publishes ports past
  ufw, so for most games the firewall is only a problem with hand-written rules; Bedrock (D30) is
  the exception.
- **Who sees what:** the public address comes from api.ipify.org, or icanhazip.com if that fails.
  The outside test uses mcstatus.io for Minecraft Java and check-host.net for other TCP games, and only
  runs when asked to. Both get the address and port and nothing else. Tried on 2026-12-21:
  mcstatus.io (5 requests a second, no key) really speaks the game's language and was right about
  8 of 9 large servers; the ninth seems to block it, so a "no" is worded as "could not be reached".
  It repeats an answer for a minute, so a second check waits that long. check-host.net works
  without a key too, but **keeps every test on a public page with a permanent link**. So it is
  never used when mcstatus.io can answer, and its box starts unticked with a warning. Other games on UDP cannot be
  tested by a website, because a port that stays silent looks the same as a blocked one, so the
  panel says so.
- **Bedrock** players connect over NetherNet since 26.60 (October 2026): TCP to find the server,
  then UDP. The 1.26.71.1 server does not answer the old UDP ping any more, and opens the UDP port
  only when someone joins. So the check tests its TCP port like any other game's, and a closed UDP
  port (`onDemand` in the template) is not reported as a fault.
- **DuckDNS** is updated by the panel every 5 minutes if the address changed, and once a day
  anyway. The token is in the address of DuckDNS's update page, so errors are written without it.

## D59. Players: who does what, and letting Bedrock players in
- **Commands are in the template** (`players.actions`), because each game has its own. A name is
  typed by a stranger, so it must match the template's pattern, and quotes, line breaks and
  command separators are refused whatever the pattern says. ARK's commands use only the ID.
- **Java's whitelist is edited as a file**, then reloaded with `whitelist reload`. The command
  `whitelist add` asks Mojang from inside the container and cannot add Bedrock players. Operators
  and bans go through commands while the server runs, because it keeps those lists in memory and
  overwrites the files; while it is stopped, the files are edited.
- **Checking names:** Java names with Mojang (api.minecraftservices.com). Xbox has no free official
  lookup, so gamertags are checked with GeyserMC (api.geysermc.org), which knows only people who
  have used Geyser. Its "unknown" is a warning on a Bedrock server. For a Java whitelist it is an
  error, because without the account's number there is nothing to write. Only the typed name is sent.
- **Play time** is counted from what the panel sees: log lines with their own time, or the player
  list every 30 seconds. A gap of up to 10 minutes (a panel restart or update) still counts.
- **Letting Bedrock players in** installs Geyser, Floodgate and, on Paper, ViaVersion, so older
  server versions work too. All of them must have a fitting version before anything changes. Tried
  on 2026-12-21 with real servers: it works on Paper 26.3, and Geyser crashes on 26.4.1, which its
  Modrinth page rightly leaves out.
- **NetherNet.** Since Bedrock 26.60 (October 2026) players find a server over TCP and play over
  UDP, so the switch adds two ports. The server tells players which address to use, and inside
  Docker that would be a private one, so the panel passes its home, public and Tailscale addresses
  at start (`-DgeyserAdvertiseAddresses`). Addresses nobody can use are left out: Geyser lets no
  one in if it is given one. **If the public address changes, the server needs a restart.**
  Not tested here: a real Bedrock game joining.
- **The join page is public but says little:** the server's name, the game, the address and the
  steps. Whether a password is needed is shown, never the password. The link is random (144 bits),
  requests are limited per address, and turning it off throws the link away for good.

## D60. Running servers: sleep, memory check, start stages, crash causes
- **Sleeping.** A stopped game holds no memory, so an empty server is saved and stopped, not
  paused. While it sleeps, the agent answers on the game's port: the server list, and the name in
  the first login packet. It gives the port back right before the game starts, so nothing stands
  between players and a running game (D16 stays true), and it needs no Minecraft version support:
  tried with a client of 1.8, 1.16, 1.20 and 1.21. The player has to join again, because holding
  a connection open through a minute of loading fails with mods and newer versions.
- **Who wakes it.** The name is not proven at that point. With the whitelist on: people on it and
  operators. With it off: also everyone who has played there. Never someone banned. A stranger who
  knows a friend's name could start the server, not enter it. At most 6 starts per hour,
  64 connections, 8 per address, 10 seconds and 1 KB per packet.
- **Bedrock players cannot wake a server.** They connect over NetherNet, where the name comes only
  after an encrypted WebRTC setup. Bedrock servers can stop when empty, not wake.
- **Firewall.** Docker opens the VM's firewall for its own ports, but not for the panel. With ufw
  on, a sleeping server's port must be opened; Check connection finds and fixes that.
- **Never stop on a guess.** An unknown player count (no answer, or a panel restart with a game
  that only logs joins) starts the wait again.
- **Memory check.** A server needs what its template calls typical, or its last run's peak if that
  was more, but at most its limit. Free is what Linux calls available, minus 512 MB, minus what
  running servers are still expected to grow by. Admins may start anyway. A restart after a crash
  is not checked: the server was running a moment ago. If the machine cannot be read, it starts.
- **Start stages and crash causes** are patterns in the template, tested with logs of real
  servers. Common causes (port, disk, memory, Wine) are built in. Only the game's own lines count,
  not what people type. ARK's mod lines are UNVERIFIED: no ARK server was run here.

## D61. Settings history, presets, worlds, mod updates
- **What a version is.** Every change to a text file through the form or the editor is kept, with who
  made it: the last 50 per file, up to 512 KiB each, stored in the panel's database. Changes made
  outside the panel are found when the server starts or the file is next saved. Minecraft writes
  `server.properties` again at each start in its own order, so `.properties` files are compared by
  their settings, not line by line. Otherwise every start would look like a change.
- **Passwords.** Old versions can hold passwords, so their content is encrypted like other secrets,
  and comparisons hide the values of keys that look like one. Going back needs the right to change
  the file; for files of the settings form, the right to change settings is enough.
- **Presets** hold settings, never what belongs to one server: name, passwords, accounts, world, version,
  extra Java arguments, ports. Templates mark those `perServer`; for passwords and accounts the
  panel does it itself, so a template cannot forget it. Everyone who can create servers sees all presets; only
  their author or an admin replaces or deletes one.
- **Recommended values** are the template's defaults unless it says otherwise. They are not tuned
  advice for one machine.
- **Worlds.** An upload is unpacked in a folder of its own and shown before anything changes. It then
  gets a free folder name and becomes the world in use; the old one stays, so an import never
  destroys anything. Name and version come from `level.dat`. A newer world needs a confirmation:
  Minecraft does not support going back.
- **Nether and End.** Paper used to keep them in folders beside the world. Imports put them inside it,
  where the game looks for them, and Paper moves them itself. Downloads take all of them.
- **The world in use can only be downloaded while the server is stopped,** or the copy could be broken.
- **Mod updates** are looked up when a server's page is opened and remembered for 6 hours, so the mod
  sites are not asked at each click. "Update all" goes on when one fails. Mods that are turned off
  stay off.

## D62. Phone app, themes, quick search, activity, maintenance mode
- **The service worker keeps two files:** the "can't be reached" page and an icon. It never stores a page or
  an answer of the API, so nothing about the servers stays on a shared phone, and an update of the
  panel shows at once. It is there to say so when the panel is unreachable.
- **Installing needs HTTPS.** Browsers other than Safari on iPhone and iPad install apps only from
  secure addresses. On plain `http://` the account page says so and explains the shortcut instead.
- **The theme** is kept on the device, not in the account. A small script file applies it before the page is
  drawn; an inline script would need a weaker content security policy.
- **Quick search** builds servers, pages and settings in the browser from what the API already gave that
  user. Only file names are searched on the machine: on servers whose files the user may read, at
  most two searches at a time, for at most 4 seconds, without following links to folders. File
  contents are not searched.
- **Activity is a filtered view of the audit log,** with a list of what may be shown and the permission each
  kind needs. New actions stay hidden until someone adds them. Addresses, console commands and error
  texts never appear. Everyone who can see a server does see the usernames of the people who use it,
  which is the point of the feed.
- **Maintenance mode** blocks every start that is not an admin's own click: other users, autostart, restart
  after a crash, schedules (also when an admin presses "Run now") and waking up. Scheduled restarts
  and updates are skipped before they stop anything. Running servers go on, and people who may stop
  them still can. Turning it off starts nothing. A copy of a server in maintenance is in maintenance
  too, so copying is no way around it.

## D63. Remote access, downloads and community templates
- **Tailscale is installed by the root helper, from Tailscale's own package source.** The helper knows five
  fixed jobs and takes no other input from the panel. The source's signing key is part of Hearthkeep, not
  downloaded, so a changed download cannot swap it. Only Debian 12 and 13 are supported.
- **The panel reads the state itself.** Tailscale lets every user of the machine read it; only changes need
  root. The sign-in page is shown to admins only, and only if it is an `https://` address.
- **Tailscale does not manage the machine's DNS** (`--accept-dns=false`): a game host should not lose
  name lookups because of a VPN. Sharing is done on Tailscale's site; doing it from the panel would
  need a powerful API key.
- **ZeroTier is a guide only.** Its self-hosted controller needs more rights over the machine's network
  than game servers get here, and belongs on a machine of its own.
- **`installer: download`** accepts https addresses with a checksum in the template, or GitHub releases with
  the checksum GitHub publishes. The latter protects against broken or swapped downloads, not against the
  publisher; the review says so.
- **Community templates are pinned.** A template chooses the program that runs, so an admin reviews the exact
  text at an exact commit. Installing names its hash; other text is refused. The panel keeps the text in its
  database and never updates it alone.
- **Their limits are those of every template:** no root, no extra rights, no Docker socket. What remains is
  the image and the program themselves, which is why the page asks whether you trust the author. Sharing the
  machine's network is asked separately.
- **They cannot take the place of another template,** or existing servers would run something nobody chose
  for them.

## D64. Words, translations and the home screen
- **Every word of the pages is in `web/src/locales/en/`,** one file per area, with `react-i18next`. They are
  part of the bundle, so nothing flickers and no request is needed. A test fails on words left in the
  code, on missing keys and on unused ones. `docs/voice.md` says how the panel talks.
- **The server keeps its English texts.** Its errors carry a code made from the text and the values in it
  (`internal/say`); the page looks the code up in `server.json` and falls back to the English text. The
  API stays readable without the web page. A Go test keeps codes and words together.
- **Texts of games are looked up by their whole English text** (`web/src/lib/games.ts`), so start steps and
  known problems need no codes, community templates work, and changing an English text falls
  back to English instead of showing a wrong translation. `web/src/locales/templates.json` lists them all.
- **Not translatable yet:** details about a server's state that contain the text of another error, such as
  "The backup failed: …", and lines the panel writes into the game's console.
- **Start time estimates** are the median of a server's last 20 successful starts. Without history there is no
  estimate. The table is new, so after the update the first start of each server shows none.
- **Smart defaults.** Creating a server asks for a game, a name, the licence, and what has no usable
  default (a Steam account). Memory is what the game recommends, or the most that fits into what is
  free, counting what running servers may still grow to. The choice is made once: a server does not
  change its memory later on its own.
- **The home screen is a scene with plain inputs:** how strongly the fire burns, the servers' states and who
  is playing. Another scene can take its place without touching the page. The fire is a small WebGL
  picture at 30 frames a second at most; it stops in hidden tabs and off screen and stands still under
  "reduce motion". Without WebGL the room is shown without flames. The artwork is original, and
  the heading font (Young Serif, OFL) is part of the panel, so no other site is contacted.

## D65. Game rules
- **The world's own files are the truth.** The page reads the rules a world really has: from `level.dat` up to
  1.21.11 and from `data/minecraft/game_rules.dat` in 26.x; older Paper keeps a set per dimension. Rules the
  panel does not know are still shown, by the game's own name.
- **Changes go through the console while the server runs,** and otherwise wait in the database for the next start.
  The files are never written, so a crash or a running save cannot damage a world. A change is dropped from the
  waiting list once the files show it.
- **A permission of its own** (`gamerules`). Roles that could change settings got it.
- Checked on real servers: vanilla 1.21.4, 1.21.11 and 26.4.1, Paper 1.21.4 and 26.3.

## D66. Plugin bundles
- **Data files in `bundles/`,** format in `docs/bundles.md`. Nothing is redistributed: every plugin comes from
  Modrinth when it is installed, in the newest version for the server's Minecraft version.
- **Tested together** on real Paper 1.21.11, 26.2 and 26.3, and again for every change by a check on GitHub.
  HeadDB had no version for 26.3 then and is shown as "not ready yet".
- **Starting settings are only what differs.** GriefPrevention's defaults are for big public servers: they ban
  people who chat a lot, limit players per home, and delete the claims of someone who was away. CoreProtect may
  use 512 MB of memory by default; here 128 MB. AxGraves keeps things for an hour instead of 3 minutes.
  A settings file that exists is never touched.
- **The manifest remembers which bundle brought a plugin.** Removing a bundle removes only those. Their data stays
  unless asked, and can only be deleted while the server is stopped.
- **Overlap is found by name** (EssentialsX next to HuskHomes, for example). It warns and leaves the plugin
  unticked, but does not forbid it.
- **Worth knowing:** HuskHomes, CoreProtect and AxGraves download parts of themselves on their first start, AxGraves
  from its maker's own site. Like all plugins, they run inside the game's container and nowhere else.

## D67. How a server looks
- **The defaults belong to the game's template** (`look:`), and the banners are drawn in code
  (`web/src/look/scenes.ts`). They are original and copy no game's art. A server only stores what someone changed.
- **Any color stays readable.** Buttons and links use the nearest shade with a contrast of 4.5:1 (WCAG AA) on the
  panel's backgrounds, worked out separately for light and dark. A test tries 125 colors in both.
- **Pictures are cut to size in the browser and redrawn on the server** as plain PNG or JPEG, so hidden data such as
  the place a photo was taken is gone, and nothing but a picture can be stored. They live in the database, which
  keeps them with the server when it is copied or deleted.
- **Minecraft's own server list is changed only when ticked,** and the dialog says what it replaces.
- The join page shows the look too. It is the only new thing strangers with the link can see.

## D68. Modpacks
- **Only Modrinth's own format decides.** `.mrpack` files are read by `internal/controller/modpacks`: every file needs a
  checksum, may only come from the hosts the format allows (Modrinth, GitHub, GitLab), and must stay inside the server's
  folder. Links, odd paths, files listed twice and oversized archives refuse the whole pack instead of skipping a file.
- **A pack always gets a new server.** The pack decides the server type and the Minecraft version, so those cannot be
  changed by hand afterwards. Changing them happens by updating the pack.
- **Client mods are left out.** Many packs mark every file as needed on both sides. Only then does the panel ask
  Modrinth what each mod's page says, and it keeps a "client only" mod when a mod that stays needs it.
- **Files the panel owns are never taken from a pack:** operators, whitelist, bans, the licence file and the server
  programs. `server.properties` is taken, and the panel's own keys (port, remote control) are then written over it.
- **Updates compare three versions:** what the old pack brought (checksums in `.hearthkeep/modpack.json`), what is there
  now, and the new pack. What was edited, removed or turned off stays so. A file changed on both sides is shown, and
  keeps the owner's version unless they choose the pack's.
- **An update is the version change of D57:** a backup first, new files prepared next to the old ones, a journal, and
  everything back when a step fails or the power goes out.
- **The memory advice is a guess from the number of mods** (3 GB up to 20 mods, 10 GB above 250). Packs do not state it.
  Too little memory needs a tick; too little disk space refuses.
- **CurseForge is UNVERIFIED.** It follows their public documentation, but was never run with a real key. Files whose
  authors forbid other programs to download them are listed with a link.
- **Quilt packs are refused,** because the panel cannot install Quilt servers.
- The join page links to the exact version. An uploaded pack can be downloaded there by whoever has the link.

## D69. Asking to join, and the public join page
- **The public page is a second web server inside the panel program** (`internal/controller/joinsite`), on its own port
  (8443), off until an admin turns it on. It gets its own small API (`api.NewJoinSite`) that knows no sessions: even an
  admin's cookie means nothing there. It serves one page and only the files the build's manifest lists for that page.
  A path that is not on this short list does not exist, so a mistake in the panel's routes cannot open the panel here.
- **The certificate comes from Let's Encrypt through a text on the DuckDNS name (DNS-01),** with the token the panel
  already has. No port 80 or 443 is needed, and it works before the router lets anyone in. After a failure the panel
  waits 15 minutes, doubling up to a day, to stay within Let's Encrypt's limits.
- **Only the page's own name gets an answer.** Robots that try addresses are refused before they learn the name.
- **Limits:** 128 connections, 16 per visitor; bodies of 8 KB; per visitor 12 name checks and 4 requests before they
  have to wait, and a shared limit so a crowd cannot get this home blocked at Mojang; 20 waiting requests per server.
  IPv6 visitors are counted per network. The limits are separate from the sign-in limits, so nobody can lock the owner
  out through the join page.
- **How to connect is hidden until someone is let in.** A new link shows only the name and look of the server. Links
  made before 2.0 keep showing the address, because friends already use them that way; the switch is on the Join tab.
- **After asking, the browser keeps a random code;** the panel stores only its hash. The code shows that one answer and
  the steps, nothing else, and is worth nothing for other servers. Losing it means asking the owner.
- **Approving writes the whitelist first, then the answer.** If the whitelist fails, the request keeps waiting. While the
  whitelist is off, the panel says that approving keeps nobody out, and asks again.
- **Names are checked with Mojang.** Unknown Java names are refused. GeyserMC does not know every gamertag, so unknown
  ones are let through and marked. Skins are fetched by the panel, never by the visitor's browser, and only from
  Mojang's own texture site.
- **The DuckDNS name in a link reveals the home's internet address.** The page says so. The whitelist is what protects.
- Answering requests and hiding players is a new permission, `friends`. Roles that could change settings or use the
  console got it.

## D70. Leaderboards
- **The numbers come from Minecraft's own files:** `stats` and `advancements` in the world, or `players/stats` and
  `players/advancements` from 26.1 on. They are read every 5 minutes while the server runs and once after it stops, one
  server at a time, and only files that changed. Nothing is installed and no command is sent.
- **How someone died is not in those files,** so falls, lava, drowning, creepers and the void are counted from the
  console. A chat message cannot fake one. Deaths while the panel was off are missing from these boards only.
- **Everything belongs to a season,** starting with season 1, so a later reset keeps the old boards.
- **First times** (Nether, End, dragon, wither, diamonds, elytra) are stored with their date for the memories to come.
- Hidden players are still counted. Only people with the `friends` permission see them. A friend who was let in can hide
  themselves on the join page.
- Bedrock's own server keeps no such files, so it has no boards.

## D71. Why is it lagging?
- **spark measures, the panel explains.** The button records 30 seconds with [spark](https://spark.lucko.me) (GPL-3.0,
  built into Paper since 1.21, a mod on Fabric, Forge and NeoForge) and always saves the profile to a file. spark's own
  default is to upload it; the panel never does that. The raw file can be downloaded.
- **Which method belongs to which part of the game is a data file,** `internal/controller/lag/rules.yaml`, with
  Mojang's own names. Servers before 26.1 that are not Paper use other names; there the panel says it cannot see the
  parts instead of guessing.
- **Three different kinds of slow:** the server (time per tick), the machine (its processor is busy, or the host takes
  time away, read from `/proc/stat`) and a player's connection (ping). Only the first is called server lag.
- **Causes are ranked by their share of the time.** Where nothing stands out, the answer is that the cause is unclear.
- **Buttons only for what can be undone:** a smaller simulation distance, or the memory setting. Nothing is ever removed
  from a world.

## D72. Making the world in advance
- **Chunky** (GPL-3.0) does the work on Paper, Purpur, Fabric, Forge and NeoForge.
- **The estimate is measured, not guessed.** The panel lets Chunky make a small part first and looks at the time and at
  how much the world grew. What was made stays. If there was nothing to measure, it says that the numbers are typical
  ones (11 KB and 1/40 second per piece, Paper 26.4.1 on four cores).
- It refuses to start when less than 2 GB would stay free, and stops when the disk gets that full.
- **Players come first:** it pauses while someone plays and goes on afterwards, and after a restart. The server does not
  fall asleep or stop by itself meanwhile. The panel decides about pausing, not Chunky, so that there is one place to look.
- Chunky asks before it replaces a job. The panel only answers that question right after its own command, so it cannot
  confirm something the owner typed.

## D73. The live map
- **BlueMap** (MIT). It was the only one of the three that ran on Minecraft 26.4.1 in December 2026, and it runs on
  Paper, Fabric, Forge and NeoForge. squaremap is lighter but stopped at 26.3; Dynmap's last release for Paper was from
  January 2025. BlueMap needs more disk and processor time, so it is off by default, draws with one thread at the lowest
  priority and, unless changed, only while nobody plays. The page shows the expected and the real size.
- **BlueMap needs the textures from Minecraft's own program,** which it downloads from Mojang. That is only allowed for
  people who own the game, so the panel asks once.
- **Its website port stays closed.** The panel hands out the files itself, also while the server is off. It never runs
  `sql.php` or any other program from that folder.
- **The map is treated as a stranger.** A plugin with bad intentions can write into the map's folder. So the map runs in
  a sandboxed frame without the panel's origin: it cannot read cookies, call the API or change the page around it. The
  same rule is sent as a header, for when someone opens it outside the frame. Because such a frame has no session,
  its address contains a random ticket that is worth only this map, for 12 hours, and only as long as its owner may
  still see the server.
- **Player positions are filtered by the panel,** not by the browser. Hidden players never leave the server. Only
  players in the world shown are sent.
- **The public link is off by default,** and a new one is made each time it is turned on. It works for whoever can reach
  the panel. It is not part of the public join page, which stays as small as it is.
- **The panel pauses the drawing by freezing the maps,** while the world is made in advance and, if chosen, while somebody
  plays. BlueMap's own `stop` command and `player-render-limit` interrupt it in the middle of a piece. If it was
  reading the world just then, the piece counts as broken and stays empty until somebody changes something there. The
  panel compares what should be with BlueMap's own `pluginState.json` every few seconds, so a missed command is
  repeated, and it remembers which maps it froze, so that a map somebody froze on purpose stays frozen.
- **Every stop pauses the map first** and waits three seconds. BlueMap interrupts the piece it is drawing when the server
  stops and takes that piece for broken.
- **The map shows what is saved,** so new places appear a few minutes after the game saved them. A newly started world
  has nothing on disk for its middle until then; our own test took that for a hole in the map.
- The lag check also works while the world is made in advance or the map is drawn, because either can be the reason, and
  says so.

## D74. The right build of a plugin
- Many authors upload one build per server type, minutes apart. The panel used to take whatever came last, which gave
  Paper servers BlueMap's Spigot build. Builds uploaded within an hour now count as one release, and the one made for
  the server's own type wins.

## D75. The race weekend builder
- **One plan for both games, one list of options per game.** The panel keeps a weekend as track, cars or grid, and named
  values. `internal/controller/racing/fields.go` says which values each game has and where they go in its files, so the
  page only shows what the game supports. Clouds and rain exist for Assetto Corsa Competizione, for example, while
  Assetto Corsa has weather types.
- **Only the known keys are written.** Everything else in the files stays as it was, including what the panel does not
  know. The review shows the files before anything changes, with passwords hidden.
- **What can be raced comes from the server.** Assetto Corsa: the cars and tracks in its `content` folder, and the number
  of pits from the track's `ui_track.json`. More cars than pits is an error, because those cars could not join. Assetto Corsa
  Competizione has no content folder; its lists come from Kunos' server handbook.
- **A running server is never interrupted by surprise.** Both games read these files only when they start, so using a
  weekend needs a restart. The panel refuses it unless the restart is confirmed, which also needs the right to restart the server.
- Tested on a real AssettoServer: the grid, the session lengths and the track it reports afterwards are the chosen ones.
  Assetto Corsa's own server and the Competizione server need a Steam account that owns the game, so their files are tested
  but not the servers.

## D76. Results and championships
- **The original result is never changed.** Disqualifications and time penalties are stored next to it, with a reason and
  who gave them, and can be taken back. Places and championship points are worked out anew each time they are shown. So
  a correction made weeks later is right everywhere, and there is no second copy that could disagree.
- **Result files are read by the panel after each session,** each one once. A file that is still being written is tried
  again; one that stays broken is listed with the reason and does not stop the others. AssettoServer writes no result
  files, so there they can only be added by hand.
- **Which laps count:** Assetto Corsa's best laps leave out laps with a cut, as the game itself does. Assetto Corsa
  Competizione marks each lap as valid or not.
- **Drivers are known by their Steam ID.** The panel cannot check who owns one. People can say that a driver nobody has
  claimed is themselves, and only an admin can change that for others.
- **Dropped races** are each driver's worst ones, a missed race or a disqualification included. Nothing is dropped until
  more races have been driven than may be dropped, so that the table is not empty at the start.
- **A new permission, `racing`.** Existing roles that may change settings get it. Seeing results only needs access to
  the server.
- **Real Assetto Corsa files are used in the tests** (MIT, names replaced). No real Competizione result was available, so
  that sample is made by hand from published sources and marked UNVERIFIED.

## D77. A new season
- **The old world is the last thing to go.** Stop, pack, check, move aside, finish: each step is written to the database
  before it starts. The archive is compared with the world byte by byte and flushed to disk before anything is moved.
  Until the move is complete, any problem, a power cut included, puts everything back at the next start of the panel;
  after it, the panel finishes the change. Tests cut the power at every step, also during the undoing.
- **What does not come along goes into the archive,** so a wrong choice loses nothing. The drawn map is the exception: it
  can be drawn again.
- **Some things never start over:** the memory, online mode and the whitelist switches, because a reset there could stop
  the server from starting or open it to strangers. Permissions, keys, linked accounts and downloaded heads
  (LuckPerms, Geyser, Floodgate, HeadDB) belong to the server and not to a world, so they stay too.
- **What counts as a plugin's data** is decided by the usual names: folders such as `data` or `claims` and database files.
  A plugin that saves its data under another name keeps it; the confirmation lists exactly what will leave.
- **Inventories are handed back at the new spawn.** The player files keep items, levels and ender chests but lose every
  place in the old world, or people would appear inside a mountain. This happens when the new world is ready.
- **The archives are part of a season, not backups.** Backups leave them out, and restoring a backup does not remove them.
  Restoring a backup from an earlier season brings back that world, but the season number does not go back.
- **A new permission, `seasons`.** Existing roles that may manage a server and change its settings get it.

## D78. Memories and the year together
- **Every moment has a key,** such as "first dragon of season 2", so it is told once however often the panel looks. A
  deleted one stays deleted.
- **Only moments with a known day are told.** Hours played before the panel started counting have none.
- **Worth telling:** first visit to the Nether and End and first Ender Dragon and Wither of each season; 24, 100, 250, 500,
  1000, 2500 and 5000 hours; new players; won races with at least two drivers; championship titles; ended seasons.
- **Photos are made new, not copied.** The panel reads a JPEG, PNG or WebP of up to 15 MB and 50 megapixels, turns it
  upright, makes it at most 1600 pixels wide and saves the pixels as a new JPEG. So the place, the camera and anything
  hidden in the file are gone. All photos together may take 1 GB. Pictures are read one at a time to save memory.
- **Players who are hidden from the leaderboards** do not appear in found moments or in the recap.
- **People change their own memories; those who manage the server change any** and can hide them. A new permission,
  `memories`, lets people add some; every existing role that can see a server gets it.
- **The recap is counted when it is opened,** from the difference between the numbers at the start of the year, or at the
  first count after it, and the latest ones. Nothing leaves the machine.
- Memories belong to their server and are deleted with it. The question before deleting a server says so.

## D79. Offline crop growth: count the missed ticks, let the game grow
- **Our own plugin.** Keep Me Growing was looked at first: it uses fixed times instead of the game's chances, ages animals
  and speeds up farms while players are near. The owner chose to build one.
- **The plugin only works out how many random ticks a plant missed** and then gives it real ones. Light, water, space,
  Paper's growth settings and land protection are decided by the game itself, and new rules need no change here.
- **The time is saved inside the chunk,** so it is written together with the plants. While a field is awake, up to 30
  seconds are claimed in advance; a crash can lose that much but never gives the same time twice.
- **Minecraft 1.21.5 or newer.** Up to 1.21.4 a loaded area without a player near gets no random ticks, so the plugin would
  count time as grown that was not. This came out in the test on a real server.
- **Work is spread out:** looking for plants happens beside the game, growing takes at most 2 ms of each tick.
- Saplings, animals, furnaces, hoppers and spawning are left out, as the brief asks.
- The maths and one example per plant are in `crop-growth.md`. `make test-e2e-crops` compares them with real fields on the
  oldest, a middle and the newest version, and with a server that crashes.

## D80. The plugin comes with the panel
- **Built with the package and put on a server by a switch** on the Game rules page. `make deb` stops without it, so a
  release cannot miss it by accident.
- **Its own settings file is the only place its settings are kept.** Backups, copies and changes by hand all work, and the
  panel needs no table for it.
- **A newer panel replaces the plugin at the next start,** never on a running server.
- **Permission: `gamerules`.** The switch can only add or remove this one file, which the panel brings itself, so it does
  not need the right to change files.
- When a server goes back below 1.21.5, the version check turns the plugin off and says so.

## D81. A hearth that moves without keeping the phone busy
- **Every part that moves is a layer of its own:** snow, steam, dust, the cat's tail, the flicker on the walls. Inside one
  drawing the browser painted the whole room again for each of them. On a phone profile slowed down four times the page was
  busy 97 % of the time; without the fire itself it is now 28 %, at 60 pictures a second. The test machine has no graphics
  chip, so the fire's own cost on a real phone is not measured; it draws 260 by 220 points, 30 times a second at most.
- **Everything stops in a hidden tab,** and stands still when the device asks for less motion.
- **A server's card warms up and settles by a CSS transition on its state.** Nothing waits for it, and the state is always
  written next to it.
- **Sounds are made by the browser from numbers** (`web/src/lib/sounds.ts`): nothing is recorded or taken from elsewhere, so
  the project's own licence covers them. They are off until turned on, kept per device, and have a volume. The crackle
  plays only on the home page. After more than 30 seconds without news a change makes no sound, because it is old by then.

## D82. The first-run tour looks things up
- **No step can be ticked off by hand,** also not through the API. The panel looks: does Docker answer and is there disk
  space, is a server installed, has anyone played on it, did the last connection check go well, can the link be opened by
  the friends it is for. A step can only be skipped.
- **Connecting counts when a website reached the server from the internet,** or when friends use Tailscale and this machine
  is on it. For games no website can test, everything before that has to be right, and the tour says that the last proof is
  a friend joining.
- **It is kept per account, in the database,** so it goes on from another device. Accounts from before the update have no
  tour; **Your account** starts it for anyone.
- **Friends get a short look around instead,** made from what they are really allowed to do. They learn nothing about the
  machine.

## D83. Replacing the signing key
- **Panels can trust two keys for a while.** The first key in `signing.pub` signs releases, the second is the next one. A
  release signed with the old key teaches panels the new one; only then does the new one sign. So nobody has to reinstall,
  except those who skipped that release. CONTRIBUTING.md has the steps.
- **The release workflow accepts only the first key,** so that a secret replaced too early stops the release instead of
  publishing one that no panel can install.
- **Until the old key is removed, it still counts.** Whoever has it and can also publish on GitHub could make an update that
  panels accept. The second release should therefore follow soon.

## D84. Half a join link gets an answer
- The public join page answers `/` and `/join` with a page saying that the end of the link is missing. The owner took the bare
  "404 page not found" for a fault. It still answers with status 404, asks nothing and names no server. A stranger can now
  tell from the front page that this is Hearthkeep, which its files already showed.

## D85. A second copy of every backup, on a USB disk
- **The owner chose a USB disk** over another computer or online storage. The copying code only knows a folder, so another
  place can be added later.
- **Preparing the disk is a command for root, not a button.** Erasing a disk is the most dangerous thing in Hearthkeep, so
  the root helper gets no job for it. The command shows only disks that nothing uses (lsblk, and the kernel must agree to
  open them exclusively), asks for the words `erase sdb`, and looks again before it starts. A disk it prepared before is
  connected without erasing.
- **Nothing is ever written to the system disk by mistake.** The mount point belongs to root, and the panel copies only when
  it is really another file system than the folder above it.
- **systemd mounts the disk when it appears.** The mount unit is wanted by the device, not by the start of the machine, so a
  missing disk delays nothing. The service's sandbox allows the path if it exists; mounts reach the running service, so it
  needs no restart (tested on Debian 12 and 13).
- **A copy counts when it was read back.** The checksum of the backup is compared before and after, past the page cache, and
  the file gets its name only then. A power cut leaves a `.part` file, which is never taken for a copy and which
  the next try replaces.
- **A full disk stops copying** instead of deleting more than the rule says. Problems are told once, after 10 minutes for a
  missing disk, so that unplugging it for a moment is no alarm.
- **The disk is not encrypted.** A password that someone needs in the worst moment, and may have lost by then, is the bigger
  risk here. The page and the guide say that whoever holds the disk can read it.

## D86. Bringing servers back from the disk
- Next to each copy is a small file with the server's name, game, settings, ports and version. Settings can
  include a password that players need, as the backup itself does. A new panel makes the server again from it, under the same
  ID, so that its copies belong to it again.
- **The files are unpacked before the game is installed,** and a failed try can be repeated: until it worked, the server
  remembers which copy it comes from and never becomes an empty one.
- **What the disk says is not trusted.** IDs and settings are checked like those of a new server, links on the disk are not
  listed as copies, and archives go through the same safe unpacking as restores.
- People, access, schedules and statistics are not on the disk. The panel's database holds password hashes and secrets that
  only its own key can read.

## D87. Messages go to Discord through a webhook
- **A webhook needs no bot and no account,** and it can only write. The link is a secret: stored encrypted, never returned
  or logged, and only accepted for Discord's own addresses, so it cannot make the panel call something on the home network.
- **Three kinds,** each with a switch: join requests, crashes, and backups that go wrong. They come from the audit log, so
  there is one place that says what happened. Messages of the same few seconds become one.
- **Player names are shown as plain text** and can mention nobody. Join links and addresses are never in a message, because
  everyone in the channel can read it.
- When Discord cannot be reached, a message is tried a few times and then dropped; the page says so.

## D88. Pages in groups, one place for each thing
- **Two short rows instead of one long one.** A server had up to 18 tabs, and about 11 fit on a computer. Six groups fit on a
  phone. A group opens its first page; a group with one page (for people with few permissions) has that page's name.
- **No address changed.** Every page kept its URL, so bookmarks, the quick search and links in messages still work.
- **"Panel settings" and "Settings"** are two names on purpose: the first is about Hearthkeep, the second about one server.
- **Folding settings is only about looks.** `advanced: true` in a template hides nothing from the API, presets or the quick
  search, which opens the fold.
- **Words for technical errors** come from `internal/trouble`, by reading the text: errors of the agent arrive as text. It
  only knows what people meet often (a website that cannot be reached or has trouble, a full disk). Everything else is
  shown as before, so no detail gets lost.

## D89. Memory and CPU every second
- **Docker already measured every second;** the panel read it every 5 seconds and the page asked every 5 seconds. The panel
  now reads every second. The graphs still get a point every 5 seconds (D24), so nothing more is stored.
- **One small request for all servers,** `GET /usage`, instead of loading whole servers more often. It reads only memory,
  apart from checking who is asking, and pauses while the page is in the background.
- **Old numbers never look live.** A reading older than 10 seconds is left out, and the page then says so.
- **Minecraft's number hardly falls, and the page says why.** Java gets its full memory from the start (`-Xms` equals
  `-Xmx`) and keeps what it has used. What the world really needs inside that would take a tool in the game.

## D90. The panel in a container
- **One program, two ways to install it.** The image holds the same binary as the package, so there is no second version to
  look after. `HEARTHKEEP_CONTAINER=1` in the image switches on what differs (`internal/container`).
- **It starts as root for a moment.** It hands new folders to the panel's user, joins the group of the Docker socket, and
  starts itself again as that user, with only the right to use ports below 1024. `docker compose exec` goes the same way.
  The user is the owner of the data folder, so an existing `/var/lib/hearthkeep` can be used as it is.
- **Host networking is required.** The panel talks to servers by their container address, to the router and to the home
  network, and Bedrock and sleeping servers use the host's ports. So Docker Desktop is not supported.
- **Game folders are given to Docker by their path on the host.** The panel looks up its own mounts for that. Without a
  folder for the data it refuses to start: the worlds would vanish with the container.
- **"Update now" uses the same steps as the package** (`internal/helper`), with another idea of "install". The signed
  `checksums.txt` covers a small file with the image's digest. A second container, of the version that runs now, stops the
  panel, copies the database, puts a container of the new image in its place with the same settings, and watches it. The old
  container is kept until then and comes back when something is wrong. After a power cut Docker starts the updater again,
  and it goes back.
- **`docker compose pull` does not check our signature,** only GitHub's registry. "Update now" does.
- **Nothing in the container can change the host's firewall, Tailscale or disks.** That would take `--privileged`. The pages
  show commands instead.
- **The Docker socket gives full control of the machine,** exactly as with the package. A container is not a wall here, and
  the guide says so.

## D91. Compressed memory
- **Swap space that stays in memory (zram).** Games had no swap at all, and still have none unless this is on: swap on a
  disk makes a game freeze. zram only costs processor time.
- **Two steps, both by the owner.** The machine is set up in the terminal, like the backup disk (D85), or since 2.6.0 in the panel
  (D92). Then each server has its own switch, off by default.
- **Only for ARK.** Java reads through all of its memory when it cleans up, so for Minecraft it would only cost time.
- **How much.** The space is half the machine's memory. A server may put away up to half of its limit on top of it. The check
  before a start counts on memory shrinking to half, and on no more than a quarter of what the server needs.
- **Someone else's zram is used and left alone.** `--remove` only turns off what our command made.
- **UNVERIFIED with ARK.** Nobody has measured how well its memory compresses. The page shows it for the machine.

## D92. Compressed memory as a setting
- **The root helper gets one more job,** because the owner asked for a setting instead of a command. This widens the list of
  D56, D58 and D63: updates, firewall, Tailscale, and now compressed memory.
- **On or off, nothing else.** The helper takes one yes or no and starts or stops `hearthkeep-zram.service`. Size, device and
  compression are fixed in that service. A hijacked panel could switch it, which costs speed and gives no access.
- **Admins only, and in the audit log.**
- **Not off under a running game.** Its put-away memory would have to fit at once, and Linux could end the game. The panel
  refuses while a server of a game that may use it runs, whatever that server's switch says now.
- **Off is checked, not assumed.** systemd reports a stopped service even when Linux could not take the memory back. The
  helper reads the machine again and puts the service back in that case.

## D93. The timber frame and the lanterns

- The palette did not change. What changed is where it is used: the dark set of colors, which was only the night theme, now
  also colors the menu, the phone header and the words under the fireplace by day. A `.timber` class sets the same variables
  for what is inside it, so no component knows about it. The browser's own bar on a phone has the frame's color in both themes.
- A server's state is shown by the lantern it already had on the mantelpiece, with the word next to it, so color and light
  are never the only sign. It stands still when the device asks for less motion.
- Text is set in Cabin (OFL 1.1, `@fontsource-variable/cabin`), under the headings in Young Serif. Both are served by the
  panel. The browser only downloads the alphabet a page needs.
- Rows of settings switch to two columns by the width of their own box (a container query), not of the screen, so the same
  form also works in a narrow card.
- `GET /templates` returns each game's default look, so the list of games shows the pictures its servers will have.
- The sign-in, set-up and invitation pages show the room without servers or friends: nobody who is not signed in learns
  anything from it. The public join page keeps its own small bundle and does not load the room.

## D94. ARK: Survival Evolved, and ports that follow another

- The old ARK is its own template next to Survival Ascended: another Steam app, another kind of server (Linux, no Proton),
  other maps, and players of one cannot join the other.
- The game always opens the number after its game port and has no option for it. A template port can now say
  `follows: <port>`. The panel hands out and checks both numbers together, shows the second one, and does not let anyone
  choose it. A clash is reported under the port people can change.
- The join steps give Steam's server list port, because that is what Steam's favorites ask for.
- The game deletes `GameUserSettings.ini` unless it holds `Version=5`, so the panel always writes that line. A real run showed
  it; without it the name, the password and the admin password were lost.
- No mods yet: the game downloads them with a 32-bit SteamCMD inside its own container. That works with the `socketcall`
  system call allowed, which games do not get here. Installing them from the outside, like other downloads, is the better way.
- `make test-e2e-ark` installs and runs the real server. It downloads 22 GB, so CI does not run it.

## D95. Hearthkeep's own firewall block
- **One nftables table that can only close.** `inet hearthkeep` belongs to Hearthkeep alone. A packet has to pass every table,
  so nothing here can open what the owner, ufw or Docker closed, and no rule of theirs is ever touched. The whole table is
  replaced in one step: there is no moment with half of it, and a mistake changes nothing.
- **The root helper gets one more job:** write this table. It takes switches and the names of game networks, no free text. The
  read-only checks planned for it turned out not to need root, so it did not get those.
- **The fence** drops what game networks send to private addresses, to the machine itself and to each other. Port 53 stays open,
  since name lookups on many home networks go to the router. Game networks are now called `hkg-<server>`, so a new server is
  fenced before the panel knows it; networks from before 3.0 are listed by name.
- **All servers, existing ones too** (owner's decision), with an exception per server. Bedrock uses the host's network and
  cannot be fenced. The page says so instead of showing green.
- **The panel's door has two locks:** the firewall and the panel itself, for the web page and for SFTP. Either one works alone.
- **"Home" is every private range, Tailscale's range and the machine's own networks.** The router's own address counts as a
  stranger: some routers put it on every visitor from outside, and then it is all that can be seen. For Close the gates, which
  also covers game ports, the router's hardware address will be used as well.
- **Closing is tried for a minute.** The nftables set entry has a timeout, so Linux itself opens the door again when nobody
  confirms, even when the panel and the helper have crashed. A trial is never saved. The confirmation arriving is the proof
  that the owner still gets in.
- **Existing installations are not closed by the update.** New ones close when the first account is made: by then it is known
  that the owner connects from home and would not be locked out. Until then the setup token guards the panel. It stays open when
  the owner comes from outside, when the machine is on the internet itself, when visitors all carry the router's address (a
  virtual machine behind another computer), and with Let's Encrypt. `sudo hearthkeep open-panel` is the way back in.
- **At start-up** the saved rules load before the network is up, with the networks remembered from last time.

## D96. One-job containers for the Docker install
- **No helper that keeps running.** The panel starts a container from its own image for one job and removes it. Only the firewall
  job has a right at all (`NET_ADMIN`); none gets the Docker socket or the panel's folders. Nothing in `compose.yaml` changes,
  so existing installations get the fence with an ordinary update, and helper and panel are always the same version.
- The rules live in the kernel until the machine restarts. Then Docker starts the panel, which loads them before it starts any
  game server.
- Two more jobs only look: one sees the machine's control groups, to name the programs behind open ports; the other reads the
  machine's own list of packages. On a machine without apt the page says it cannot know.

## D97. The safety check
- **Facts first, then a judge.** `safety.Judge` is a pure function from facts to answers, so every rule has a plain test. The
  server sends codes; the words are in the web app.
- **Unknown never counts as good.** A check that could not run is grey, says why, and keeps the page's overall result from
  being green.
- **What is really open comes from the kernel** (netlink), joined with Docker's own list. ufw's list is not asked: Docker goes
  past it.
- **The internet's view needs a click,** because check-host.net publishes every test. A result counts for seven days.
- **Fixes only where they can be undone:** the door, the fence, the whitelist and a forwarding Hearthkeep made. Online mode has no
  button: it gives every player a new identity, and they would seem to lose their items.
- **"More access than they use" needs 30 days** of recording and 60 days without use. Use is stored once a day per person and
  permission, for nothing else.

## D98. Fixes from the security review of 2.7.0
- **Files made by a game are opened without waiting and only when they are ordinary files,** checked on the opened file. A named
  pipe could hang the reader before.
- **2 GiB of the disk stay free.** Uploads, downloads and unpacking stop there, so the panel's own database can always write.
- **Making an admin, resetting someone's password or two-step login asks for your own password again.** Turning off your own
  two-step login asks for a code.
- **Connections are limited** per visitor and in time. The sign-in limit counts an IPv6 home (/64) as one visitor, and repeated
  failed sign-ins become one line in the log with a count.

## D99. Recording for smart memory
- **Java says how much it really uses** after each cleaning, on its own output. The panel adds `-Xlog:gc` (Java 9 and newer) or
  `-verbose:gc` (Java 8) to the start command, reads those lines and keeps them out of the console. It starts with a server's next restart.
- **Other games:** what the processes hold, without the file cache.
- Ten-minute pieces are kept for a month, days for 400 days. A fingerprint of version, mods, map and view distance marks when
  learning has to start again. Nothing uses the numbers yet; suggestions come in 3.2.
- **The exact image of every run is recorded** (its digest). Move house needs it to fetch the same one.

## D100. playit.gg as the way in for friends
- **One interface, one provider.** `tunnels.Provider` is all the panel knows about; playit.gg sits behind it. Another company can
  be added without touching the pages.
- **Linking uses playit.gg's own approval page** (the same calls as their program): the panel makes a code, the owner approves it on
  playit.gg, the panel fetches a key. The code can fetch the key, so it is treated as a secret. No password is ever asked. The
  shorter link in playit.gg's add-on for another panel belongs to that panel, so it isn't borrowed.
- **Sources:** playit.gg's API description and program (2.1.1) and their open add-on for AMP, read in December 2026. They describe
  "create a tunnel" in two ways. The newer goes first; the other only when playit.gg says it could not read the question.
- **What a tunnel may reach is decided twice:** by the template (`tunnel:` on public ports) and by the machine's firewall, which lets
  the program reach the switched-on ports only. A tunnel pointed somewhere else on playit.gg's site ends at that firewall, and
  the panel points it back.
- **The program** is playit.gg's official image by digest, without rights, read-only, on a network of its own. It runs only while a
  server uses it. The firewall goes up first; without it, the program does not start.
- **Tunnels carry a mark in their name** (`hk-<server>-<port>`), so one that was made while the panel was cut off is found again,
  and other tunnels in the account are never touched.
- **Link codes have 20 characters** (80 random bits): playit.gg's page refuses longer ones.
- **Ordinary tunnels name the game,** as playit.gg's own add-on does. Before that, ordinary UDP stayed silent in the real test; the exact reason was not logged.
- **Switching off never needs a stopped server,** even when the game then has to restart before anyone can join directly.
- **Limits come from playit.gg's answers,** not from a number in the panel: their pages contradict each other.

## D101. One address for everybody
- Address bans are refused for a server behind a tunnel, in the panel's console too, unless real addresses are passed on.
- Paper's and Purpur's `connection-throttle` is off while everybody shares an address.
- **Real addresses are a switch, off by default** (PROXY protocol, `proxies.proxy-protocol`): Paper then refuses every direct join, also at
  home. Tested with a real server: banning one real address keeps out only that player.
- **Bedrock players on a Java server** go through Geyser's own sign-in for this kind of tunnel, which ends direct Bedrock joins.
  So that is a switch too.
- **ARK tells players its port,** so the server moves to the port playit.gg gave, at its next start.

## D102. Close the gates
- **The firewall is the part that counts.** It refuses strangers on all game ports, the join page and the panel, whatever the router does, and cuts off
  connections that are already open. It is saved first, so a crash or a restart half-way leaves the gates closed.
- **A stranger is told apart by address and by the router's hardware address.** Some routers put their own address on every
  visitor. Tested with both kinds.
- The other steps (playit.gg, the router, the join page) are tried all, each with its own result. One that fails doesn't stop the rest.
- **What was on is remembered as switches, not copied:** the gates lie on top of them. Opening the gates takes that layer away, so
  it brings back exactly what was on, and changes made in between count.
- **The panel is not closed to its only admin.** If the one who clicks comes from outside, that step is skipped and says so.

## D103. "Closed" only when a website could test it
A port counts as closed when the server is running, a website can test that kind of port, and it did not get in. UDP ports, a
server that is off and a website that does not answer are all "can't tell".

## D104. Memory advice: what counts as need
- **Java says it itself.** Its lowest use after a clean-up is the need; what a Java server holds on to says nothing. Measured
  with real Paper servers: that number is about the same with 1, 1.5 or 4 GB, while the memory they hold differs by gigabytes.
- **Half as much again, at least 512 MB more.** Measured with Temurin 25: with 1.2 times the need Java stood still 16% of
  the time, with 1.4 times 3%, and more hardly helps. `docs/memory.md` has the formula and examples, and the examples are tests.
- **Only Java gets "lower it".** Other games take what they need, so their setting is only a ceiling. Lowering it frees nothing
  and can only cause a crash. ARK gets advice on when to run it.
- **Too little needs less proof than too much.** Running out of memory counts at once, other signs when they come back. Lowering
  takes a week, ten hours of play and the usual number of players, and never goes below half in one step.
- Nothing is changed by itself. Following, undoing and "keep it" are kept in `memory_choices`, so a refused suggestion stays away
  for a month and one that went wrong leads to "go back". A permission of its own, **Memory advice**, goes to roles that may change settings.

## D105. One answer to "does it fit?"
The shelf and the check before a start use the same function (`internal/controller/shelf`), with the same numbers. A test compares
them for every combination. A server counts for what it was seen to need, or for its limit while that is not known. The machine's
own use is measured, not guessed, plus 512 MB that stays free. What Proxmox and other virtual machines use cannot be seen from
inside, and the page says so.
