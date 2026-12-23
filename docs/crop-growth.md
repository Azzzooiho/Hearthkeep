# Offline crop growth: the maths

Minecraft only grows plants in parts of the world that are awake, near a player. The crop plugin
(`plugins/crop-growth`) works out what a field missed while it slept and lets it grow when somebody comes back. This page
explains how, with one worked example per crop. The examples are also the tests: `GrowthTest` checks the numbers, and
`make test-e2e-crops` grows real fields on real Paper servers and compares them.

Everything here was read from the server program of Minecraft 1.21.4, 1.21.11 and 26.4.1 (Paper builds, December 2026):
`ServerLevel.optimiseRandomTick` and the `randomTick` method of each plant. The plugin needs 1.21.5 or newer: up to
1.21.4 the game only gives random ticks near a player, even in areas that are awake for another reason, and the plugin
could not tell which time a field really missed.

## How the game grows plants

20 times a second (a *tick*), the game picks a few random blocks in every cube of 16 × 16 × 16 blocks and gives each a
**random tick**. How many it picks is the game rule *random tick speed*, normally 3. A cube has 4096 blocks. A plant that
gets a random tick then rolls its own dice: does it grow a stage or not?

So there are two steps, and the plugin treats them differently:

1. **How many random ticks did this plant miss?** The plugin works that out.
2. **What does each of them do?** The plugin does not know and does not guess. It hands the plant a real random tick
   (`Block.randomTick()`) and the game's own code decides, with the light, water, space and neighbours that are there.
   Paper's growth settings, other plugins that protect land, and future changes to the rules all keep working.

## Step 1: the number of missed random ticks

```
missed ticks  =  missed seconds × 20
average       =  missed ticks × random tick speed ÷ 4096  × growth speed in percent ÷ 100
```

With the normal speed of 3, that is about **52.7 per hour**, or one every 68 seconds.

That is an average. Two plants side by side get different numbers, as in the game. Rare events that happen
independently at a constant rate are a *Poisson process*: the waiting time to the next one is `−ln(1 − u)` for a random
number `u` between 0 and 1, measured in average waiting times. For each plant, the plugin draws waiting times until the
missed time is used up, and gives it a random tick for each. It stops early when the plant is fully grown. The exact
distribution would be binomial, but with a chance of 1 in 4096 the two cannot be told apart.

A sleeping field keeps the light it had. For growth the game looks at how much sky a plant can see, not at the time of
day, so nights make no difference.

## Step 2: what the game does with a random tick

In the examples, `L` is the average number of random ticks. If each one makes a plant grow with chance `p`, the number of
stages is Poisson distributed with average `L × p`, cut off at the last stage.

**Wheat, carrots, potatoes** have 7 stages to grow. They need light level 9. The chance depends on the field:

```
points  =  1  +  3 if the farmland below is wet (1 if dry)
              +  0.75 for each of the 8 farmland blocks around it that is wet (0.25 if dry)
points are halved if the same crop grows both beside it (east or west) and before or behind it (north or south),
           or on a diagonal
chance  =  1 ÷ (rounded down(25 ÷ points) + 1)
```

A wet field with rows of different crops has 10 points and a chance of 1/3. A wet field full of one crop has 5 points and
a chance of 1/6. A dry field in rows has 4 points and a chance of 1/7.

| Crop | Example | Average ticks `L` | Chance `p` | Average stages | Fully grown |
|---|---|---|---|---|---|
| Wheat | rows, wet, 20 minutes | 17.58 | 1/3 | 5.34 of 7 | 37.1 % |
| Carrots | full field, wet, 20 minutes | 17.58 | 1/6 | 2.91 of 7 | 3.0 % |
| Potatoes | rows, dry, 20 minutes | 17.58 | 1/7 | 2.51 of 7 | 1.4 % |

*Wheat, step by step:* 20 minutes are 1200 seconds or 24,000 ticks. 24,000 × 3 ÷ 4096 = 17.58 random ticks. A third of
them grow the wheat: 5.86 stages. Some plants would get more than 7, which is the end, so the average is 5.34.

**Beetroot** has 3 stages and the same rule, but first ignores one random tick in three. In wet rows that makes 2/3 ×
1/3 = 2/9.

| Beetroot | rows, wet, 15 minutes | 13.18 | 2/9 | 2.30 of 3 | 56.1 % |
|---|---|---|---|---|---|

**Nether wart** has 3 stages and always a chance of 1/10. It needs no light.

| Nether wart | 30 minutes | 26.37 | 1/10 | 2.16 of 3 | 49.1 % |
|---|---|---|---|---|---|

**Cocoa** has 2 stages and always a chance of 1/5.

| Cocoa | 10 minutes | 8.79 | 1/5 | 1.35 of 2 | 52.4 % |
|---|---|---|---|---|---|

**Sweet berries** have 3 stages and a chance of 1/5 when the block above has light level 9.

| Sweet berries | 15 minutes | 13.18 | 1/5 | 2.16 of 3 | 49.1 % |
|---|---|---|---|---|---|

**Sugar cane** counts instead of rolling dice. Each random tick on the top block adds one to a hidden counter, and the
16th grows a new block, up to 3 high. So a cane needs 16 random ticks for the second block and 32 for the third.

| Sugar cane | one block, 30 minutes | 26.37 | every 16th | 1.15 blocks more | 15.8 % |
|---|---|---|---|---|---|

*Step by step:* the chance of at least 16 random ticks when 26.37 are average is 98.8 %, and of at least 32 it is 15.8 %.
Together that is 1.15 new blocks on average.

**Cactus** counts the same way. From Minecraft 1.21.5 on, a cactus may also grow a flower halfway, at the 9th random
tick, with a chance of 10 %. A cactus with a flower stops growing.

| Cactus | one block, 20 minutes, no flowers | 17.58 | every 16th | 0.68 blocks more | 0.1 % |
|---|---|---|---|---|---|
| **Cactus** | the same with flowers | 17.58 | 9 in 10 of those | 0.61 blocks more | |

**Melon and pumpkin stems** have 7 stages and grow like wheat. A fully grown stem uses the same chance to pick one of its
four sides, and grows its fruit there if that place is free and the ground is right. A stem with four free sides
therefore needs 8 successes.

| Stems | rows, wet, four free sides, 40 minutes | 35.16 | 1/3 | 6.91 of 7 | with fruit: 89.7 % |
|---|---|---|---|---|---|

## Limits, on purpose

- **At most 24 hours** are caught up, unless you choose another limit. A growth speed in percent can slow it down or
  speed it up, only for the missed time.
- **Never twice.** The time up to which a field is settled is saved inside the field's own piece of the world (its
  chunk), together with its plants. If the server crashes, the plants and that time go back together. While a field is
  awake, the plugin claims half a minute in advance, so a crash can cost a field up to 30 seconds of growth, but never
  give it some twice.
- **No pile of items.** A cactus with a block next to its top breaks when it grows and drops an item. The plugin
  does not grow it there, or a cactus farm would spill hundreds of items at once.
- **Water does not run dry.** Farmland keeps the water it had when the field fell asleep.
- **No lag.** All fields together get 2 milliseconds per tick, so a very large farm grows over a few seconds.
- **Only known fields.** The plugin notices a field when somebody plants something in it or a plant grows in it, and
  counts from then on. Wild plants nobody ever came near are not touched.
- **Not included:** trees (they could grow into your buildings), animals, furnaces, hoppers, monsters and redstone.
