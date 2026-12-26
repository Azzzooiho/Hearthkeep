# REST API

The web UI uses only the versioned REST API under `/api/v1`, so anything the UI does can be
scripted.

- OpenAPI 3.1 document: `GET /api/v1/openapi.json` on a running panel, also committed as
  [`docs/api/openapi.json`](api/openapi.json) and printed by `hearthkeep openapi`.
- Errors use RFC 9457 problem details (`application/problem+json`).

The panel does not serve an interactive docs page itself: those viewers load scripts from
CDNs, which the panel's Content Security Policy forbids. Open the JSON in any OpenAPI viewer
instead (e.g. Swagger Editor, Scalar, or your IDE).

## Authentication

Browser clients sign in with `POST /api/v1/auth/login` and receive an `hk_session` cookie plus a
`csrfToken`. Every `POST`, `PUT`, `PATCH` and `DELETE` must send that token in the
`X-CSRF-Token` header and use a JSON body.

```bash
curl -c jar -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"…"}' http://panel:8420/api/v1/auth/login
# → {"user":{…},"csrfToken":"…","version":"…"}
curl -b jar http://panel:8420/api/v1/host
```

Accounts with two-step login add `"code"` to the login body. Without it the panel answers `401`
with an error whose `location` is `body.code`; send the same request again with the 6-digit
code or a recovery code. Personal API tokens for scripts are planned for a later release.

| Method and path | What it does |
|---|---|
| `GET /auth/two-factor` | Whether two-step login is on for you, whether it is required, recovery codes left |
| `POST /auth/two-factor/setup` `{password}` | Start: returns the secret, an `otpauth://` URI and a QR code image |
| `POST /auth/two-factor/enable` `{code}` | Finish with a code from the app; returns 10 recovery codes (shown once) |
| `POST /auth/two-factor/recovery-codes` | Replace the recovery codes |
| `POST /auth/two-factor/disable` `{password}` | Turn it off (`409` when the policy requires it) |
| `DELETE /users/{userId}/two-factor` | Admin: turn it off for someone who lost their phone (signs them out) |
| `GET`, `PUT /security` `{requireTwoFactor: off\|admins\|everyone}` | Admin: who must use it |
| `GET /tour` | How far you are in the first-run tour. Admins get the six steps, looked up on the spot |
| `PUT /tour` | `{"open": false}` leaves it, `{"replay": true}` starts over, `{"skipped": ["play"]}` skips steps. Steps cannot be marked as done |
| `GET /audit?username=&action=&before=&limit=` | Admin: activity log, newest first; `action` ending in `.` matches a prefix; page with `next` |
| `GET /system/update` | Admin: running version, newest release and its notes, settings, and progress of the last update |
| `POST /system/update/check` | Admin: look for a newer release now |
| `PUT /system/update/preferences` `{auto, beta}` | Admin: install at 4 AM by itself; offer test versions |
| `GET /network`, `PUT /network` `{publicLookup}` | Admin: public address and DuckDNS state; allow looking up the public address |
| `PUT /network/duckdns` `{name, token}` | Admin: set up DuckDNS and try it. The token is never returned; an empty name turns it off |
| `POST /network/duckdns/update` | Admin: update DuckDNS now |
| `POST /system/update/install` `{version}` | Admin: install the offered version (`409` while a backup or installation runs) |

## Game servers

Each endpoint needs a permission on the server (see [Users and permissions](#users-and-permissions));
administrators have all of them. A server you cannot see answers `404`; one you can see but not
change answers `403`. The OpenAPI document lists every field, and `GET /instances/{id}` returns
your `permissions` on that server.

| Method and path | What it does |
|---|---|
| `GET /templates`, `GET /templates/{id}/versions?flavor=` | Available games, and the versions a server type offers (newest first), with what `latest` means today |
| `GET /templates/{id}/ports` | The ports a new server would get now, and why if they are not the standard ones |
| `GET /templates/{id}/versions/{version}?flavor=` | The exact build and Java version one version installs |
| `GET /instances`, `POST /instances` | List servers; create one (installing starts at once) |
| `GET`, `PATCH`, `DELETE /instances/{id}` | Read; change name, autostart, `restartOnCrash`, `stopWhenEmpty` (minutes), `wakeOnJoin` or `compressedMemory` (ARK); delete with all files |
| `POST /instances/{id}/actions/{action}` | `start`, `stop`, `restart`, `kill`, `install` (also updates). When memory is short, `409` with a detail at `memory` and one at `memory.stop` per running server; admins can add `?force=true` |
| `POST`, `DELETE /instances/{id}/countdown` `{minutes}` | Warn players and then restart; cancel it |
| `GET /instances/{id}/resources` | Memory limit, the last run's peak use, and size on disk |
| `GET /instances/{id}/version-check?version=&flavor=` | What changing the version does to plugins and worlds; changes nothing |
| `POST /instances/{id}/version` `{version, flavor, confirm, acceptDowngrade}` | Change the version as the check described; `409` if the check is out of date |
| `POST /instances/{id}/clone` | Copy a stopped server with all files, on new ports |
| `GET`, `PUT /instances/{id}/settings` | Setting values, read from the config files; `PUT` sends only changed keys |
| `PUT /instances/{id}/ports` | Change host ports (server stopped) |
| `GET /instances/{id}/network` | Ports (and the game's standard ones), addresses for players at home, over the internet and over Tailscale, and the state of automatic port opening |
| `POST /instances/{id}/network/check` `{outside}` | Find out why players cannot connect; stops at the first problem. `outside: true` lets a website test the port. One check at a time (`409`) |
| `PUT /instances/{id}/network/forwarding` `{enabled}` | Admin: open the public ports on the home router and keep them open, or close them |
| `POST /instances/{id}/network/firewall` | Admin: open the public ports in this machine's firewall (ufw) |
| `GET /instances/{id}/players` | Online players over RCON |
| `GET /instances/{id}/metrics?range=1h` | CPU, memory and players: 5-second samples for the last 10 minutes, then per minute (up to 24 h) or per hour |
| `GET /usage` | CPU and memory of every running server you may see, measured every second |
| `POST /instances/{id}/command` | Send one console command |

Conflicts (the server is busy, running, or a port is taken) return `409`; invalid settings return
`422` with one error per field in `errors[].location`, e.g. `body.settings.memory`.

### Activity, search and maintenance

| Endpoint | Needs | What it does |
|---|---|---|
| `GET /activity?instance=&before=&limit=` | Signed in | What happened on servers you can see, newest first; page with `next` |
| `GET /search/files?q=…` | Signed in | Files by part of their name, on servers where you have `files.read` |
| `GET /system/maintenance` | Signed in | Whether the whole panel is in maintenance mode |
| `PUT /system/maintenance` | Admin | `{"on": true}` for all servers |
| `PUT /instances/{id}/maintenance` | Admin | `{"on": true}` for one server |

In maintenance mode, starting or restarting answers 409 unless an admin asks.

### Files

All paths are relative to the server's data directory. A path that would leave it, through `..`
or a symbolic link, is refused; symbolic links are listed but never followed.

| Method and path | What it does |
|---|---|
| `GET /instances/{id}/files?path=` | List a directory |
| `GET`, `PUT /instances/{id}/files/text?path=` | Read or write a UTF-8 text file up to 4 MiB. Send back the `hash` you read to get `409` if the file changed meanwhile |
| `GET /instances/{id}/files/download?path=` | Download a file |
| `PUT /instances/{id}/files/upload?path=&offset=&final=` | Upload in chunks (see below) |
| `POST /instances/{id}/files/mkdir`, `move`, `delete` | Folders, rename/move, delete (recursive) |
| `POST /instances/{id}/files/extract`, `compress` | Unpack `.zip`, `.jar`, `.mrpack`, `.tar`, `.tar.gz`; create a `.zip` |

Uploads are the one exception to "JSON bodies only": the body is raw bytes with
`Content-Type: application/octet-stream`, at most 8 MiB per request, still with the
`X-CSRF-Token` header. Send chunks in order with `offset` set to the bytes sent so far and
`final=true` on the last one. The file appears under its name only after the last chunk.

```bash
split -b 4M world.zip part.
offset=0
for p in part.*; do
  final=false; [ "$p" = "$(ls part.* | tail -1)" ] && final=true
  curl -b jar -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/octet-stream' \
    -X PUT --data-binary @"$p" \
    "http://panel:8420/api/v1/instances/$ID/files/upload?path=world.zip&offset=$offset&final=$final"
  offset=$((offset + $(stat -c %s "$p")))
done
```

### File history and worlds

| Route | Permission | |
|---|---|---|
| `GET /instances/{id}/history?path=…` | `files.read` ¹ | Versions of a text file, newest first |
| `GET /instances/{id}/history/{version}` | `files.read` ¹ | What a version changed; passwords are hidden |
| `POST /instances/{id}/history/{version}/restore` | `files.write` ¹ | Put the file back to that version |
| `GET /instances/{id}/worlds` | `files.read` | Worlds, for templates with `features.worlds` |
| `GET /instances/{id}/worlds/download?folder=…` | `files.read` | A .zip (Java) or .mcworld (Bedrock) |
| `PUT /instances/{id}/worlds/upload?name=…&offset=0&final=true` | `files.write` | Send a world in chunks, like file uploads |
| `POST /instances/{id}/worlds/check` | `files.write` | `{"name": "…"}`; unpacks the upload and lists the worlds in it |
| `POST /instances/{id}/worlds/import` | `files.write`, `settings` | `{"folder": "…", "acceptNewer": false}`; adds one and uses it. 409 if it is from a newer version |
| `DELETE /instances/{id}/worlds/upload` | `files.write` | Drop the upload |

¹ For the files of the settings form, `settings` is enough.

### Presets

| Route | Permission | |
|---|---|---|
| `GET /presets` | `instances.create` | Saved presets of all games |
| `POST /instances/{id}/presets` | `settings` | `{"name": "…", "replace": false}`; 409 if the name is taken |
| `DELETE /presets/{id}` | Its author, or an admin | |

### Console WebSocket

`GET /api/v1/instances/{id}/console` upgrades to a WebSocket. It needs a session cookie with the
`console.read` permission (sending commands needs `console.write`) and an `Origin` header from the panel's own address (browsers send it; other sites are
refused).

The server sends JSON messages:

```json
{"type": "lines", "lines": [{"t": 1766130000000, "s": "stdout", "x": "Done (2.4s)! For help, type \"help\""}]}
{"type": "instance", "instance": { "id": "…", "state": "running", "…": "…" }}
{"type": "error", "message": "…"}
```

- `t` is Unix milliseconds. `s` is `stdout`, `stderr`, `stdin` (a command sent from the panel)
  or `panel` (a message from the panel itself, such as install progress).
- The first `lines` message after connecting replays recent history (up to 1000 lines); on a
  reconnect, replace what you show rather than appending.
- `instance` is sent whenever the server's state changes.

The client sends:

```json
{"type": "command", "line": "say Hello"}
```

Commands go to the game's console (or over RCON, depending on the template) and appear back as a
`stdin` line.

### Backups

Needs the `backups` permission. Archives are `.tar.zst`.

| Method and path | What it does |
|---|---|
| `GET /instances/{id}/backups` | Backups (newest first, `copied` when also on the backup disk), `onlyOnDisk` and the retention settings |
| `POST /instances/{id}/backups` | Start a backup, `{"note": "…"}`; returns `202` and the server, which shows `busy: "backing up"` |
| `PUT /instances/{id}/backups/retention` | `{"keepLast": 7, "keepDaily": 7}` |
| `PATCH /instances/{id}/backups/{backupId}` | `{"pinned": true}` keeps a backup out of retention |
| `DELETE /instances/{id}/backups/{backupId}` | Delete one backup |
| `POST /instances/{id}/backups/{backupId}/restore` | Restore (server stopped); `{"safetyBackup": true}` backs up the current files first |
| `GET /instances/{id}/backups/{backupId}/download` | Download the archive |
| `POST /instances/{id}/backup-copies/{backupId}/restore` | The same as restore, from the backup disk |
| `GET /instances/{id}/backup-copies/{backupId}/download` | Download from the backup disk |
| `DELETE /instances/{id}/backup-copies/{backupId}` | Admin: delete a copy whose backup is gone |

### Backup disk

Administrators only. See [backup-disk.md](backup-disk.md).

| Method and path | What it does |
|---|---|
| `GET /backup-disk` | State, space, problem, what is being copied, and the servers with copies |
| `PUT /backup-disk` | `{"enabled": true, "retention": {"keepLast": 10, "keepDaily": 30}}` |
| `POST /backup-disk/check` | Look at the disk now and copy what is missing |
| `POST /backup-disk/servers/{id}` | Make a server again from its newest copy, `{"acceptEula": true}` when the game has a licence; returns `202` |
| `DELETE /backup-disk/servers/{id}` | Delete all copies of a server the panel no longer has |

### Messages to Discord

Administrators only. The webhook link is a secret and is never returned.

| Method and path | What it does |
|---|---|
| `GET /messages/discord` | Whether a channel is connected, which messages are sent, and why the last one failed |
| `PUT /messages/discord/link` | `{"link": "https://discord.com/api/webhooks/…"}`; sends a first message and saves the link only when that worked |
| `DELETE /messages/discord/link` | Forget the link |
| `PUT /messages/discord` | `{"joinRequests": true, "crashes": true, "backups": true}` |
| `POST /messages/discord/test` | Send a test message |

### Scheduled tasks

Needs the `schedule` permission plus the permission for the task's action: `power` for
`restart`, `stop` and `start`, `backups` for `backup`, `console.write` for `command`,
`instance.manage` for `update`, and only `instance.view` for `update-check`.

| Method and path | What it does |
|---|---|
| `GET /instances/{id}/schedules` | Tasks with their last and next runs, the host's time zone, and whether the game can warn players |
| `GET /schedule-preview?cron=` | Check a cron expression and get its next run times |
| `POST /instances/{id}/schedules`, `PUT`, `DELETE …/{scheduleId}` | Create, change or delete a task |
| `POST /instances/{id}/schedules/{scheduleId}/run`, `…/cancel` | Run now (`409` if already running); cancel a running task, e.g. during its countdown |

```json
{"name": "Nightly restart", "cron": "0 4 * * *", "action": "restart", "enabled": true,
 "warnMinutes": 5, "onlyWhenEmpty": false}
```

### Players and joining

| Method and path | Permission | What it does |
|---|---|---|
| `GET /instances/{id}/people` | `instance.view` | Who plays or played, play time, whitelist, operators and bans, and the possible `actions` |
| `POST /instances/{id}/people/action` | `console.write`; `settings` is enough for the whitelist | `{"action": "kick", "name": "Steve"}`. Actions: `kick`, `ban`, `unban`, `op`, `deop`, `allow`, `disallow`. `edition` (`java`, `bedrock`) says whose name it is. Returns the server's `reply` |
| `GET /instances/{id}/people/lookup?edition=java&name=…` | as above | Checks a name: `found`, `unknown`, `invalid` or `unchecked` |
| `GET /instances/{id}/bridge` | `instance.view` | Whether Bedrock players can join a Java server |
| `PUT /instances/{id}/bridge` | `settings` and `files.write` | `{"enabled": true}`; the server must be stopped |
| `GET /instances/{id}/join` | `instance.view` | How to join, and the public link's `token` if it is on |
| `PUT /instances/{id}/join` | `settings` | `{"place": "internet", "link": true}`; `place` is `home`, `internet` or `tailscale` |
| `GET /join/{token}` | Anyone with the link | The server's name, game, address and steps |

### Player lists, packs and the grid

These exist only for templates that have the feature (see `features` in `GET /templates`).

| Method and path | Permission | What it does |
|---|---|---|
| `GET /instances/{id}/access` | `instance.view` | Allow list, permissions, levels and players seen before |
| `PUT /instances/{id}/access/allowlist` | `settings` | `{"entries": [{"name": "Steve", "ignoresPlayerLimit": false}]}` |
| `PUT /instances/{id}/access/permissions` | `settings` | `{"entries": [{"xuid": "…", "permission": "operator"}]}` |
| `GET /instances/{id}/packs` | `instance.view` | Installed behavior and resource packs, and whether each is attached to the world |
| `POST /instances/{id}/packs` | `files.write` | Install packs from an uploaded file, `{"path": ".hearthkeep/uploads/…"}` |
| `PUT /instances/{id}/packs/{pack}/attached` | `files.write` | `{"attached": true}`; `{pack}` is the pack's UUID |
| `DELETE /instances/{id}/packs/{pack}` | `files.write` | Remove a pack |
| `GET /instances/{id}/entry-list`, `PUT` | `instance.view`, `settings` | The grid of cars |
| `GET /instances/{id}/content` | `instance.view` | Cars (with skins) and tracks (with layouts) on the server |
| `POST /instances/{id}/content` | `files.write` | Add cars and tracks from an uploaded zip, `{"path": "…"}` |

Upload the file with the file manager first (`PUT /instances/{id}/files/upload`).

### Crop growth
| Endpoint | Permission | What it does |
|---|---|---|
| `GET /instances/{id}/crops` | `gamerules` | Whether fields catch up on missed growth, its settings, or why the server cannot do it |
| `PUT /instances/{id}/crops` | `gamerules` | Turn it on or off (counts after a restart) and change its settings (count at once) |

### Seasons, memories and the year together

| Endpoint | Permission | Does |
|---|---|---|
| `GET /instances/{id}/seasons` | `instance.view` | The seasons, and where a running change is (`step`) |
| `POST /instances/{id}/seasons/preview` | `seasons` | What a new season would take away; changes nothing |
| `POST /instances/{id}/seasons` | `seasons` | End the season and start a fresh world, in the background; needs the server's name in `confirm` |
| `PUT /instances/{id}/seasons/{season}` | `seasons` | Rename a season |
| `GET`, `DELETE …/seasons/{season}/archive` | `seasons` | Download or delete a past season's world |
| `GET /memories` | signed in | The timeline of all servers you can see; `instance`, `season`, `before` and `limit` narrow it |
| `POST /instances/{id}/memories` | `memories` | Add a memory |
| `PUT`, `DELETE /instances/{id}/memories/{memory}` | your own, or `instance.manage` | Change, hide or delete one |
| `GET …/memories/{memory}/photo` | `instance.view` | The photo |
| `PUT`, `DELETE …/memories/{memory}/photo` | your own, or `instance.manage` | Set it from the raw file (up to 15 MB), or remove it |
| `GET /recap?year=` | signed in | The year's numbers and moments on the servers you can see |

### Race weekends, results and championships

For Assetto Corsa and Assetto Corsa Competizione (`features.weekend`, `features.racing`).

| Method and path | Permission | What it does |
|---|---|---|
| `GET /instances/{id}/race-weekend` | `racing` | The current weekend, the choices, presets and saved weekends |
| `POST /instances/{id}/race-weekend/check` | `racing` | Problems in a weekend and the files it would write. Changes nothing |
| `PUT /instances/{id}/race-weekend` | `racing` | `{"weekend": {…}, "restart": true}`. 409 on a running server without `restart` |
| `POST /instances/{id}/race-weekend/saved`, `DELETE …/saved/{weekend}` | `racing` | Keep a weekend for later |
| `GET /instances/{id}/races`, `GET …/races/{race}` | `instance.view` | Results; one with laps, penalties and corrections |
| `PUT /instances/{id}/races/upload` | `racing` | Add a result file, as raw bytes |
| `DELETE /instances/{id}/races/{race}` | `racing` | Delete a result that no championship counts |
| `POST /instances/{id}/races/{race}/corrections`, `DELETE …/corrections/{correction}` | `racing` | Disqualify, or add or take off time, with a reason |
| `GET /instances/{id}/race-records` | `instance.view` | Best laps by driver, track and car |
| `PUT /instances/{id}/race-drivers` | `instance.view` | `{"driver": "…", "account": "ann"}`; an empty account removes the match. Only admins can do it for someone else |
| `GET /instances/{id}/championships`, `GET …/{championship}` | `instance.view` | Championships and their standings |
| `POST /instances/{id}/championships`, `PUT`, `DELETE …/{championship}` | `racing` | Start, change or delete one |

### Mods and plugins

For templates with `features.mods`. `{file}` is the file name in the mods folder.

| Method and path | Permission | What it does |
|---|---|---|
| `GET /instances/{id}/mods` | `files.read` | Installed mods; `available: false` with a `message` when the server type takes none |
| `GET /instances/{id}/mods/search?source=modrinth&query=…&offset=0&limit=20` | `files.read` | Projects that fit the server's loader and game version |
| `GET /instances/{id}/mods/versions?source=…&project=…` | `files.read` | A project's versions that fit |
| `POST /instances/{id}/mods` | `files.write` | `{"source": "modrinth", "projectId": "…", "versionId": "…"}`; installs required dependencies too |
| `PUT /instances/{id}/mods/{file}/enabled` | `files.write` | `{"enabled": false}` |
| `DELETE /instances/{id}/mods/{file}` | `files.write` | Delete the file |
| `GET /instances/{id}/mods/updates` | `files.read` | Newer versions for mods the panel installed, remembered up to 6 hours; `refresh=true` asks again |
| `POST /instances/{id}/mods/updates` | `files.write` | Install all of them; `failed` says which did not work |
| `POST /instances/{id}/mods/{file}/update` | `files.write` | Replace the mod with its newest fitting version |

### Performance and the live map

For templates with `features.performance`. The permission is `performance`, except where noted.

| Method and path | What it does |
|---|---|
| `POST /instances/{id}/tools/{tool}` | Install `spark` or `chunky` from Modrinth |
| `GET`, `POST /instances/{id}/lag` | The last answer to "why is it lagging?"; start a new check (30 seconds) |
| `GET /instances/{id}/lag/profile` | Download spark's raw file |
| `GET`, `POST /instances/{id}/pregen` | The job; measure an area: `{"dimension": "overworld", "shape": "square", "radius": 2500, "x": 0, "z": 0}` |
| `POST /instances/{id}/pregen/{action}` | `start` (also goes on after a pause), `pause` or `cancel` |
| `GET`, `PUT /instances/{id}/map/settings` | Turn the map on or off, who sees what; `accept: true` once for Minecraft's textures |
| `DELETE /instances/{id}/map` | Delete the drawn map (it must be off) |
| `GET /instances/{id}/map` | `instance.view`: whether there is a map, and a `path` to it that works for 12 hours |

## Remote access

Admins only. Installing and connecting is done by the root helper.

| Method and path | What it does |
|---|---|
| `GET /system/remote` | Tailscale's state on this machine, its address and the panel's address over it |
| `GET /system/compressed-memory` | Whether the machine compresses memory, how much, and whether the panel can change that |
| `PUT /system/compressed-memory` | `{"on": true}`; turning it off is refused while a server that may use it runs |
| `POST /system/remote/{action}` | `install` (in the background), `sign-in` (answers with the page to open in `signInUrl`), `pause`, `resume`, `sign-out` |

## Community templates

Admins only. See [templates from GitHub](templates.md#sharing-templates-on-github).

| Method and path | What it does |
|---|---|
| `GET /community-templates` | Installed ones, with the commit each was reviewed at |
| `POST /community-templates/check` | `{"repo": "owner/name"}`: describe the templates at the newest commit. Installs nothing |
| `POST /community-templates` | `{"repo", "commit", "path", "hash"}` of what was reviewed, and `"acceptHostNetwork": true` for templates with `network: host`; 409 when the text differs |
| `DELETE /community-templates/{id}` | 409 while a server uses it |

## Users and permissions

Permissions: `instance.view`, `console.read`, `console.write`, `power`, `files.read`,
`files.write`, `backups`, `schedule`, `settings`, `friends`, `performance`, `instance.manage`, and `instances.create`
(create new servers; only meaningful in a grant for all servers).

| Method and path | Who | What it does |
|---|---|---|
| `GET /permissions`, `GET /roles` | Signed in | Permission names; roles with their permissions |
| `POST /roles`, `PUT`, `DELETE /roles/{roleId}` | Admin | Custom roles (built-in roles cannot be changed) |
| `GET /users`, `PATCH`, `DELETE /users/{userId}` | Admin | Accounts; make admin, disable (ends their sessions), delete |
| `PUT /users/{userId}/password` | Admin | Set someone's password |
| `POST /users/{userId}/grants`, `DELETE /grants/{grantId}` | Admin | Give a role on one server (`instanceId`) or on all |
| `GET /instances/{id}/grants` | Admin | Who has access to one server |
| `GET`, `POST /invites`, `DELETE /invites/{inviteId}` | Admin | Invite links: single use, 7 days by default (`expiresInHours`, at most 720) |
| `GET /invite/{token}`, `POST /invite/{token}/accept` | Anyone with the link | See an invite; create the account |
| `PUT /auth/password` | Signed in | Change your own password |

## Steam accounts

| Method and path | Who | What it does |
|---|---|---|
| `GET /steam-accounts` | Signed in | Saved accounts: ID and name only, for `steamAccount` settings |
| `POST /steam-accounts` | Admin | `{"username": "…", "password": "…"}`; the password is stored encrypted and never returned |
| `PUT /steam-accounts/{id}/password` | Admin | `{"password": "…"}` |
| `DELETE /steam-accounts/{id}` | Admin | Also deletes the login's SteamCMD folder, so Steam forgets the machine |
| `POST /instances/{id}/prompt` | `instance.manage` | `{"answer": "X7K2Q"}`: the Steam Guard code an install waits for |

While an install waits for a Steam Guard code, the instance has
`"prompt": {"kind": "steamGuard", "message": "…", "since": "…"}`.

## Mod sites

| Method and path | Who | What it does |
|---|---|---|
| `GET /integrations` | Signed in | `{"curseforgeKey": true}`: whether a key is saved, never the key |
| `PUT /integrations/curseforge-key` | Admin | `{"key": "…"}`, stored encrypted |
| `DELETE /integrations/curseforge-key` | Admin | Forget the key |
| `GET /curseforge/mods?ids=928708,929420` | Signed in | Names of CurseForge projects (ARK mod lists); 422 without a key |

## SFTP

`GET /sftp` returns `{"enabled", "port", "fingerprint", "username"}` for the signed-in user.
Connect with any SFTP client using your panel username and password; see
[Configuration](configuration.md#sftp).
