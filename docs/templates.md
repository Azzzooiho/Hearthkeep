# Game templates

A template describes one game: which container image runs it, how it is installed, which ports
it needs, which settings the panel shows and where they are stored, and how to start, stop and
talk to it. Templates are YAML files, one directory per template with a `template.yaml`.

- Built-in templates ship inside the binary, from [`templates/`](../templates).
- Your own templates go in `/var/lib/hearthkeep/templates/<id>/template.yaml`
  (`templates.user_dir` in the config). A template there with the same `id` as a built-in one
  replaces it. Restart the panel after adding or changing one.
- A broken user template is logged and skipped; the panel still starts.

> **Trust:** a template chooses the container image and the start command. Only install templates
> you have read. They still run inside the same locked-down container as every game server (no
> Docker socket, no root, all capabilities dropped), but a hostile image can do anything inside it,
> including using your bandwidth.

Milestone 2 ships one template, `minecraft-java`. More games add install steps (SteamCMD, Wine,
Proton) and config formats (INI, JSON) in later milestones; the format below may still change
before 1.0.

## Example, annotated

This is a shortened copy of the Minecraft template. Read the full file for the real values and
the sources each fact was checked against.

```yaml
apiVersion: hearthkeep/v1
id: minecraft-java              # lowercase letters, digits and dashes
name: "Minecraft: Java Edition"
summary: Vanilla, Paper, Purpur, Fabric, Forge or NeoForge.
description: |                  # shown in the creation wizard
  The PC version of Minecraft…
category: Minecraft
icon: pickaxe
requirements:                   # hints for the wizard, not limits
  minMemoryMiB: 1024
  recommendedMemoryMiB: 4096

eula:                           # the wizard asks the user to accept this
  title: Minecraft End User License Agreement
  url: https://aka.ms/MinecraftEULA
  file: eula.txt                # accepting writes key=value into this properties file
  key: eula
  value: "true"

installer: minecraft-java       # built-in installer (Go code): resolves and downloads the server

runtime:
  # Template expression. .Install holds what the installer found, here the Java version
  # Mojang's version metadata asks for.
  image: "eclipse-temurin:{{ .Install.java }}-jre"
  memory:                       # container memory limit derived from a setting (MiB):
    setting: memory             #   value + value * overheadPercent / 100 + overheadMiB
    overheadPercent: 25
    overheadMiB: 512

console:
  input: stdin                  # "stdin" or "rcon": where typed commands go

ports:
  - name: game
    label: Game
    protocol: tcp               # tcp or udp
    default: 25565              # the next free port is used if this one is taken
    public: true                # published on the host for players
    description: Players connect to this port.
    implied: true               # players need not type it while it is the default
    probe: minecraft-java       # optional: how a website can test it (minecraft-java)
    onDemand: false             # true if the game opens the port only when someone joins
  - name: rcon
    label: RCON
    protocol: tcp
    default: 25575
    public: false               # private: reachable only on the instance's own network

secrets:                        # random per-instance values, stored encrypted
  - name: rcon
    length: 24

configFiles:
  - path: server.properties
    format: properties          # only "properties" in milestone 2
    managed:                    # written before every start; hand edits are overwritten
      server-port: "{{ .Ports.game }}"
      enable-rcon: "true"
      rcon.port: "{{ .Ports.rcon }}"
      rcon.password: "{{ .Secrets.rcon }}"

settings:
  - key: flavor
    label: Server type
    group: Server               # settings are grouped into cards by this
    type: enum                  # string, text, int, bool or enum
    default: paper
    reinstall: true             # takes effect on the next install/update
    options:
      - {value: paper, label: Paper, description: Best for plugins.}   # descriptions make cards
      - {value: vanilla, label: Vanilla, description: Pure Minecraft.}
  - key: loader_version
    label: Loader version
    type: string
    default: ""
    advanced: true              # folded away in the form
    pattern: '^[0-9a-zA-Z.\-+]*$'
    when: {flavor: [fabric, forge, neoforge]}   # only shown for these values
  - key: memory
    label: Memory for Java (MiB)
    type: int
    default: 4096
    min: 512
    max: 262144
  - key: max_players
    label: Max players
    group: Game
    type: int
    default: 20
    target: {file: server.properties, key: max-players}   # stored in the game's own file

start:
  # Split into words like a shell would; no shell runs it, so there is no shell injection.
  command: >-
    java -Xms{{ .Settings.memory }}M -Xmx{{ .Settings.memory }}M {{ .Settings.jvm_args }}
    {{ .Install.launch }} nogui

lifecycle:
  ready: 'Done \([0-9.,]+s\)! For help'   # regex on console output: "running" once it matches
  stop:
    command: stop               # written to the console; empty sends SIGTERM
    timeoutSeconds: 120         # then the container is killed

rcon:                           # optional: lets the panel use RCON
  port: rcon                    # a port name from above
  secret: rcon                  # a secret name from above

players:                        # optional: player list over RCON
  command: list
  # Named groups "online", "max" and "names" (comma-separated).
  pattern: 'There are (?P<online>\d+)(?: of a max of |/)(?P<max>\d+) players online:?\s*(?P<names>.*)'
```

## Template expressions

`image`, `start.command` and `managed` values are Go
[`text/template`](https://pkg.go.dev/text/template) expressions. A missing key is an error,
not an empty string. Available data:

| Name | Contents |
|---|---|
| `.Instance.ID`, `.Instance.Name` | The instance |
| `.Settings.<key>` | Setting values (defaults filled in) |
| `.Ports.<name>` | The host port; inside the container the game listens on the same number |
| `.Secrets.<name>` | Generated secrets, and the values of `secret` settings |
| `.Install.<key>` | What the installer recorded, e.g. `java`, `launch`, `version` |

Functions: `quote` (make a value one word when the command is split), `default`, `join`
(`{{ join "+" .Settings.platforms }}` joins a list), `lower`, `underscores` (spaces become `_`, for consoles that take one word).

### Setting types

`string`, `text` (several lines), `int`, `float` (a decimal number; `min` and `max` still apply),
`bool`, `enum` (one of `options`), `multiselect` (any of `options`, stored as a list in option
order; `min` is the fewest that must be ticked) and `steamAccount` (one of the Steam accounts
saved in the panel, by its ID, or empty).

`secret` is for keys the user must get somewhere, such as BeamMP's. The value is stored encrypted
and never sent back; use it as `.Secrets.<key>`, best in `runtime.env`. It has no `target` and no
`default`, and copies and presets do not get it.

Every setting can also have:

- `help`: one or two plain sentences on what it does. Write it for someone who has never run a
  server. The built-in templates must have it on every setting.
- `recommended`: the value to pick when unsure, shown under the setting. Numbers, switches and
  choices use `default` when it is left out.
- `perServer: true`: belongs to one server (its name, passwords, world), so presets leave it out.
  Always on for settings whose key or target looks like a password, and for `steamAccount`.

A `string` setting can also have:

- `editor`: a richer control in the web form. `curseforgeMods` edits a comma-separated list of
  CurseForge project IDs in load order, with mod names when the panel has a CurseForge key.
  `track` and `trackLayout` pick from the tracks uploaded to the server (they need a `content`
  section; `trackLayout` follows the setting whose key is `track`). Without uploaded content they
  stay text boxes.
- `suggestions`: values offered as a list (`[{value, label}]`) while any other value that fits
  `pattern` can still be typed. Each suggestion must fit `pattern`.

## Where setting values live

- A setting with a `target` is stored **only in that file**. The form reads it from the file and
  writes back just that key, keeping comments, order and keys the panel does not know. Edits made
  in the panel's config file view or over SFTP show up in the form.
- A setting without a `target` (server type, version, memory, Java arguments) is stored by the
  panel.
- `managed` keys are rewritten before every start, so the panel's ports and RCON password always
  match what the game uses.

## Containers

Every instance runs in its own container, created from `runtime.image` with:

- the instance's data directory bind-mounted at `/data` (also the working directory);
- the panel's own user and group ID (never root), all capabilities dropped,
  `no-new-privileges`, a read-only root filesystem and a 512 MiB `/tmp`;
- its own bridge network, with only `public` ports published on the host;
- the memory limit from `runtime.memory` and a limit of 4096 processes.

So images must work as an arbitrary non-root user with a read-only root filesystem, writing only
to `/data` and `/tmp`.

## More template sections

These sections are optional. The Bedrock and Assetto Corsa templates in `templates/` use them;
read those files for complete, working examples.

### Networking: `runtime.network`

`network: host` runs the container in the host's network instead of its own bridge network.
Ports are then not published by Docker; the game listens directly on the host. Use it only when
the game cannot work otherwise (Bedrock must announce its real address and answer LAN
broadcasts), because the container can then reach everything that listens on the host's
`127.0.0.1`. See decision D30.

### Ports that belong together: `follows`

For games that take one number for two ports. The second is always the first plus `plus`, and
people only choose the first:

```yaml
ports:
  - {name: game, label: Game, protocol: udp, default: 2456, public: true}
  - {name: query, label: Server list, protocol: udp, default: 2457, public: true, follows: game, plus: 1}
```

### Stopping with a signal: `lifecycle.stop.signal`

Without a `command`, the game gets `SIGTERM`. Set `signal: SIGINT` for games that save only then
(Valheim).

### Many values in one ini entry

Unreal Engine games can put all settings in one entry: `OptionSettings=(ExpRate=1.0,ServerName="x")`.
Name one of them in parentheses, with quotes when the game wants the value in quotes:
`SECTION.OptionSettings(ExpRate)` or `SECTION.OptionSettings("ServerName")`. Quotes and line breaks
are left out of values, because the format cannot hold them.

### Console: `console.input`

`stdin` (commands are typed into the game's console), `rcon` (commands go over RCON) or `none`
(the server takes no commands; the console only shows output).

### Downloads with SteamCMD: `installer: steamcmd`

```yaml
installer: steamcmd
steam:
  app: 2430930                # the dedicated server's Steam app ID
  platform: windows           # force Windows files (servers run under Wine or Proton)
  accountSetting: steam_account   # a steamAccount setting; omit for an anonymous login
  betaSetting: branch         # optional: a setting holding a beta branch name
  validate: false             # check every file after downloading (it also undoes your edits)
  remove: [ShooterGame/Binaries/Win64/steamclient64.dll]   # deleted after each download
```

SteamCMD runs in the built-in `hearthkeep/steamcmd` image with the server's folder as its install
folder. Each Steam login gets its own folder on the node (`/var/lib/hearthkeep/steam/<login>`),
which keeps SteamCMD's own files and the login Steam remembers, so Steam Guard rarely asks for a
code twice. When it does ask, the server's page asks the person installing. With
`accountSetting` and an `upload` section, a server with no account chosen uses uploaded files
instead.

### Downloads from the web: `installer: download`

For servers that are one file or one archive. List fixed versions with their checksums, newest first:

```yaml
installer: download
download:
  versions:
    - id: "1449"
      url: https://example.com/server-1449.zip   # https only, also after redirects
      sha256: 0123…                              # required: sha256sum of the file
  from: "{{ .Install.version }}/Linux"   # unpack only this folder of the archive
  keep: [serverconfig.txt]               # files an update must not overwrite
  executable: [server.x86_64]            # programs, when the archive forgets to mark them
```

or take the releases of a GitHub repository:

```yaml
download:
  github:
    repo: owner/name
    asset: 'server\.debian\.12\.x86_64'   # regular expression for the whole file name; one match per release
  path: server                          # where a file that is not an archive goes
  executable: [server]
```

GitHub publishes a checksum for files uploaded since June 2025; older releases are shown but cannot
be installed. `.zip`, `.tar`, `.tar.gz` and `.tgz` are unpacked, everything else is saved as `path`.

With a string setting `version` (`default: latest`, `reinstall: true`) users can choose the version, and
the panel looks for updates. Without it, the newest version is installed.

### Built-in images

`runtime.image` may name `hearthkeep/wine` (Wine with a virtual display), `hearthkeep/proton`
(GE-Proton), `hearthkeep/steamlinux` (Debian with the libraries native Steam servers load) or
`hearthkeep/steamcmd`. The panel builds them on the node the first time a server
needs them (from `images/` in this repository; it takes a few minutes and downloads from Debian,
Valve and GitHub). The Wine and Proton images run the start command as a Windows program, and
print the file named by the `HK_LOG_FILE` environment variable in the console, for games that
log to a file instead of their console:

```yaml
runtime:
  image: hearthkeep/proton
  workdir: ShooterGame/Binaries/Win64      # relative to /data
  env:
    HK_LOG_FILE: /data/ShooterGame/Saved/Logs/ShooterGame.log
```

### Folders shared between servers: `runtime.cluster`

```yaml
runtime:
  cluster: "{{ .Settings.cluster_id }}"
```

Servers whose expression gives the same name share a folder, mounted at `/cluster`
(`/var/lib/hearthkeep/clusters/<name>` on the node). Empty means no shared folder. Names are
letters, digits, `-` and `_`. ARK uses it to move characters between maps. Shared folders are not
part of any server's backups.

### Files the panel writes once: `files`

```yaml
files:
  - path: cfg/server_cfg.ini    # written only if the file does not exist yet
    content: |
      [SERVER]
      NAME=My server
```

### JSON config files and text encodings

```yaml
configFiles:
  - path: server/cfg/settings.json
    format: json                 # properties, ini, yaml or json
    encoding: utf16le            # utf8 (default), utf8bom, utf16le, utf16le-nobom, utf16be
    lockedWhileRunning: true     # the game rewrites it: edit only while the server is stopped
```

JSON keys are dotted paths; numbers pick array elements (`sessions.0.sessionDurationMinutes`).
A file keeps the encoding it has on disk; `encoding` is for files the panel creates (including
`files` seeds). A `bool` setting written to a key that holds `0` or `1` keeps it a number. With
`lockedWhileRunning`, saving a setting stored in that file, or editing the file, is refused
while the server runs.

### Program the user uploads: `upload`

For servers the panel cannot download, or (with `installer: steamcmd`) when no Steam account is
chosen. The instructions are shown on the server's overview, and
the server does not start until every path in `requires` exists.

```yaml
upload:
  instructions: |
    Copy the "server" folder from your game install into this server's files.
  requires: [acServer]
```

### Players

Besides RCON (`command` + `pattern`), players can come from the console or a status page:

```yaml
players:
  log:                          # regular expressions with a (?P<name>…) group
    join: 'Player connected: (?P<name>[^,]+), xuid: (?P<xuid>\d+)'
    leave: 'Player disconnected: (?P<name>[^,]+)'
    maxSetting: max_players     # the setting that holds the player limit
# or a count only (ACC logs "3 client(s) online"):
  log:
    count: '(?P<online>\d+) client\(s\) online'
# or join lines with a count, when nothing says who left (Valheim):
  log:
    join: 'Got character ZDOID from (?P<name>.+?) : '
    count: 'Connections (?P<online>\d+) ZDOS'
# or an RCON command whose reply has one line per player:
  command: ListPlayers
  each: '^\d+\.\s*(?P<name>.+?),'
  maxSetting: max_players
# or
  http:
    port: http                  # a port name from `ports`
    path: /INFO
    online: clients             # JSON keys for the counts
    max: maxclients
```

### Backups while running: `lifecycle.save.query` and `backup.program`

`save.disable` / `save.enable` pause and resume saving. With `query`, the panel sends the command
until a line matches `ready`, then reads the next line as `path:length, path:length, …`
(relative to `dir`) and copies exactly those files at those lengths.

```yaml
lifecycle:
  save:
    disable: save hold
    enable: save resume
    query:
      command: save query
      ready: 'Data saved\. Files are now ready to be copied\.'
      dir: worlds
      timeoutSeconds: 60
backup:
  program: [bedrock_server, definitions/]   # left out of backups, kept on restore
```

### Start stages: `lifecycle.stages`

What the panel shows while a server starts. Each pattern is matched against the game's console
lines until the `ready` line. Named groups are optional: `done` and `total` count things such as
mods, `percent` moves the bar. `count` is a second pattern: every line that matches it adds one to
`done`.

```yaml
lifecycle:
  stages:
    - label: Loading mods
      pattern: 'Loading mod (?P<done>\d+) of (?P<total>\d+)'
    - label: Loading the world
      pattern: 'Preparing spawn area: (?P<percent>\d+)%'
```

### Known problems: `problems`

Explains a crash in plain words. The first pattern that matches the last run's console wins; a
named group can be used as `{name}` in `title` and `fix`. With `minor: true` it is shown while the
server starts and runs, for problems that do not stop it. A taken port, a full disk, too little
memory and missing Wine are known without it.

```yaml
problems:
  - pattern: "Could not load plugin '(?P<file>[^']+)'"
    title: 'The plugin file {file} could not be loaded'
    fix: Update or remove it on the Mods tab.
    minor: true
```

### Memory: `runtime.memory.typicalMiB`

What a server normally uses, for the check before a start. Without it, the memory `setting` counts.

### Waking up: `lifecycle.sleep`

Lets a stopped server start when someone joins. Works only for Minecraft Java's protocol: `port`
must be a public port with `probe: minecraft-java`, and the template needs `players`.

```yaml
lifecycle:
  sleep: { port: game, maxPlayersSetting: max_players }
```

### Player lists: `access`

Shows the Players tab with an allow list and/or a permissions list stored in JSON files. If
`reload` is set, the panel sends that console command after saving, while the server runs.

```yaml
access:
  allowlist: { path: allowlist.json, reload: allowlist reload }
  permissions: { path: permissions.json, reload: permission reload }
  levels: [visitor, member, operator]
```

Minecraft Java's files have their own format:

```yaml
access:
  format: java
  allowlist: { path: whitelist.json, reload: whitelist reload }
  operators: { path: ops.json }
  bans: { path: banned-players.json }
  setting: white_list       # the setting that turns the whitelist on
  onlineSetting: online_mode  # off: account IDs are made from the name
```

### Buttons on the Players tab: `players.actions`

Commands for one player. `.Player.Name` and `.Player.ID` are filled in after they matched
`namePattern` and `idPattern`; line breaks, quotes and `;` are refused in any case. Use the ID
where the game accepts it, because players choose their own names.

```yaml
players:
  namePattern: '^\.?[A-Za-z0-9_]{1,16}$'
  actions:
    kick: 'kick {{ .Player.Name }}'
    ban: 'ban {{ .Player.Name }}'
```

### Instructions for players: `join`

One guide per kind of device, shown on the "How to join" tab and its public page. A guide is left
out when the server does not have its port, and a step when it is empty.

```yaml
join:
  passwordSetting: password   # only "a password is needed" is shown, never the password
  guides:
    - title: PC
      port: game
      address: split           # host and port apart; "none" if players search by name
      steps:
        - 'Type {{ .Join.Host }} as the address and {{ .Join.Port }} as the port.'
```

### Players of another edition: `bridge`

A switch that installs add-ons and gives the server more ports. The ports are marked
`optional: true`, so a new server does not get them.

```yaml
bridge:
  ports: [bedrock, bedrock_udp]  # the first is the one players type
  config:                        # kept while the switch is on
    - { file: server.properties, key: enforce-secure-profile, "on": "false", "off": "true" }
  addons:
    - flavors: [paper, purpur]
      mods:
        - { source: modrinth, project: wKkoqHrH, name: Geyser }
```

`.Addresses` in `start.command` holds the machine's addresses that players can reach.

### Add-on packs: `packs`

Shows the Packs tab. Uploaded `.mcpack`, `.mcaddon` and `.mcworld` files are unpacked into the
two pack folders and attached to the world named by the `worldSetting` setting.

```yaml
packs:
  behaviorDir: behavior_packs
  resourceDir: resource_packs
  worldsDir: worlds
  worldSetting: level_name
```

### Worlds: `worlds`

Adds the Worlds tab: import, download and switch Minecraft worlds.

```yaml
worlds:
  edition: java          # the format: java or bedrock
  dir: ""                # the folder that holds the world folders; empty is the data folder
  setting: level_name    # the string setting that names the world in use
```

### Mods and plugins: `mods`

Shows the Mods tab. Each entry applies to the server types (`flavors`, matched against the
installed flavor, or the `flavor` setting before the first install) it lists, and names the mod
sites to search. The first entry that fits is used.

```yaml
mods:
  - flavors: [fabric]
    dir: mods                 # where the .jar files go
    label: Mods               # or Plugins
    modrinth: {projectType: mod, loaders: [fabric]}
    curseforge: {class: 6, loader: 4}     # optional; needs a key
  - flavors: [paper]
    dir: plugins
    label: Plugins
    modrinth: {projectType: plugin, loaders: [paper, spigot, bukkit]}
    hangar: {platform: PAPER}
```

The panel keeps what it installed in `<dir>/.hearthkeep-mods.json` inside the server folder, so
backups, restores and clones keep it. A mod is turned off by renaming it to `<name>.disabled`.
Files put in the folder by hand are listed too, without a source. Downloads must come over HTTPS
from the mod sites' download hosts and match the checksum the site publishes.

### Cars, tracks and the grid: `content` and `entryList`

`content.dir` is where uploaded zip files of cars and tracks are unpacked (`cars/<id>/`,
`tracks/<id>/`). `entryList` turns on the grid editor; saving it also updates the car list and
the player limit in the server config.

```yaml
content:
  dir: content
entryList:
  path: cfg/entry_list.ini
  serverConfig: cfg/server_cfg.ini
  carsKey: SERVER.CARS
  maxClientsKey: SERVER.MAX_CLIENTS
```

## Sharing templates on GitHub

Put each game in its own folder of a public repository, as `my-game/template.yaml`. In the panel, an
admin opens **More games**, enters `owner/name`, reviews a template and adds it.

- The panel reads the newest commit and keeps its own copy of exactly the text that was reviewed. Later
  changes have no effect until an admin looks again, sees the differences and accepts them.
- `id` must be unique. A template cannot replace a built-in one, one in the templates folder, or one
  from another repository.
- `network: host` needs a second confirmation, because the game then shares the machine's network. Avoid it.
- Reviewers are warned about images that are not pinned. Write `image: name@sha256:…` to avoid that.
- Only `template.yaml` is used; templates cannot bring files of their own.
