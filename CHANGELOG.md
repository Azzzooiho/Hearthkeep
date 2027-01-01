# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the
project uses [Semantic Versioning](https://semver.org/). Entries are generated from
[Conventional Commits](https://www.conventionalcommits.org/) at release time.

## [Unreleased]

## [3.2.0] - 2027-01-01

### Added
- **Memory it really needs.** Every server's page now shows how much memory it really used each day, next to what you gave it.
  After a week and ten hours of play the panel says whether it could do with less, or needs more, and why. You decide:
  one button follows the suggestion from the next restart, one undoes it, and **Keep** hides it for a month.
- If a server struggles after you followed a suggestion, the panel offers to go back.
- After a new version, modpack, map or view distance it starts learning again.
- ARK never gets a lower limit suggested, because it takes what it needs anyway. The panel says when it is really played instead, and offers to stop it when it's empty.
- **What fits?** A page for admins, under Panel settings: your machine's memory as a shelf, every server a book as thick as
  the memory it takes. Tick the ones you want together and see at once whether they fit. It also suggests sets that do.
- A permission **Memory advice**. Roles that may change settings have it already.

### Changed
- The check before a start uses the same calculation as the shelf, with what a server was really seen to need. It may now allow
  a start it refused before, or warn earlier.

## [3.1.0] - 2026-12-31

### Added
- **Friends from anywhere.** Connect a free playit.gg account once, then flip a switch on each server. Friends get an address at
  playit.gg, never see your home's, and nothing has to be open on your router. Free for Minecraft. ARK should work but was never tried;
  Assetto Corsa and Competizione need playit.gg's paid plan, and the panel says so first.
- Only game ports can be reached this way, never the panel, file access or the remote control. Your machine's firewall makes sure of it.
- Addresses, **How to join**, the connection check and the Safety check know about it. A sleeping Minecraft server still wakes up.
- **Close the old way in.** Five steps for people who opened a port on their router before. The panel only says "closed" when a website could really test it.
- **Close the gates.** One button on the Safety check page that shuts off everything from the internet at once, also ports you
  opened by hand. Servers keep running, home and Tailscale keep working, and it survives a restart. **Open the gates** brings back what was on before.

### Changed
- Banning an address is refused for a server that friends join through playit.gg: they all share one address, so it would ban
  everybody. Ban the player instead, or let Paper see real addresses.

### Fixed
- A server that stopped right at the start of a ten-minute block left an empty memory record. The coming memory suggestions would have learned from it.

## [3.0.0] - 2026-12-31

### Added
- **Safety check.** One page, for admins, that says in plain words whether anything is open that shouldn't be: who can reach
  the panel, which ports are open and who opened them, whether players can see your home address, who can join your Minecraft
  servers, and whether updates wait. "Couldn't check" is grey and never counts as good. Safe fixes have a button, show first
  what changes, and can be undone.
- **A fence around game servers.** A bad plugin or mod still has the internet, but can no longer reach the panel, your router
  or other devices at home. It is up for all servers right after the update, and nothing restarts. If a plugin needs something
  at home, allow it on that server's page. Bedrock servers can't be fenced.
- **Lock the front door.** The panel and its file access then only answer your home network and Tailscale, even when a port is
  open on your router. It locks for one minute first and opens again by itself unless you confirm. New installations
  lock by themselves once you made your account at home; yours stays as it is until you click. Locked out? Type `sudo hearthkeep open-panel` on the machine.
- The panel starts to note how much memory each server really uses, for the suggestions that come in a later version. For
  Minecraft this begins after a server's next restart.

### Changed
- Making someone an admin, or resetting someone's password or two-step login, now asks for your own password. Turning off your
  own two-step login asks for a code.
- Hearthkeep keeps 2 GB of the disk free. Uploads, downloads and unpacking stop before the disk is full.
- Failed sign-ins from the same place are one line in the activity log, with a count.

### Fixed
- A special file made by a plugin could hang the file manager.
- Slow or many connections from one visitor could keep others out of the panel.
- The brake on password guessing could be dodged with changing IPv6 addresses.

## [2.7.0] - 2026-12-26

### Added
- **ARK: Survival Evolved.** The original ARK is now a game you can add, next to Survival Ascended. It needs about half the
  memory: an empty Island uses about 6 GB. Twelve maps, clusters, and the usual settings. Players need Survival Evolved
  itself, because the two games cannot join each other. [Read the guide](docs/games/ark-survival-evolved.md).
- The panel keeps ports together that a game always uses as a pair, so you only choose the first.

### Changed
- **A warmer look, in the same colors.** The menu is now dark wood by day and by night, and every server has a small lantern:
  lit when it is awake, flickering while it wakes up, dark when it rests. The word is still next to it.
- **Pictures get more room.** Servers, the server page and the list of games you can add show their drawing. You sign in
  next to the fireplace.
- **Settings are easier to scan.** What a setting does is on the left, its value on the right. Panel settings is one calm list.
- New lettering for all text. It is part of the panel, so nothing is loaded from other sites.

### Fixed
- The console page no longer trips over a server that has not said anything yet.

## [2.6.0] - 2026-12-26

### Added
- **Compressed memory is now a setting.** Switch it on under **Panel settings**, **Compressed memory**. No Proxmox console and
  no command needed. The ARK server's **Overview** page also has a button for it when the machine is not ready yet.

If you already ran the command from 2.5.0, nothing changes: the switch is simply on.

## [2.5.0] - 2026-12-26

### Added
- **Compressed memory for ARK.** Linux can squeeze the memory ARK is not using, so a map has a better chance on a machine
  with 16 GB. It is a switch on the server's **Overview** page, off at first. The machine needs one command, once:
  `hearthkeep compressed-memory`. The page shows it, and then how much is squeezed.

This is an experiment: how much it saves with ARK, and whether players notice short stutters, is not measured yet. More
memory in the machine is still better.

## [2.4.0] - 2026-12-25

### Added
- **Hearthkeep in Docker.** The same panel as a container image, for a Linux machine that already runs Docker. One
  command installs it, and **Update now** works as usual: when a new version does not start, the old one comes back
  with its database, and your servers keep running meanwhile. The guide also shows how to move an existing installation.

Nothing changes for the normal installation. In Docker the panel cannot change the machine's firewall, install Tailscale
or prepare a backup disk; it shows the commands for these instead.

## [2.3.0] - 2026-12-24

### Added
- **Live memory and CPU.** The numbers on a server's page and on the server cards change every second, and you see them
  while a server starts too. A green dot shows that they are live.
- A short explanation for Minecraft: Java Edition of why its memory climbs and then stays high.

## [2.2.0] - 2026-12-24

The same panel, easier to find your way in. Old links and bookmarks keep working.

### Changed
- **A server's pages are in six groups** (Overview, Players, World, Settings, Safety, Tools) instead of one long row of up to 18.
- **A shorter menu.** Everything you set up once, such as the backup disk, Discord, DuckDNS and mod sites, is under
  **Panel settings**, with a line about what it is for.
- **More room on phones:** the picture of a server is on its first page only.
- **The address of a server is in one place:** **Players → How to join**.
- **Game settings** starts with the few that people change most. The others are under **More settings**.
- A page has the same name in the menu and at its top: **People** and **Machine**.
- When a download fails, the panel says what went wrong and what to do. The technical part is one click away.
- Parts that can be unfolded show an arrow.

## [2.1.0] - 2026-12-24

### Added
- **Backup disk:** plug in a USB disk, run `hearthkeep backup-disk` once, and every backup is copied there by itself and
  checked. The new **Backup disk** page shows the space, how many copies are kept and what is wrong, if anything.
- **Bring a server back** from the backup disk with one click, also on a new machine that has nothing but that disk.
- Restore or download backups that are only on the backup disk, on the server's **Backups** page.
- **Messages to Discord** when someone wants to join, a server crashes, or a backup or its copy goes wrong. Connect a
  channel on the new **Messages** page and choose what it hears about.

## [2.0.2] - 2026-12-24

### Security
- Releases are signed with the new key from now on, and the old one is no longer trusted. Install 2.0.1 before this version;
  coming from anything older, run the install command once instead.

## [2.0.1] - 2026-12-23

### Changed
- The public join page explains what is wrong when only the first part of a link is opened, instead of a bare "404 page not
  found".
- **Network → Public join page** says that the address shown there is only the start of a link, and where to copy a full one.
- A port that cannot be used is explained next to the port itself, and the message goes away when you type another one.
- Releases get a new signing key. This version teaches your panel the new one, so install it before any later version.

## [2.0.0] - 2026-12-23

Hearthkeep turns from a tool for servers into a home for you and your friends. Your servers, worlds, users and settings
stay as they are.

### Added
- **A hearth on the home page.** Embers while everything rests, a small flame when a server is awake, and a bigger fire
  with every friend who comes online. Each server has a lantern, each friend a mug.
- **Optional sounds**, off by default: a soft crackle, a chime when a server is ready, a low tone when something fails.
- **A first-run tour** from a fresh install to a friend joining. It checks every step for real. You can start it from
  **Your account**; friends get a short tour of their own.
- **Friends ask to join** through a link. You approve with one click and the whitelist is updated, even while the server
  sleeps. The link can work outside your home on your DuckDNS name (a port has to be opened, and it is off by default).
- **Leaderboards** for Minecraft Java: playtime, distance, deaths and sillier things. Anyone can be hidden.
- **Modpacks** from Modrinth: search, see what one needs, install it as a new server, and update it while keeping the
  files you changed.
- **Game rules** page: every rule explained, changed while the server runs where the game allows it.
- **Plugin bundles** for Paper: homes and teleports, land claims, sitting on stairs, tested together.
- **Each server gets a face:** banner, icon, colour and tagline.
- **Lag check:** finds what slows a Minecraft server down and says it in plain words. Nothing is uploaded.
- **World preparation and a live map** for Minecraft. Both are off by default and show what they cost first.
- **Race weekends** for Assetto Corsa and Competizione: plan one step by step, read the results, and run championships.
- **Seasons:** start a fresh Minecraft world with the same setup. The old one is packed and checked before it is removed.
- **Memories:** first dragon, 100 hours together, race wins, and your own photos and notes, with a yearly recap.
- **Fields that catch up:** an optional plugin of our own lets crops grow what they missed while nobody was there.

### Changed
- Creating a server only asks for a game and a name. The rest is chosen for your machine, and you can see why.
- Every text was rewritten in plain words. Servers are "awake" or "resting" now.
- Dark mode looks like firelight instead of grey.
- A start shows how long it usually takes, from that server's own earlier starts.

### Good to know
- The public join page uses port 8443. A link to it contains your DuckDNS name, so whoever has the link can find your
  home's internet address. The whitelist is what keeps strangers out.
- Not tried with a real one yet: CurseForge modpacks (they need your own key), result files from Competizione, and
  Assetto Corsa's own server. Tell us how they go.

## [1.0.0] - 2026-12-22

### Added
- **Remote access**: install Tailscale, sign in and see whether it works, all from the panel, and play
  with friends without touching the router. A guide explains ZeroTier as an alternative.
- **More games**: add game templates other people share on GitHub. You see what each one downloads and
  runs before you add it, and changes are shown to you again.
- Templates can download servers from a web address or from GitHub releases
  (`installer: download`), always checked against a checksum.
- **Use it like an app**: put the panel on your phone's home screen, and it opens full screen. Your
  account page explains how. Real installing needs an `https://` address.
- **Light and dark** follow your device, or pick one yourself at the bottom of the menu.
- **Quick search** (Ctrl+K, or the magnifier on a phone) jumps to any server, page, setting or file.
- **Activity**: "Tom restarted ARK, 5 minutes ago", on the dashboard and on each server's page.
  Everyone sees only what they are allowed to know.
- **Maintenance mode**, for one server or all of them: only admins can start servers, and nothing
  starts on its own.
- **Settings history**: see who changed what in a server's settings and files, and go back with one
  click. Changes made outside the panel show up too, and passwords stay hidden.
- Every setting now explains itself in plain words and shows a recommended value.
- **Presets**: save a server's settings under a name and start new servers with them.
- **Worlds** tab for Minecraft: drop in a single-player world, download a world, or switch between
  worlds. The panel warns when a world is newer than the server.
- Drag and drop in the file manager.
- The Mods tab shows how many updates are waiting, and **Update all** installs them together.
- New version picker: server types as cards with a one-line description, "Latest (recommended)"
  first, older versions folded up by major release, a search box, and test versions hidden until
  you ask for them. It shows which version most plugins support, and why one cannot be chosen.
- Before a Minecraft server changes version, the panel checks every plugin and mod and shows which
  ones work, which get an update, and which have no version yet. Minecraft and all plugins update
  together, and everything goes back to how it was if a step fails.
- A clear warning, and an extra confirmation, before going to an older version.
- **Stop when nobody plays**: a server saves and stops after the minutes you choose, so others can
  use its memory. For Minecraft Java, it can also **start again when a friend joins**.
- The panel refuses to start a server that does not fit into the machine's memory, and says which
  running server to stop. Admins can start it anyway.
- While a server starts, you see what it is doing ("Loading mods, 3 of 5"). When it crashes, the
  panel explains known problems in plain words, with a fix.
- Restart can warn players first: messages in the game, then the restart. You can cancel it.
- A stopped server shows how much memory it may use, what its last run used, and its disk space.
- **Check connection** on a server's Network tab finds out why friends can't join: is the server
  listening, does the home network reach it, does the firewall block it, is your provider in the
  way (CGNAT), and can the internet reach it. Each problem comes with a fix.
- The server's page shows the address for people at home, over the internet and over Tailscale,
  each with a copy button. The port is hidden when the game does not need it.
- "Open this port on my router automatically", per server and off by default. The panel closes the
  port again when you turn it off or delete the server.
- **Network** page with DuckDNS: a free name that keeps pointing to your home.
- One click opens a server's ports in the machine's firewall (ufw).
- When a server does not get the game's standard port, the panel says why, and one click puts the
  standard port back.
- **Players** tab for every game: who is online, how long people played and when they were last
  seen, with buttons to kick, ban, make operator and add to the whitelist (as far as the game can).
- Whitelist editor for Minecraft Java. Names are checked with Mojang, and Xbox names with GeyserMC,
  so a typo no longer fails silently.
- **How to join** tab: step-by-step instructions for each device, to copy as text or to share as a
  web page with a secret link you can turn off.
- **Let Bedrock players join** a Java server with one switch, for friends on phones, consoles and
  the Windows app. Works for Paper, Purpur, Fabric and NeoForge.
- **About** page: the panel's version, a "Check for updates" button, what is new, and
  **Update now**. The panel installs the new version itself, and goes back to the old version
  and its database if the new one does not start. Game servers keep running.
- "Install updates automatically at 4 AM" and "Offer test versions too", both off by default.

### Changed
- Scheduled updates no longer move a Minecraft: Java Edition server to a new Minecraft version.
  They install new builds of the version it runs, and say when a newer one is waiting for you.
- API: `GET /templates/{id}/versions` now returns `{latest, versions: [{id, group, …}]}`, and
  `actions/install` answers `409` when it would change an installed server's Minecraft version.
- An "Update available" badge replaces the banner.
- The install script no longer stops to ask about an edited `config.yaml`; it keeps yours.

### Fixed
- Text in the file editor and on red buttons is easy to read in dark mode.
- Copy buttons did nothing when the panel was opened over plain `http://`.

### Security
- Releases are signed. The panel and the install script refuse a release that is not signed with
  the project's key, was changed, or is older than it claims.
- Updates are installed by a small separate service, `hearthkeep-helper`; the panel itself still
  has no root rights.

## [0.1.0] - 2026-12-20

### Security
- Build with Go 1.26.12 and `golang.org/x/net` v0.64.0, which fix six known vulnerabilities in
  Go's HTTP, HTTP/2 and multipart code (GO-2026-7052, -7051, -7049, -7039, -7037, -6859).

### Changed
- The project and Go module are now `hearthkeep` (formerly Free-AMP).


### Added
- Two-step login with an authenticator app (TOTP) and 10 recovery codes. Admins can require it
  for admins or for everyone, and turn it off for an account that lost its phone; the
  `hearthkeep reset-2fa` command does the same from a shell. SFTP asks for the code too.
- Security page with an activity log: who did what, when and from where, filterable, kept a year.
- Built-in Let's Encrypt certificates (`tls.mode: acme`).
- Daily check for a newer release, with a banner for admins (`updates.check`). Running the
  install command again updates in place.
- Release workflow takes notes from this file and attests build provenance; CI scans Go and npm
  dependencies for known vulnerabilities.
- Project skeleton: Go controller and node agent in one binary, SQLite with migrations,
  first-run setup wizard protected by a one-time setup token, argon2id password hashing,
  server-side sessions, CSRF protection, login rate limiting, OpenAPI-documented REST API,
  host checks (Docker, cgroup v2, Proxmox LXC detection), React web UI shell,
  Debian package with a sandboxed systemd unit, and an install script that sets up Docker CE.
- `hearthkeep` CLI: `serve`, `setup-token`, `reset-password`, `uninstall [--delete-game-data]`,
  `openapi`, `version`.
- Minecraft: Java Edition servers: Vanilla, Paper, Purpur, Fabric, Forge and NeoForge, any
  version their projects offer, on the matching Java version (8 to 25).
- Game templates (YAML) with typed settings stored in the game's own config files;
  [docs/templates.md](docs/templates.md) documents the format.
- Server lifecycle: create with EULA acceptance, install/update (the old install stays if an
  update fails), start, stop, restart, kill, clone, rename, delete, start with the panel.
  Servers keep running when the panel restarts.
- Hardened game containers: panel user (never root), all capabilities dropped, read-only root
  filesystem, one network per server, only player ports published.
- Port allocation with conflict detection, and a port forwarding page with the host's addresses.
- Live console over WebSocket with history and command input; ready detection; crash detection
  with out-of-memory reporting; player list over RCON.
- CPU, memory and player graphs (live, per minute for 7 days, per hour for 90 days).
- File manager: browse, edit text files with conflict detection, chunked uploads, downloads,
  zip and unzip, rename, move and delete, confined to the server's directory.
- Settings form and config file editor that stay in sync.
- Integration tests that boot real Minecraft servers in Docker in CI.
- Users and permissions: roles (four built in, plus your own), access per server or to all
  servers, single-use invite links, disabling accounts, password changes. The web UI hides what
  a user may not do.
- Auto-restart after crashes with growing delays, and crash-loop detection that stops retrying
  and says so. Servers marked "start with the panel" start one after another.
- Backups: tar + zstd archives taken while the server runs (autosave paused and the world
  flushed first), retention by count and by day, pinning, download, restore with an optional
  safety backup, and an automatic backup before every update.
- Scheduled tasks: restart, stop, start, backup, console command, update and update check, on
  cron schedules in the host's time zone, with in-game countdown warnings, "only when nobody is
  online", run now and cancel.
- Built-in SFTP server on port 2022 using panel accounts, with one folder per server the user
  may open.
- Minecraft: Bedrock Edition servers: official downloads, allow list and permissions editors,
  behavior and resource packs (`.mcpack`, `.mcaddon`, `.mcworld`) attached to the world, backups
  while the server runs (`save hold` / `save query` / `save resume`), and players read from the
  console.
- Assetto Corsa: AssettoServer (downloaded automatically) and the official server (uploaded by
  you), car and track upload from zip files, a grid (entry list) editor, players from the
  server's status page, and admin commands over RCON.
- Templates: INI and YAML config files, host networking, seeded files, upload instructions,
  program files left out of backups, players from the console log or an HTTP page.
- Steam downloads with SteamCMD: anonymous, or with Steam accounts an admin saves on the new
  Steam accounts page (passwords encrypted, never shown again). When Steam asks for a Steam Guard
  code, the server's page asks for it. Steam remembers the panel afterwards.
- Assetto Corsa Competizione, run with Wine: download with a Steam account that owns ACC, or
  upload the server; its UTF-16 JSON config files in the settings form and the editor.
- ARK: Survival Ascended, run with Proton: crossplay (Steam, Xbox app, Xbox, PlayStation 5),
  CurseForge mod IDs, clusters for moving between maps, RCON console, players, saves and
  broadcasts.
- The official Assetto Corsa server can be downloaded with a Steam account.
- Wine, Proton and SteamCMD images, built on the host the first time they are needed.
- Templates: JSON config files, UTF-16 files, files locked while the server runs, decimal and
  multiple-choice settings, Steam account settings, shared cluster folders, players from log
  counts or line-per-player RCON replies, commands sent before stopping.
- Mods and plugins for Minecraft: Java Edition (Fabric, Forge, NeoForge, Paper, Purpur): search
  Modrinth, Hangar and (with an API key) CurseForge for ones that fit the server, install a
  version with its required dependencies, turn them on and off, check for updates, remove them.
  Downloads are checked against the sites' checksums.
- Mod sites page where an administrator saves a CurseForge API key (stored encrypted).
- ARK's mod list shows mod names and can be reordered; Assetto Corsa's track and layout are
  chosen from the uploaded content; ACC offers its track list.
- Templates: `mods` section, setting `editor` and `suggestions`.
