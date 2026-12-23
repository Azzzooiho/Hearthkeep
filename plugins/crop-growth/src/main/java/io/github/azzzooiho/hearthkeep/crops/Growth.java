// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

import java.util.random.RandomGenerator;

/** How many random ticks a plant missed. The maths is explained in docs/crop-growth.md. */
final class Growth {
    private static final double TICKS_PER_MS = 20 / 1000.0;
    private static final int BLOCKS_PER_SECTION = 16 * 16 * 16;

    private Growth() {}

    /** The average number of random ticks one block gets in this time. */
    static double average(long ms, int randomTickSpeed, int percent) {
        if (ms <= 0 || randomTickSpeed <= 0 || percent <= 0) {
            return 0;
        }
        return ms * TICKS_PER_MS * randomTickSpeed / BLOCKS_PER_SECTION * percent / 100;
    }

    /** Hands out the random ticks of one block, one at a time, so that nothing is counted that is not needed. */
    static final class Ticks {
        private final RandomGenerator random;
        private double left;

        Ticks(double average, RandomGenerator random) {
            this.left = average;
            this.random = random;
        }

        /** Whether there is one more. */
        boolean next() {
            left += Math.log(1 - random.nextDouble()); // minus the waiting time to the next one
            return left > 0;
        }
    }
}
