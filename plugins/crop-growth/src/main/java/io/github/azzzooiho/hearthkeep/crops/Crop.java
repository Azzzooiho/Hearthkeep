// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

import org.bukkit.Material;

/** The plants that catch up, with their names in config.yml. */
enum Crop {
    WHEAT("wheat", Material.WHEAT, false),
    CARROTS("carrots", Material.CARROTS, false),
    POTATOES("potatoes", Material.POTATOES, false),
    BEETROOT("beetroot", Material.BEETROOTS, false),
    NETHER_WART("nether-wart", Material.NETHER_WART, false),
    SUGAR_CANE("sugar-cane", Material.SUGAR_CANE, true),
    CACTUS("cactus", Material.CACTUS, true),
    COCOA("cocoa", Material.COCOA, false),
    SWEET_BERRIES("sweet-berries", Material.SWEET_BERRY_BUSH, false),
    MELON("melon", Material.MELON_STEM, false),
    PUMPKIN("pumpkin", Material.PUMPKIN_STEM, false);

    final String key;
    final Material block;
    /** Grows by putting a new block on top. */
    final boolean tall;

    Crop(String key, Material block, boolean tall) {
        this.key = key;
        this.block = block;
        this.tall = tall;
    }

    static Crop of(Material m) {
        for (Crop c : values()) {
            if (c.block == m) {
                return c;
            }
        }
        return null;
    }
}
