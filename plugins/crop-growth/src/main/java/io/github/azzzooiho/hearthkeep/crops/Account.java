// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

/**
 * The time of one field, saved with its chunk. Everything before "until" is settled: the plants have grown in that time or
 * it is part of "owed", which they still have to get. Times are in milliseconds.
 */
record Account(long until, long owed) {
    /** While a field is awake, this much is claimed in advance. A crash can lose it, but never give it twice. */
    static final long CLAIM = 30_000;
    /** Claimed for a field that has just been loaded, until the first look at whether it is awake. */
    static final long FIRST_CLAIM = 2_000;

    /** From the numbers saved with a chunk. A time in the future comes from a wrong clock and counts as now. */
    static Account of(long[] saved, long now) {
        if (saved == null || saved.length != 2) {
            return new Account(now, 0);
        }
        return new Account(saved[0] > now + 2 * CLAIM ? now : saved[0], Math.max(0, saved[1]));
    }

    long[] save() {
        return new long[] {until, owed};
    }

    /** Adds the time since the last look to what is owed, but never more than max, and claims some in advance. */
    Account settle(long now, long claim, long max) {
        long missed = Math.max(0, now - until);
        return new Account(Math.max(until, now + claim), Math.min(max, owed + Math.min(missed, max)));
    }

    /** For a field that falls asleep now: gives back what was claimed in advance. */
    Account sleep(long now) {
        return new Account(Math.min(until, now), owed);
    }

    /** After the plants got what they were owed. */
    Account paid() {
        return new Account(until, 0);
    }
}
