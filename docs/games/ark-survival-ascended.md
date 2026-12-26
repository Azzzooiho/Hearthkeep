# ARK: Survival Ascended

The ARK server only exists for Windows. Hearthkeep runs it with GE-Proton, in a container like
every other game. The download needs no Steam account.

## Before you start

- **Memory:** about 12 GiB for one map, more with many players or mods. Give the VM enough RAM
  (16 GiB or more for one map) and set the server's memory limit in its settings. Short of memory?
  [Compressed memory](../compressed-memory.md) may help.
- **Disk:** about 15 GB per server, plus the Proton image (about 2 GB, built once).
- **First start:** the first install builds the Proton and SteamCMD images and downloads the
  game, which can take 30 minutes or more. Proton then sets itself up on the first start.
- **Ports:** forward the game port (UDP, 7777 by default) on your router. The RCON port stays
  private; only the panel uses it.

## Crossplay

Tick who may join under **Settings → Who can join (crossplay)**. The panel turns this into ARK's
`-ServerPlatform` start option:

| Tick | Players on | ARK's name |
|---|---|---|
| PC (Steam) | Windows, through Steam | `PC` |
| PC (Xbox app / Microsoft Store) | Windows, through the Xbox app or Microsoft Store | `WINGDK` |
| Xbox | Xbox Series X and S | `XSX` |
| PlayStation 5 | PlayStation 5 | `PS5` |

For example Steam plus the Xbox app gives `-ServerPlatform=PC+WINGDK`. Players on Xbox and
PlayStation find the server in the in-game server list (unofficial servers), not by address.
Every mod you add must support every platform you allow, or console players cannot join.

## Mods

Put the CurseForge project IDs, separated by commas, in **Settings → Mods**, e.g.
`928708,929420`. The server downloads them when it starts. The Club ARK map needs mod
`1005639`.

## Clusters

Give two or more servers the same **Cluster ID** to let players carry characters, items and
dinosaurs between them through obelisks. The servers share a folder on the machine
(`/var/lib/hearthkeep/clusters/<ID>`). Use a hard-to-guess ID: ARK uses the ID to find other
servers of the cluster.

## Settings and config files

`GameUserSettings.ini` and `Game.ini` are in **Files → ShooterGame/Saved/Config/WindowsServer**.
ARK rewrites them when it stops, so the panel only lets you change them while the server is
stopped. The admin (RCON) password is set by the panel; the console tab sends commands over RCON
(`SaveWorld`, `ListPlayers`, `ServerChat hello`, `DestroyWildDinos`…).

## Not checked yet

The template lists in its comments what could not be tested without running ARK: the exact line
ARK prints when it is ready, the format of `ListPlayers`, and whether `DoExit` stops it cleanly.
If the server stays on "Starting" although players can join, that ready line is the cause;
please open an issue with the end of `ShooterGame.log`.
