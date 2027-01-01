# Progress

Read this and `git log` first when continuing the work. The code is the truth when the two disagree.

## v4: safe access, smart memory, move house

The brief came as a chat message in December 2026; the approved plan is summarised here.

- One branch and pull request per milestone, `claude/v4-<n>-<topic>`, merged when every check is green. The owner publishes
  each milestone as a release and tries it. **Stop after every milestone and wait for the owner's review.**
- Also stop for: the export file format (before building on it), and anything that could destroy worlds, data or settings on a
  real install, weaken security, or cost money. Test on throwaway servers only: friends have real worlds on the owner's.
- Out of scope: automatic or cloud backups, automatic game updates, push/email/Discord messages, multi-node, new games, new
  Minecraft or racing features.

| # | Content | Version | Status |
|---|---|---|---|
| 1 | Fixes from the security review, safety check page, start recording memory and permission use | 3.0.0 | Published and installed |
| 2 | playit.gg, moving away from port forwarding, Close the gates | 3.1.0 | Published and installed |
| 3 | Smart memory: suggestions and the shelf | 3.2.0 | Built and tested; waits for the owner's review |
| 4 | Move house: pack, unpack, settle in. File format first, for approval | 3.3.0 | |

### Decisions by the owner

| What | Decision |
|---|---|
| Racing games on playit.gg | Free plan. Say that they need the paid one; build that path but mark it "never tried" |
| Real playit.gg test | With a test key from the owner in GitHub's secrets |
| Fence: game servers reach the internet but not the home | All servers, existing ones too, with an exception per server |
| Container install | Complete too, with a separate helper container. Built as one-job containers (D96) |
| Root helper | One more job: write Hearthkeep's own firewall block. The read-only checks did not need root. No free text, never someone else's rules |
| Panel only for home and Tailscale | New installs close once the first account is made at home. Existing ones: a button, undone after 60 seconds unless confirmed |

### Tests with real machines

`test/gate/run.sh` (a stranger, a router and a device at home around a Debian machine), `test/upgrade/run.sh` (a real 3.1.0 in
use, updated) and `test/docker/run.sh` run in CI. From milestone 2 on, extend these instead of adding new machines.

`test/gate/run.sh` also has a stand-in for playit.gg's program and a sleeping server, and tries the gates with a router that shows
visitors' addresses and one that hides them. `make test-e2e-playit` (workflow "Real playit.gg tunnel") uses the real playit.gg
with the secret `PLAYIT_TEST_KEY`. Without the secret it is skipped with a warning.

**The real playit.gg test passed on 2026-12-31** with a free account: joining a Paper server over the internet, ordinary UDP
(what ARK needs), addresses for Bedrock servers and for Bedrock players on a Java server, real addresses, and removing it all. It found:
- playit.gg's page refuses link codes of more than 20 characters, so the Connect button had never worked. Fixed.
- A key from playit.gg's page for Docker may not make tunnels (`NotAllowedWithReadOnly`). The panel asks for the right kind;
  `test/playit/key.sh` makes one for the test, which lives in the secret `PLAYIT_TEST_KEY`.
- Ordinary UDP got no answer until the tunnel named the game (`software_description`). The exact reason was not logged.
- A tunnel with real addresses could not be switched off while the server ran. Fixed.

**Still never tried:** a Bedrock phone or console through playit.gg, ARK itself, the paid plan. A real friend joined the owner's server on
2026-12-31, and closing the old port and the gates worked with the owner's own router.

`make test-e2e-memory` runs a real Paper server with too much memory, the suggested memory and too little, and checks that every
suggestion is sensible and that the server is healthy with it. Only time and players are made up: a week cannot be waited for.

**Not tried yet for milestone 3:** suggestions from weeks of real play. The owner's server records since 3.0.0, so the first
real ones can come about a week after each server's first restart on that version.

### Findings of the security review of 2.7.0

| # | Problem | Status |
|---|---|---|
| S1 | Game servers can reach the panel and the home network | Fixed: the fence (D95). Bedrock cannot be fenced |
| S2 | The panel and SFTP answer everyone who can reach the machine | Fixed: the front door; existing installs choose (D95) |
| S3 | Docker's ports pass ufw and the panel does not say so | Fixed: own rules before Docker's, and the safety check shows it (D95, D97) |
| M1 | A named pipe made by a plugin hangs a file read | Fixed (D98) |
| M2 | Two-step login not suggested to admins; sensitive actions do not ask for the password again | Fixed; the suggestion is on the safety check (D97, D98) |
| M3 | One server or archive can fill the disk | Fixed (D98) |
| M4 | Slow connections are not limited | Fixed (D98) |
| M5 | The login limiter counts single IPv6 addresses; every failed try is a log row | Fixed (D98) |
| L | Images by name instead of digest; minimatch advisory in the web tools | Digest recorded per run (D99); minimatch updated |

# v3 progress

The brief is v3; the approved plan is summarised here.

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
