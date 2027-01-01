# Hearthkeep

**A self-hosted control panel for running game servers on Debian, for you and your friends.**

Hearthkeep runs every game server in its own Docker container. Each game is described by a
declarative template, so you can add new games without touching the core. It gives you a web UI
that works on your phone, with a live console, file manager, config editor, backups, scheduler,
mod manager and per-server permissions for your friends.

> **Status: first release candidate.** All seven milestones are built and tested in CI, but
> Hearthkeep has not yet been run by many people on real machines. Expect rough edges, and
> keep backups of anything you care about.

![A Minecraft server in Hearthkeep](docs/screenshots/server.png)

<p>
  <img src="docs/screenshots/phone-servers.png" alt="The server list on a phone" width="240">
  <img src="docs/screenshots/security.png" alt="Two-step login policy and activity log" width="520">
</p>

> Hearthkeep is an independent open-source project. It is **not affiliated with, endorsed by or
> derived from CubeCoders or AMP**.

## Features

- One Docker container per server instance, with non-root containers, dropped capabilities and per-instance CPU/RAM limits
- Declarative game templates (YAML), loadable from the repo or your own directory
- Live console over WebSocket, metrics graphs, player counts
- File manager, in-browser editor (UTF-16 aware) and form-based settings editor kept in sync with the raw files
- Installable on phones, light and dark themes, quick search (Ctrl+K), an activity feed, and a
  maintenance mode
- Settings history with undo, saved presets, and world import and download for Minecraft
- Built-in SFTP using your panel login
- Backups (tar + zstd) with retention, scheduler with cron triggers, auto-restart with crash-loop detection
- A second copy of every backup on a [USB disk](docs/backup-disk.md), checked after copying, from which a new machine gets its servers back
- Messages in a Discord channel when someone wants to join, a server crashes or a backup goes wrong
- Minecraft game rules in plain words, and [plugin bundles](docs/bundles.md) tested together on Paper
- A banner, icon, color and tagline for every server
- One-click modpacks from Modrinth (or your own `.mrpack` file), with updates that keep what you edited
- Race weekend builder, results and championships for Assetto Corsa and Assetto Corsa Competizione
- Seasons: a fresh Minecraft world with the same setup, with the old one safely packed away; shared memories with photos, and a yearly recap
- A hearth on the home page that burns brighter as friends come online, with optional sounds, and a first-run tour that checks every step for real
- Fields that catch up: an optional small plugin of our own lets crops grow what they missed while nobody was there, by the game's own rules ([how it works](docs/crop-growth.md))
- Mod/plugin manager (Modrinth, Hangar, CurseForge, Bedrock packs, ASA mod IDs, AC content)
- Users, roles and per-instance permissions, TOTP 2FA, audit log
- A [safety check](docs/safety.md) that says in plain words whether anything is open that shouldn't be, a fence that keeps game servers out of your home network, and a panel that only answers at home and over Tailscale
- [Memory advice](docs/memory.md) from what each server really used, and a shelf that shows which servers fit together
- [Friends join from anywhere](docs/tunnels.md) through playit.gg: no open port on your router, and they never see your home address
- **Close the gates**: one button that shuts off everything from the internet, while everyone at home keeps playing
- LAN, VPN (Tailscale), reverse proxy or built-in Let's Encrypt HTTPS

## Supported games

| Game | Runtime | Milestone |
|---|---|---|
| Minecraft: Java Edition (Vanilla, Paper, Purpur, Fabric, Forge, NeoForge) | Native (Temurin Java) | 2 |
| Minecraft: Bedrock Edition | Native Bedrock Dedicated Server | 4 |
| Assetto Corsa (official server and AssettoServer) | Native | 4 |
| Assetto Corsa Competizione | Wine + Xvfb | 5 |
| ARK: Survival Ascended (crossplay incl. Xbox app / `WINGDK`) | GE-Proton | 5 |
| ARK: Survival Evolved (PC, Steam) | Native | 2.7 |

## Install (Debian 12/13, x86_64)

> Packages are published from milestone 1 onwards as GitHub Releases. Until the first tagged
> release, build from source (see [CONTRIBUTING.md](CONTRIBUTING.md)).

```bash
curl -fsSL https://raw.githubusercontent.com/azzzooiho/hearthkeep/main/packaging/install.sh | sudo bash
```

The script installs Docker from Docker's official repository if it is missing, installs the
`hearthkeep` package, creates the `hearthkeep` service user and enables the systemd service.
When it finishes it prints the panel URL and a one-time setup token. Open the URL, enter the token
and create your admin account. There are no default passwords.

Get the setup token again at any time with:

```bash
sudo hearthkeep setup-token
```

Forgot your password? From a shell on the server:

```bash
echo 'a-new-long-password' | sudo -u hearthkeep hearthkeep reset-password admin
```

Lost your phone with two-step login on it, and the recovery codes too? From a shell on the server:

```bash
sudo -u hearthkeep hearthkeep reset-2fa admin
```

### In Docker instead

The same panel also comes as a container image, for a Linux machine that already runs Docker:

```bash
mkdir -p hearthkeep && cd hearthkeep && curl -fsSLO https://raw.githubusercontent.com/azzzooiho/hearthkeep/main/packaging/docker/compose.yaml && docker compose up -d
```

**Update now** works there too. What is different, and how to move an existing installation: [Hearthkeep in Docker](docs/docker.md).

### Updating

When a new release is out, admins see "Update available" in the panel. Open **About**, read
what is new and press **Update now**. The panel is away for about a minute; game servers keep
running. If the new version does not start, the panel goes back to the old version and its
database by itself and tells you why. **About** can also install updates every night at 4 AM
(off by default).

Version 0.1.0 does not have this button. To update from it, or if the panel does not start any
more, run the install command again:

```bash
curl -fsSL https://raw.githubusercontent.com/azzzooiho/hearthkeep/main/packaging/install.sh | sudo bash
```

Both ways refuse a release that is not signed with the project's key or whose checksum is wrong,
and keep your settings, accounts, game servers and backups. The panel asks GitHub for new releases
once a day; set `updates.check: false` in `/etc/hearthkeep/config.yaml` to turn that off.

### Uninstall

```bash
sudo apt remove hearthkeep
```

This keeps your game data and backups in `/var/lib/hearthkeep`. To delete them as well, run
`sudo hearthkeep uninstall --delete-game-data` **before** removing the package.

## Documentation

- **[Getting started](docs/getting-started.md): from an empty Proxmox to friends playing, no experience needed**
- [Hearthkeep in Docker](docs/docker.md)
- [Configuration](docs/configuration.md)
- [Friends from anywhere: playit.gg](docs/tunnels.md)
- [The safety check, the fence, the front door and the gates](docs/safety.md)
- [Playing from outside: Tailscale and ZeroTier](docs/remote-access.md)
- [LAN, Tailscale, reverse proxy and HTTPS](docs/reverse-proxy.md)
- [Backup disk](docs/backup-disk.md)
- [Memory: what a server needs, and what fits](docs/memory.md)
- [Compressed memory](docs/compressed-memory.md)
- [Proxmox notes](docs/proxmox.md)
- [ARK: Survival Ascended (crossplay, mods, clusters)](docs/games/ark-survival-ascended.md)
- [ARK: Survival Evolved](docs/games/ark-survival-evolved.md)
- [Assetto Corsa Competizione (Steam download, Wine)](docs/games/assetto-corsa-competizione.md)
- [REST API](docs/api.md)
- [Design decisions](docs/decisions.md)

## Security notes

Hearthkeep controls Docker, and access to the Docker socket is equivalent to root on the host.
Treat the panel like an SSH login:

- Prefer reaching it over a VPN (e.g. Tailscale) or LAN. If you expose it to the internet, use
  HTTPS (built-in Let's Encrypt or a reverse proxy) and require two-step login for everyone on
  the Security page.
- Two-step login uses 6-digit codes from an authenticator app (TOTP), with 10 one-time recovery
  codes. A code can be used only once, and wrong codes count toward the same sign-in limit as
  wrong passwords. Secrets are stored encrypted; recovery codes are stored only as hashes. Lost
  both? `sudo -u hearthkeep hearthkeep reset-2fa <user>` on the server turns it off for that account.
- The Security page's activity log records sign-ins (including failed ones), account and
  permission changes and every action on servers, with the IP address. Entries are kept for a year.
- Once set up at home, a new installation only answers your home network and Tailscale. For an older one, click **Lock the front door** on the
  Safety check page. Locked out? `sudo hearthkeep open-panel` ([more](docs/safety.md)).
- Game servers can use the internet, but not this machine or other devices at home. Bedrock servers are the exception.
- Game containers never get the Docker socket, run as an unprivileged user and drop all
  capabilities.
- Automatic port opening is off until an admin turns it on for a server. It only opens that server's
  public game ports, never the panel or SFTP ports, and only talks to your own router. Any program
  in your home could ask the router for the same thing; that is how UPnP works.
- To show your internet address, the panel asks api.ipify.org (or icanhazip.com). You can turn this
  off under **Network**. The connection check sends your address and the game's port to mcstatus.io
  or check-host.net, only when you press the button with that box ticked. check-host.net keeps each
  test on a page anyone with the link can open, so for its games the box starts unticked. The DuckDNS token is stored
  encrypted and never shown again.
- Checking a player's name sends that name to Mojang (Java) or GeyserMC (Xbox), nothing else.
- A sleeping Minecraft server is started by the name a player's game sends, which anyone can fake.
  That can start the server (at most 6 times an hour), but the game still checks who gets in. It
  is off until you turn it on.
- The "How to join" link is public for anyone who has it, and off until you turn it on. It shows the server's name
  and look. The address and steps appear once you approve someone, or for everyone if you choose that. It never
  shows a password or other players.
- The public join page (**Network → Public join page**, off by default) is a separate small website on port 8443. It
  has no sign-in and no way into the panel. It is still a door to your home: turn it off when you don't need it. A
  link contains your DuckDNS name, so whoever has it can find your internet address. Keep the whitelist on.
- The live map (off by default) is drawn by the BlueMap plugin and shown in a locked-off frame, so it cannot act as you.
  Its public link, also off by default, shows the whole explored world, bases included, to whoever has it.
- "Why is it lagging?" keeps its measurements on your machine. spark could upload them; the panel never asks it to.
- Skins shown for players come from Mojang. The panel fetches them, not your friends' browsers.
- Docker-published ports bypass `ufw`. Hearthkeep publishes only the ports players need. Admin
  ports such as RCON stay on the internal container network.
- RCON passwords are random per server and stored encrypted, but the game itself needs them in
  plain text in its config file (`server.properties` for Minecraft). Anyone who can read the
  server's files (file manager, SFTP, backups) can read it; RCON is never published on the host.
- Server downloads come over HTTPS from the projects' own sites. Vanilla (SHA-1) and Paper
  (SHA-256) are also checked against the checksum their API publishes; Purpur, Fabric, Forge and
  NeoForge rely on HTTPS alone, because their APIs publish no checksum we can use (Purpur's MD5 is
  not used).
- SFTP (port 2022) uses panel passwords and the same login throttling, gives no shell, and
  only shows the servers each user may open. It listens on the web panel's address; only
  forward it on your router if you really need it. Accounts with two-step login are asked for a
  code too (your SFTP app shows a second prompt).
- Backups contain everything in the server's folder, including the RCON password; they are
  stored readable only by the panel's user. Anyone with the `backups` permission can download
  them. The optional backup disk is not encrypted: whoever holds it can read them, too.
- The Discord webhook link is stored encrypted and never shown again. Messages never contain join links or addresses.
- Permissions are per server. Give friends a role on their server rather than administrator:
  an administrator can do everything, including deleting every server and managing accounts.
- Minecraft Bedrock servers use the host's network (Bedrock needs it to tell players the right
  address). Such a server can reach services that listen only on the VM's `127.0.0.1`, such as the
  panel itself. It still runs without root or capabilities. Avoid running other sensitive
  services on the same VM.
- Assetto Corsa: the admin password of an AssettoServer server is stored encrypted, but the game
  needs it in plain text in `cfg/server_cfg.ini` (it is also the RCON password), like Minecraft's
  RCON password. RCON stays on a private port that is not published. The official server is
  something you upload yourself; Hearthkeep runs whatever binary is in that folder.
- Mods and plugins run code inside the game server. Anyone with `files.write` on a server can
  install them, the same as uploading a `.jar`. The panel downloads them only over HTTPS from
  the mod sites' own download hosts and checks their checksums. The CurseForge key is stored
  encrypted and never shown again.
- Steam accounts are saved by an admin and stored encrypted; the password is never shown again
  and never passed on a command line. Only administrators choose which server downloads with a
  saved account; others can only clear the choice. A cloned server keeps its account. Prefer an
  account made for servers. Steam's "remembered machine" token is kept per account in
  `/var/lib/hearthkeep/steam`, outside every server's folder; removing the account deletes it.
- The Wine, Proton and SteamCMD images are built on your machine the first time they are needed,
  from `images/` in this repository; they download from Debian, Valve and GitHub (Proton is
  checked against its published SHA-512).
- SteamCMD downloads run with Docker's default seccomp filter plus one more allowed system call
  (`socketcall`), because 32-bit SteamCMD cannot reach the network without it. This loosens the
  filter slightly for those short download tasks only; game servers keep Docker's default
  (see D47 in `docs/decisions.md`).
- ARK and ACC: the admin/RCON password is stored encrypted, but the game reads it in plain text
  from its own config file (`GameUserSettings.ini`, `settings.json`). ARK cluster folders
  (`/var/lib/hearthkeep/clusters`) are shared by every server with the same cluster ID; use a
  hard-to-guess ID.
- Once a day the panel asks GitHub's public API whether a newer release exists (`updates.check`).
  The request carries only the panel's version. Nothing is installed by itself unless an admin
  turns on automatic updates.
- Installing an update needs root, which the panel does not have. A small separate service,
  `hearthkeep-helper`, does it. It listens on a local socket that only the panel's user can open,
  accepts "install this version", and checks the signature, checksum and version itself, so
  even a hijacked panel cannot make it install anything else (see D56). Its only other jobs are the firewall
  for game ports, Tailscale, and turning compressed memory on or off (D58, D63, D92). `sudo systemctl disable
  --now hearthkeep-helper.socket` turns it off; you then update with the install command.
- Templates choose the container image and start command. User templates in
  `/var/lib/hearthkeep/templates` are trusted like any other software you install.

See [docs/decisions.md](docs/decisions.md) for the reasoning behind these choices.

## Roadmap

1. Skeleton: auth, first-run wizard, database, controller/agent split, Docker integration, packaging
2. Minecraft Java end to end (template system, console, metrics, file manager, config editor)
3. Backups, scheduler, auto-restart, users/permissions, SFTP
4. Minecraft Bedrock and Assetto Corsa
5. ACC (Wine) and ARK: Survival Ascended (Proton, crossplay)
6. Mod/plugin manager
7. Hardening and release (Let's Encrypt, two-step login, activity log, update check, docs)

All seven are done. Next: feedback from real installs, then a 1.0 release.

## Licence

[AGPL-3.0-or-later](LICENSE). If you run a modified Hearthkeep for other people, you must offer
them your source.
