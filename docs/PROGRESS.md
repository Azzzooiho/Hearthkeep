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
- Out of scope: backup features, notifications, new ARK features, multi-node, Velocity.

## Approvals given

| What | Decision |
|---|---|
| Overall plan | Approved |
| Home screen look | Send two or three working versions, continue with the best, keep it swappable until milestone 9 |
| Plugin bundles | HuskHomes; GriefPrevention, CoreProtect; GSit, AxGraves, HeadDB. Leave out what fails tests, add nothing else |
| Public join page | Separate listener with only the join page, on the DuckDNS name, port 8443, off by default |
| Crop growth | Our own Paper plugin (the existing Keep Me Growing uses fixed times and also ages animals) |
| Signing key | Keep the current one for now; replace it before others install Hearthkeep |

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
| 9 | Hearth animations and sounds, first-run tour, 2.0.0 release notes | Done: branch `claude/v3-9-hearth`, decisions D81 and D82 |

## Known problems

- The DuckDNS name in a join link reveals the home's internet address. The owner knows; the
  whitelist is what keeps strangers out.
- HeadDB (Cosy extras) had no version for Minecraft 26.3 and newer in December 2026. The panel shows it as
  "not ready yet" and offers it by itself once there is one.
- CurseForge modpacks are UNVERIFIED: nobody has tried them with a real API key.
- The public join page was tested with a pretend certificate authority, and against Let's Encrypt's test service up to
  the DNS check. Nobody has run it with a real DuckDNS name yet; that happens on the owner's machine.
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
