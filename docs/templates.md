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
      - {value: vanilla, label: Vanilla}
      - {value: paper, label: Paper (plugins)}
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
| `.Secrets.<name>` | Generated secrets |
| `.Install.<key>` | What the installer recorded, e.g. `java`, `launch`, `version` |

Functions: `quote` (make a value one word when the command is split), `default`, `join`,
`lower`.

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
