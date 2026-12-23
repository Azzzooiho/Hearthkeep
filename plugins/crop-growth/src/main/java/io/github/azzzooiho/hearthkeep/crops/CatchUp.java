// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

import java.util.Set;
import java.util.random.RandomGenerator;
import java.util.stream.IntStream;
import org.bukkit.ChunkSnapshot;
import org.bukkit.block.Block;
import org.bukkit.block.BlockFace;

/** Gives the plants of one field the random ticks they missed, a slice at a time. */
final class CatchUp {
    /** A tall plant whose top does not change in this many random ticks cannot grow any more. */
    private static final int STUCK = 200;

    final Field field;
    private final int[] plants;
    private final double average;
    private final Set<Crop> crops;
    private final RandomGenerator random;
    private int next;

    CatchUp(Field field, int[] plants, double average, Set<Crop> crops, RandomGenerator random) {
        this.field = field;
        this.plants = plants;
        this.average = average;
        this.crops = crops;
        this.random = random;
    }

    /** Finds the plants of a chunk; made to run beside the game. */
    static int[] find(ChunkSnapshot chunk, int minY, int maxY) {
        var found = IntStream.builder();
        for (int base = minY; base < maxY; base += 16) {
            if (chunk.isSectionEmpty((base - minY) >> 4)) {
                continue;
            }
            for (int y = base; y < base + 16; y++) {
                for (int z = 0; z < 16; z++) {
                    for (int x = 0; x < 16; x++) {
                        Crop c = Crop.of(chunk.getBlockType(x, y, z));
                        if (c == null) {
                            continue;
                        }
                        // Only the top of a tall plant grows.
                        if (c.tall && y + 1 < maxY && chunk.getBlockType(x, y + 1, z) == c.block) {
                            continue;
                        }
                        found.add((y - minY) << 8 | z << 4 | x);
                    }
                }
            }
        }
        return found.build().toArray();
    }

    /** Works until the deadline of System.nanoTime. Returns whether everything is done. */
    boolean run(long deadline) {
        int minY = field.chunk.getWorld().getMinHeight();
        while (next < plants.length) {
            int p = plants[next++];
            Block b = field.chunk.getBlock(p & 15, (p >> 8) + minY, p >> 4 & 15);
            Crop c = Crop.of(b.getType()); // it may have been harvested meanwhile
            if (c != null && crops.contains(c)) {
                var ticks = new Growth.Ticks(average, random);
                if (c.tall) {
                    growTall(b, c, ticks);
                } else {
                    grow(b, c, ticks);
                }
            }
            if (System.nanoTime() >= deadline) {
                break;
            }
        }
        return next >= plants.length;
    }

    private static void grow(Block b, Crop c, Growth.Ticks ticks) {
        while (b.getType() == c.block && b.getBlockData().isRandomlyTicked() && ticks.next()) {
            b.randomTick();
        }
    }

    private static void growTall(Block top, Crop c, Growth.Ticks ticks) {
        int same = 0;
        while (top.getType() == c.block && same < STUCK && ticks.next()) {
            Block above = top.getRelative(BlockFace.UP);
            // Where a cactus could not stand, it would break and drop items, again and again.
            if (!above.getType().isAir() || !above.canPlace(c.block.createBlockData())) {
                return;
            }
            var before = top.getBlockData();
            top.randomTick();
            if (above.getType() == c.block) {
                top = above;
                same = 0;
            } else if (top.getBlockData().equals(before)) {
                same++;
            } else {
                same = 0;
            }
        }
    }
}
