# v3 progress

Read this and `git log` first when continuing the work. The brief is v3; the approved plan is
summarised here. The code is the truth when the two disagree.

## How v3 is built

- All nine milestones in one go, without a review stop after each (owner's decision, December 2026).
  One branch and pull request per milestone, `claude/v3-<n>-<topic>`. A finished pull request is
  merged when every check is green.
- One release at the end: 2.0.0. The owner publishes it (Actions → Release → Run workflow).
- Still ask before anything that could destroy worlds, data or settings on a real install, weaken
  security, or cost money.
- Out of scope for v3: backup features, notifications, new ARK features, multi-node, Velocity. The first two came in 2.1.

## Approvals given

| What | Decision |
|---|---|
| Overall plan | Approved |
| Home screen look | Send two or three working versions, continue with the best, keep it swappable until milestone 9 |
| Plugin bundles | HuskHomes; GriefPrevention, CoreProtect; GSit, AxGraves, HeadDB. Leave out what fails tests, add nothing else |
| Public join page | Separate listener with only the join page, on the DuckDNS name, port 8443, off by default |
| Crop growth | Our own Paper plugin (the existing Keep Me Growing uses fixed times and also ages animals) |
| Signing key | Replaced (decision D83): 2.0.1 brought the new key, 2.0.2 is signed with it and drops the old one |

## Milestones

| # | Content | Status |
|---|---|---|
| 1 | Wording and translation files, home screen, smart defaults | Merged (#19), decision D64 |
| 2 | Gamerules, plugin bundles, server personality | Merged (#20), decisions D65 to D67 |
| 3 | Modpacks | Merged (#21), decision D68 |
| 4 | Join requests, stats, leaderboards | Merged (#22), decisions D69 and D70 |
| 5 | Lag finder, pre-generation, live map | Merged (#23), decisions D71 to D74 |
| 6 | Race weekend builder, results, championships | Merged (#24), decisions D75 and D76 |
| 7 | Season reset, memories, yearly recap | Merged (#25), decisions D77 and D78 |
| 8 | Offline crop growth plugin | Merged (#26), decisions D79 and D80 |
| 9 | Hearth animations and sounds, first-run tour, 2.0.0 release notes | Merged (#27), decisions D81 and D82 |

## After v3

| Version | Content | Status |
|---|---|---|
| 2.0.1, 2.0.2 | New signing key, clearer join page | Published, decisions D83 and D84 |
| 2.6.0 | Compressed memory as a switch in Panel settings | Decision D92: the root helper gets this one extra job, asked for by the owner |
| 2.7.0 | ARK: Survival Evolved; a new look with the same colors | Decisions D93 and D94. No mods for this ARK yet; nobody has joined it with the game yet |
| 2.5.0 | Compressed memory for ARK, off by default | Decision D91 |
| 2.4.0 | A second way to install it: a Docker container | Published. Decision D90 |
| 2.3.0 | Live memory and CPU, every second | Published. Decision D89 |
| 2.2.0 | Simpler: grouped server pages, Panel settings, one place for the address, clearer errors | Published. Decision D88. The owner chose list A of a longer list; B (automatic daily backups, saving the panel itself, safety check, undo for deleted files), C and D are not planned yet |
| 2.1.0 | Backup disk (USB), messages to Discord | Published. Decisions D85 to D87. The owner chose USB disk and Discord; no better router help |

## Known problems

- Compressed memory is UNVERIFIED with ARK: the switch, the command and the limits are tested, but not how much ARK's
  memory shrinks or whether it stutters. The owner (16 GB machine, December 2026) will try it.
- The container version was run with Docker 29 on Linux, with a real Minecraft server, an update, a broken update and a
  power cut. Not tried: NAS systems, Podman, Docker without root, machines with SELinux, a real USB disk, and the
  Windows games (ACC, ARK) inside it.
- The backup disk was tested with virtual disks on Debian 12 and 13. No real USB disk was pulled out while copying, and
  the steps in Proxmox and Discord come from their documentation. The owner set both up with them (December 2026).
- The DuckDNS name in a join link reveals the home's internet address. The owner knows; the
  whitelist is what keeps strangers out.
- HeadDB (Cosy extras) had no version for Minecraft 26.3 and newer in December 2026. The panel shows it as
  "not ready yet" and offers it by itself once there is one.
- CurseForge modpacks are UNVERIFIED: nobody has tried them with a real API key.
- The public join page works with a real DuckDNS name and certificate on the owner's machine (December 2026).
- The lag finder was tried with crowds of animals on real servers. Its rules for hoppers, redstone, villagers and
  plugins come from the names in Minecraft's own program and were not all seen in a real slow server.
- spark had no version for Fabric 26.4.1 in December 2026; the panel says so there.
- Race weekends were tried on a real AssettoServer. Assetto Corsa's own server and the Competizione server need a Steam
  account that owns the game, so only their files are tested.
- A season's inventories were handed back on real servers and the files checked, but no real player has joined afterwards.
- Crop growth was measured on fields without players. No real player has watched a field catch up.
- Nobody has listened to the sounds yet; only their loudness was measured. The fire's cost on a real phone's graphics chip
  was not measured either.
- The tour was walked through in a browser with test data, not yet by a new owner on a fresh machine.
- Competizione results are UNVERIFIED: the sample in the tests is made by hand. A real result file from the owner would
  settle it.
