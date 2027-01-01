# Smart memory

Hearthkeep watches what each server really needs and suggests giving it less or more. It never changes anything by itself: you
press the button, and it counts from the server's next restart. One tap undoes it.

## What it looks at

Every five seconds the panel reads numbers the system has anyway, and keeps one line per ten minutes. After a month these become
one line per day. For a server that runs all day that is about half a megabyte in all.

| Kind of game | What counts as "really needed" |
|---|---|
| Minecraft: Java Edition | What is still in use **after Java cleaned up**. A Java server takes all the memory it is given and keeps it, so what it holds says nothing |
| Minecraft: Bedrock, Assetto Corsa, Competizione | What the program itself holds, plus what was put away in compressed memory or swap. Files Linux keeps handy to be fast are not counted |
| ARK | The same |

These are signs of too little memory:

- the server ran out of memory and was stopped;
- Java stood still for cleaning at least 10% of the time, or a second in one go while nearly full;
- the memory was nearly full: 90% for Java after cleaning, 95% for other games.

Running out counts at once. The others count when they show in three stretches of ten minutes within two weeks. The first minutes
of a start don't count: starting is always hard work.

## When it suggests giving less

Only after **7 days**, **10 hours of play** and **as many players as usual**. Usual is the middle one of each day's highest
player count. Until then the page says "Still learning" and what is missing. For games whose players the panel can't see, 40 hours
of running stand in for the 10 hours of play.

Learning starts again after a big change: another version, server type, modpack, map, track, view distance or simulation distance.

Only Minecraft: Java Edition gets this suggestion. In the other games the setting is a ceiling: the program takes what it needs, and
a lower ceiling would free nothing. What the panel learned about them still makes "What fits?" more exact.

## The formula for Minecraft: Java Edition

1. **Need:** the highest of all ten-minute stretches. Each stretch counts with its lowest use after a clean-up. If Java made
   thorough clean-ups while the usual number of players was on, only stretches with one count, because otherwise old rubbish looks like need.
2. **Room to breathe:** half as much again, and at least 512 MB.
3. **Round up** to the next 512 MB.
4. Never less than the game's minimum, never less than half of what it has now in one step, and never as little as a server with
   the same setup had trouble with before.
5. If that is not at least a fifth less than now, it isn't worth a restart, and the panel says the memory is right.

The number is the memory for Java itself. On top of it the panel always gives a quarter and 512 MB for what Java needs besides.

**Why half as much again?** Measured in December 2026 with Java 25 under steady load: with 1.2 times the need, Java spent 16% of
the time cleaning and froze for almost a second. With 1.4 times it was 3% and a tenth of a second. With 1.7 times it was hardly better.

### Example: too much

A server has 6144 MB for Java. In eight days five people played for 12 hours. The highest need was 2600 MB.

- Room to breathe: half of 2600 is 1300, more than 512. 2600 + 1300 = 3900.
- Rounded up: 4096 MB.
- That is 2048 less than now, more than a fifth. **Suggestion: from 6144 to 4096 MB.** The whole server may then use
  4096 + 1024 + 512 = 5632 MB instead of 8192, so 2.5 GB more is left for others.

### Example: a small server

It has 4096 MB and never needed more than 700.

- Half of 700 is 350, less than 512. 700 + 512 = 1212, rounded up 1536 MB.
- Half of what it has now is 2048 MB, and it never goes lower in one step. **Suggestion: 2048 MB.**
- After you follow it, the panel first watches the server with 2048 MB, for as long as the first time. Only then it may suggest 1536.

### Example: about right

It has 4096 MB and needed 2200. 2200 + 1100 = 3300, rounded up 3584 MB. That is 512 less, an eighth. **No suggestion.**

## When it suggests giving more

- After running out: half as much again, because nobody knows how much was missing.
- After the other signs: a quarter more, and for Java at least the formula above.
- Rounded up to 512 MB for Java, to 256 MB for other games below 4 GB, to 128 MB below 1 GB.
- Never more than the machine can give one server. If it can't get more, the page says that and what else helps.
- If the server only has trouble since you followed a suggestion, the panel suggests **going back** instead.

### Example: Minecraft keeps cleaning up

It has 2048 MB, needed 1700, and in three stretches it cleaned 16% of the time.

- A quarter more: 2048 + 512 = 2560. The formula: 1700 + 850 = 2550, rounded up 2560.
- The higher of the two counts, and here they agree. **Suggestion: 2560 MB.**

### Example: ran out on its first day

It has 1024 MB. 1024 + 512 = 1536. **Suggestion: 1536 MB,** without waiting for a week.

### Example: Bedrock at its ceiling

It used 1000 of 1024 MB in three stretches. A quarter more is 1280 MB. **Suggestion: 1280 MB.**

## ARK

ARK needs what it needs, about 11 GB for one Ascended map, whatever you set. The panel never suggests a lower ceiling. It looks at
**when** you play instead.

### Example: ARK

In the last four weeks the server ran for 92 hours, and someone played for 12 of them, nearly always between 18:00 and 20:00. The
page says so, and offers to stop the server when nobody plays. That frees all its memory for the other hours.

## What fits?

"What fits?" (Panel settings, This machine) shows the machine's memory as a shelf with every server on it. It asks the same
calculation as the check before a server starts, so they always agree.

- **Room** = what is free now + what running servers hold - 512 MB that always stay free.
- **A server's size** = the most it held in four weeks with the memory it has now, plus 5%, never above its limit. That counts
  once the server ran for ten hours over three days and someone played. Before that: what the game usually needs, or what its last run needed if that is more.
- **They fit** when all sizes together are no more than the room. With less than a sixteenth of the machine's memory left, it says "tight".
- **Compressed memory** takes a quarter off servers that use it, at most half of what still fits in it.

### Example: what fits in 16 GB

The machine has 16 GB, 11 are free, and Survival runs and holds 4. Room: 11 + 4 - 0.5 = 14.5 GB. Debian and Hearthkeep use 1 GB.

- Survival (5) + Modded (8) = 13. That leaves 1.5 GB. **They fit.**
- Survival (5) + ARK (11) = 16. That is 1.5 GB too much. **They don't fit.**
- The same with compressed memory that can still free 2 GB: 16 - 2 = 14. That leaves 0.5 GB, less than a sixteenth of 16. **Tight.**

The panel only sees the machine it runs on. On Proxmox that is the part of the memory its virtual machine was given. It can't see
what Proxmox itself or other virtual machines use.
