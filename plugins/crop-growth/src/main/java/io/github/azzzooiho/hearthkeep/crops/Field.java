// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

import org.bukkit.Chunk;
import org.bukkit.NamespacedKey;
import org.bukkit.persistence.PersistentDataType;

/** A loaded chunk with plants in it. */
final class Field {
    final Chunk chunk;
    private final NamespacedKey key;
    private Account account;
    boolean queued;

    Field(Chunk chunk, NamespacedKey key, Account account) {
        this.chunk = chunk;
        this.key = key;
        set(account);
    }

    Account account() {
        return account;
    }

    /** Saved with the chunk, so the plants and their time always belong together. */
    void set(Account a) {
        if (!a.equals(account)) {
            account = a;
            chunk.getPersistentDataContainer().set(key, PersistentDataType.LONG_ARRAY, a.save());
        }
    }

    void forget() {
        chunk.getPersistentDataContainer().remove(key);
    }

    /** Only these chunks get random ticks from the game. */
    boolean awake() {
        return chunk.getLoadLevel() == Chunk.LoadLevel.ENTITY_TICKING;
    }

    /** Plants look at the blocks around them; those must not have to be loaded for that. */
    boolean hasNeighbours() {
        for (int x = -1; x <= 1; x++) {
            for (int z = -1; z <= 1; z++) {
                if (!chunk.getWorld().isChunkLoaded(chunk.getX() + x, chunk.getZ() + z)) {
                    return false;
                }
            }
        }
        return true;
    }
}
