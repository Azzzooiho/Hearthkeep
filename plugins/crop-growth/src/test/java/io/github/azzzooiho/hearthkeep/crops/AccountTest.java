// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.SplittableRandom;
import org.junit.jupiter.api.Test;

class AccountTest {
    private static final long HOUR = 3_600_000;
    private static final long DAY = 24 * HOUR;

    @Test
    void missedTimeIsOwedOnce() {
        Account a = new Account(0, 0).settle(HOUR, Account.FIRST_CLAIM, DAY);
        assertEquals(HOUR, a.owed());
        a = a.settle(HOUR + 1000, Account.CLAIM, DAY); // still inside what was claimed
        assertEquals(HOUR, a.owed());
        a = a.paid().sleep(HOUR + 5000);
        assertEquals(new Account(HOUR + 5000, 0), a);
        assertEquals(HOUR, a.settle(2 * HOUR + 5000, 0, DAY).owed());
    }

    @Test
    void neverMoreThanTheLimit() {
        assertEquals(DAY, new Account(0, 0).settle(9 * DAY, 0, DAY).owed());
        assertEquals(DAY, new Account(0, DAY).settle(HOUR, 0, DAY).owed());
        assertEquals(DAY, new Account(Long.MIN_VALUE / 4, 0).settle(HOUR, 0, DAY).owed());
    }

    @Test
    void aWrongClockGivesNothing() {
        assertEquals(new Account(5000, 0), Account.of(new long[] {DAY, 0}, 5000));
        assertEquals(0, new Account(DAY, 0).settle(HOUR, 0, DAY).owed());
        assertEquals(new Account(5000, 0), Account.of(null, 5000));
        assertEquals(new Account(5000, 0), Account.of(new long[] {1}, 5000));
    }

    /** Whatever is saved whenever, and wherever the server crashes: grown and owed time never exceed the real time. */
    @Test
    void neverTwiceAlsoAfterCrashes() {
        for (int seed = 0; seed < 2000; seed++) {
            var random = new SplittableRandom(seed);
            long now = 0;
            long grown = 0;
            Account a = new Account(0, 0);
            long[] savedAccount = a.save();
            long savedGrown = 0;
            for (int step = 0; step < 60; step++) {
                boolean awake = random.nextInt(3) > 0;
                a = a.settle(now, Account.FIRST_CLAIM, DAY); // loaded
                int seconds = random.nextInt(200);
                boolean crash = random.nextInt(4) == 0;
                for (int s = 0; s < seconds; s++) {
                    now += 1000;
                    if (awake) {
                        grown += 1000;
                        if (a.until() < now + Account.CLAIM / 4) {
                            a = a.settle(now, Account.CLAIM, DAY);
                        }
                    }
                    if (random.nextInt(50) == 0) {
                        grown += a.owed();
                        a = a.paid();
                    }
                    if (random.nextInt(20) == 0) { // the world is saved
                        savedAccount = a.save();
                        savedGrown = grown;
                    }
                }
                if (crash) {
                    a = Account.of(savedAccount, now);
                    grown = savedGrown;
                } else {
                    a = a.sleep(now);
                    savedAccount = a.save();
                    savedGrown = grown;
                }
                now += random.nextInt(600_000);
                assertTrue(grown + a.owed() <= now, "seed " + seed + ": " + grown + " of " + now);
            }
            assertTrue(grown > now / 4, "seed " + seed + " lost too much: " + grown + " of " + now);
        }
    }
}
