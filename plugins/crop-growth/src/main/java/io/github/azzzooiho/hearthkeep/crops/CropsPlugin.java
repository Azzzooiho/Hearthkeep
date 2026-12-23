// SPDX-License-Identifier: AGPL-3.0-or-later
package io.github.azzzooiho.hearthkeep.crops;

import java.util.ArrayDeque;
import java.util.EnumSet;
import java.util.HashMap;
import java.util.Map;
import java.util.Set;
import java.util.SplittableRandom;
import java.util.UUID;
import java.util.random.RandomGenerator;
import org.bukkit.Bukkit;
import org.bukkit.Chunk;
import org.bukkit.ChunkSnapshot;
import org.bukkit.GameRule;
import org.bukkit.NamespacedKey;
import org.bukkit.World;
import org.bukkit.block.Block;
import org.bukkit.command.Command;
import org.bukkit.command.CommandSender;
import org.bukkit.event.EventHandler;
import org.bukkit.event.EventPriority;
import org.bukkit.event.Listener;
import org.bukkit.event.block.BlockGrowEvent;
import org.bukkit.event.block.BlockPlaceEvent;
import org.bukkit.event.entity.EntityChangeBlockEvent;
import org.bukkit.event.world.ChunkLoadEvent;
import org.bukkit.event.world.ChunkUnloadEvent;
import org.bukkit.persistence.PersistentDataType;
import org.bukkit.plugin.java.JavaPlugin;

/**
 * Lets fields catch up on the growth they missed. It only keeps the time and counts; what a plant does with a random tick is
 * decided by the game. See docs/crop-growth.md.
 */
public final class CropsPlugin extends JavaPlugin implements Listener {
    /** Less than this waits until there is more. */
    private static final long WORTHWHILE = 60_000;
    /** How long all fields together may work in each tick. */
    private static final long BUDGET = 2_000_000;

    private record Key(UUID world, int x, int z) {
        static Key of(Chunk c) {
            return new Key(c.getWorld().getUID(), c.getX(), c.getZ());
        }
    }

    private final Map<Key, Field> fields = new HashMap<>();
    private final ArrayDeque<Field> waiting = new ArrayDeque<>();
    /** Not one of the newer kinds: small Java runtimes come without them. */
    private final RandomGenerator random = new SplittableRandom();
    private NamespacedKey key;
    /** The field whose plants are being looked for, and the one that grows. */
    private Field searching;
    private CatchUp growing;

    private long maxOwed;
    private int percent;
    private Set<Crop> crops = EnumSet.noneOf(Crop.class);

    @Override
    public void onEnable() {
        key = new NamespacedKey(this, "account");
        saveDefaultConfig();
        readSettings();
        getServer().getPluginManager().registerEvents(this, this);
        for (World w : Bukkit.getWorlds()) {
            for (Chunk c : w.getLoadedChunks()) {
                loaded(c);
            }
        }
        getServer().getScheduler().runTaskTimer(this, this::look, 20, 20);
        getServer().getScheduler().runTaskTimer(this, this::work, 1, 1);
    }

    @Override
    public void onDisable() {
        // The world is saved after this.
        finish();
        long now = System.currentTimeMillis();
        for (Field f : fields.values()) {
            f.set(f.account().sleep(now));
        }
        fields.clear();
        waiting.clear();
    }

    private void readSettings() {
        reloadConfig();
        maxOwed = Math.clamp(getConfig().getInt("max-hours", 24), 1, 24 * 7) * 3_600_000L;
        percent = Math.clamp(getConfig().getInt("speed-percent", 100), 1, 1000);
        crops = EnumSet.noneOf(Crop.class);
        for (Crop c : Crop.values()) {
            if (getConfig().getBoolean("crops." + c.key, true)) {
                crops.add(c);
            }
        }
    }

    @Override
    public boolean onCommand(CommandSender sender, Command command, String label, String[] args) {
        if (args.length == 1 && args[0].equals("reload")) {
            readSettings();
            sender.sendMessage("Hearthkeep crops: settings read.");
            return true;
        }
        if (args.length == 1 && args[0].equals("status")) {
            int busy = waiting.size() + (searching != null ? 1 : 0) + (growing != null ? 1 : 0);
            sender.sendMessage("Hearthkeep crops: " + fields.size() + " fields loaded, " + busy + " catching up.");
            return true;
        }
        return false;
    }

    // Keeping the time.

    @EventHandler
    public void onLoad(ChunkLoadEvent e) {
        loaded(e.getChunk());
    }

    private void loaded(Chunk c) {
        long[] saved = c.getPersistentDataContainer().get(key, PersistentDataType.LONG_ARRAY);
        if (saved == null) {
            return;
        }
        long now = System.currentTimeMillis();
        Field f = new Field(c, key, Account.of(saved, now).settle(now, Account.FIRST_CLAIM, maxOwed));
        fields.put(Key.of(c), f);
        enqueue(f);
    }

    @EventHandler
    public void onUnload(ChunkUnloadEvent e) {
        Field f = fields.remove(Key.of(e.getChunk()));
        if (f == null) {
            return;
        }
        if (growing != null && growing.field == f) {
            finish();
        }
        waiting.remove(f);
        if (searching == f) {
            searching = null;
        }
        f.set(f.account().sleep(System.currentTimeMillis()));
    }

    /** Once a second: fields that are awake grow by themselves, so their time is settled. */
    private void look() {
        long now = System.currentTimeMillis();
        for (Field f : fields.values()) {
            if (!f.awake()) {
                continue; // its time goes on being owed
            }
            Account a = f.account();
            if (a.until() < now + Account.CLAIM / 4) {
                f.set(a.settle(now, Account.CLAIM, maxOwed));
                enqueue(f);
            }
        }
    }

    // Finding fields: somebody plants something, or something grows.

    @EventHandler(priority = EventPriority.MONITOR, ignoreCancelled = true)
    public void onPlace(BlockPlaceEvent e) {
        if (Crop.of(e.getBlockPlaced().getType()) != null) {
            found(e.getBlockPlaced());
        }
    }

    @EventHandler(priority = EventPriority.MONITOR, ignoreCancelled = true)
    public void onVillager(EntityChangeBlockEvent e) {
        if (Crop.of(e.getTo()) != null) {
            found(e.getBlock());
        }
    }

    @EventHandler(priority = EventPriority.MONITOR, ignoreCancelled = true)
    public void onGrow(BlockGrowEvent e) {
        if (Crop.of(e.getNewState().getType()) != null) {
            found(e.getBlock());
        }
    }

    private void found(Block b) {
        Chunk c = b.getChunk();
        fields.computeIfAbsent(Key.of(c), k -> {
            Field f = new Field(c, key, new Account(System.currentTimeMillis(), 0));
            if (f.awake()) {
                f.set(f.account().settle(f.account().until(), Account.CLAIM, maxOwed));
            }
            return f;
        });
    }

    // Catching up.

    private void enqueue(Field f) {
        if (!f.queued && f.account().owed() >= WORTHWHILE) {
            f.queued = true;
            waiting.add(f);
        }
    }

    private void work() {
        if (Bukkit.getServerTickManager().isFrozen()) {
            return;
        }
        if (growing == null && searching == null) {
            search();
        }
        if (growing != null && growing.run(System.nanoTime() + BUDGET)) {
            growing = null;
        }
    }

    private void finish() {
        if (growing != null) {
            growing.run(Long.MAX_VALUE);
            growing = null;
        }
    }

    /** Takes the next field that can grow now and looks for its plants beside the game. */
    private void search() {
        for (int i = waiting.size(); i > 0; i--) {
            Field f = waiting.poll();
            if (!f.hasNeighbours()) {
                waiting.add(f);
                continue;
            }
            searching = f;
            World w = f.chunk.getWorld();
            int minY = w.getMinHeight();
            int maxY = w.getMaxHeight();
            ChunkSnapshot snapshot = f.chunk.getChunkSnapshot(false, false, false);
            getServer().getScheduler().runTaskAsynchronously(this, () -> {
                int[] plants = CatchUp.find(snapshot, minY, maxY);
                if (isEnabled()) {
                    getServer().getScheduler().runTask(this, () -> start(f, plants));
                }
            });
            return;
        }
    }

    private void start(Field f, int[] plants) {
        if (searching != f) {
            return; // unloaded meanwhile; what it is owed is saved with it
        }
        searching = null;
        f.queued = false;
        if (plants.length == 0) {
            f.forget();
            fields.remove(Key.of(f.chunk));
            return;
        }
        Integer speed = f.chunk.getWorld().getGameRuleValue(GameRule.RANDOM_TICK_SPEED);
        double average = Growth.average(f.account().owed(), speed == null ? 0 : speed, percent);
        // Paid before the first plant grows: a crash in between can only lose time.
        f.set(f.account().paid());
        growing = new CatchUp(f, plants, average, crops, random);
    }
}
