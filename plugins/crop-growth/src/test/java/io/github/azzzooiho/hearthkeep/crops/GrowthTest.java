// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.SplittableRandom;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;

/** The worked examples of docs/crop-growth.md. */
class GrowthTest {
    private static final int PLANTS = 200_000;

    @ParameterizedTest
    @CsvSource({
        "60, 3, 100, 52.734",
        "20, 3, 100, 17.578",
        "1440, 3, 100, 1265.625",
        "20, 3, 50, 8.789",
        "20, 0, 100, 0",
        "20, 3, 0, 0",
        "-5, 3, 100, 0",
    })
    void average(int minutes, int speed, int percent, double want) {
        assertEquals(want, Growth.average(minutes * 60_000L, speed, percent), 0.001);
    }

    /** Points of a field as in the document, and the chance the game makes of them. */
    private static double chance(boolean wet, boolean crowded) {
        double points = 1 + (wet ? 3 : 1) + 8 * (wet ? 0.75 : 0.25);
        if (crowded) {
            points /= 2;
        }
        return 1 / (Math.floor(25 / points) + 1);
    }

    @Test
    void chances() {
        assertEquals(1 / 3.0, chance(true, false), 1e-9);
        assertEquals(1 / 6.0, chance(true, true), 1e-9);
        assertEquals(1 / 7.0, chance(false, false), 1e-9);
    }

    @ParameterizedTest(name = "{0}")
    @CsvSource({
        "wheat, 20, 0.33333333, 7, 5.343, 0.371",
        "carrots, 20, 0.16666667, 7, 2.915, 0.030",
        "potatoes, 20, 0.14285714, 7, 2.505, 0.014",
        "beetroot, 15, 0.22222222, 3, 2.298, 0.561",
        "nether wart, 30, 0.1, 3, 2.159, 0.491",
        "cocoa, 10, 0.2, 2, 1.352, 0.524",
        "sweet berries, 15, 0.2, 3, 2.159, 0.491",
        "stems, 40, 0.33333333, 7, 6.909, 0.946",
        "fruit, 40, 0.33333333, 8, 7.807, 0.897",
    })
    void rolling(String crop, int minutes, double chance, int stages, double wantAverage, double wantFull) {
        var random = new SplittableRandom(7);
        double average = Growth.average(minutes * 60_000L, 3, 100);
        long sum = 0;
        int full = 0;
        for (int i = 0; i < PLANTS; i++) {
            var ticks = new Growth.Ticks(average, random);
            int stage = 0;
            while (stage < stages && ticks.next()) {
                if (random.nextDouble() < chance) {
                    stage++;
                }
            }
            sum += stage;
            full += stage == stages ? 1 : 0;
        }
        assertEquals(wantAverage, sum / (double) PLANTS, 0.02, crop);
        assertEquals(wantFull, full / (double) PLANTS, 0.005, crop);
    }

    @ParameterizedTest(name = "{0}")
    @CsvSource({
        "sugar cane, 30, 0, 1.146, 0.158",
        "cactus, 20, 0, 0.680, 0.001",
        "cactus with flowers, 20, 0.1, 0.612, 0.001",
    })
    void counting(String crop, int minutes, double flower, double wantBlocks, double wantFull) {
        var random = new SplittableRandom(7);
        double average = Growth.average(minutes * 60_000L, 3, 100);
        long sum = 0;
        int full = 0;
        for (int i = 0; i < PLANTS; i++) {
            var ticks = new Growth.Ticks(average, random);
            int blocks = 0;
            int age = 0;
            while (blocks < 2 && ticks.next()) {
                if (age == 8 && random.nextDouble() < flower) {
                    break;
                }
                if (++age == 16) {
                    age = 0;
                    blocks++;
                }
            }
            sum += blocks;
            full += blocks == 2 ? 1 : 0;
        }
        assertEquals(wantBlocks, sum / (double) PLANTS, 0.01, crop);
        assertEquals(wantFull, full / (double) PLANTS, 0.005, crop);
    }

    @Test
    void nothingMissedIsNothing() {
        assertFalse(new Growth.Ticks(0, new SplittableRandom(1)).next());
        assertTrue(new Growth.Ticks(1000, new SplittableRandom(1)).next());
    }
}
