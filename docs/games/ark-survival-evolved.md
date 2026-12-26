# ARK: Survival Evolved

The original ARK from 2015. Its server runs on Linux by itself, without Proton, and needs about half the memory of
[Survival Ascended](ark-survival-ascended.md). The download needs no Steam account.

**The two games do not mix.** Players with Survival Ascended cannot join a Survival Evolved server, and the other way around.

## Before you start

- **Memory:** 8 GiB is enough for most maps with a few friends. Genesis Part 2 needs about 12 GiB before anyone joins.
  Every player adds 50 to 150 MiB.
- **Disk:** about 25 GB per server.
- **First start:** the download takes a while. After that, a start takes about a minute or two.
- **Ports:** forward the game port, the number after it, and the server list port on your router, all UDP: 7777, 7778 and
  27015 when you keep the defaults. The game always uses the number after the game port, so the panel moves the two
  together. The RCON port stays private.

## Join

In Steam, open **View**, then **Game Servers**, then **Favorites**. Press **+** and type the address from **Players → How to
join**. It ends with the server list port, not the game port.

## Clusters

Give two or more servers the same **Cluster ID** to let players carry characters, items and creatures between them. The
servers share a folder on the machine. Use a hard-to-guess ID.

## Stopping

After **Stop** the world is saved at once, but the program needs about a minute more to end. That is normal for this game.

## Settings and config files

`GameUserSettings.ini` and `Game.ini` are in **Files → ShooterGame/Saved/Config/LinuxServer**. ARK rewrites them when it
stops, so the panel only lets you change them while the server is stopped. The panel sets the admin password itself. The
console page sends commands over RCON, such as `SaveWorld` and `ListPlayers`.

## Mods

The panel cannot install mods for this game yet. ARK downloads them itself, with an old Steam program that needs looser
safety rules than Hearthkeep gives games.

## Not checked yet

The panel was tested with the real server (version 361.7): install, start, settings, console and stop. Nobody has joined it
with the game yet. If the list of players stays empty while someone plays, please open an issue with the reply to
`ListPlayers` from the console page.
