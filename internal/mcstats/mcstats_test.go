// SPDX-License-Identifier: AGPL-3.0-or-later

package mcstats

import (
	"testing"
	"time"
)

func TestCounts(t *testing.T) {
	c, err := Counts([]byte(`{"stats":{
		"minecraft:custom":{"minecraft:play_time":72000,"minecraft:deaths":3,"minecraft:walk_one_cm":5000,"minecraft:swim_one_cm":700,"minecraft:fall_one_cm":9999,"minecraft:mob_kills":4},
		"minecraft:mined":{"minecraft:stone":10,"minecraft:dirt":3,"minecraft:sand":2,"minecraft:clay":2,"minecraft:oak_log":1,"mod:thing":1},
		"minecraft:killed":{"minecraft:zombie":4}},"DataVersion":4671}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{PlayTime: 72000, Deaths: 3, Distance: 5700, Swum: 700, MobKills: 4, Mined: 19,
		"block:minecraft:stone": 10, "block:minecraft:dirt": 3, "block:minecraft:clay": 2, "mob:minecraft:zombie": 4}
	for k, n := range want {
		if c[k] != n {
			t.Errorf("%s = %d, want %d", k, c[k], n)
		}
	}
	if _, ok := c["block:mod:thing"]; len(c) != 12 || !ok && c["block:minecraft:oak_log"] != 1 {
		t.Errorf("only the top five blocks are kept: %v", c)
	}
	// Minecraft 1.12 and older.
	c, err = Counts([]byte(`{"stat.playOneMinute":1200,"stat.walkOneCm":300,"stat.mineBlock.minecraft.stone":7,"stat.killEntity.Zombie":2,"achievement.openInventory":1,"achievement.exploreAllBiomes":{"value":0,"progress":["Plains"]}}`))
	if err != nil || c[PlayTime] != 1200 || c[Distance] != 300 || c[Mined] != 7 || c["block:minecraft:stone"] != 7 || c["mob:minecraft:zombie"] != 2 {
		t.Errorf("old file: %v %v", c, err)
	}
	for _, bad := range []string{"", "[]", `{"stats":3}`, `{"other":1}`} {
		if _, err := Counts([]byte(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestFirsts(t *testing.T) {
	n, f, err := Firsts([]byte(`{
		"minecraft:story/enter_the_nether":{"criteria":{"entered_nether":"2024-05-01 20:11:02 +0200"},"done":true},
		"minecraft:end/kill_dragon":{"criteria":{},"done":false},
		"minecraft:adventure/kill_all_mobs":{"criteria":{"minecraft:wither":"2024-06-01 00:00:00 +0000","minecraft:zombie":"2024-05-01 00:00:00 +0000"},"done":false},
		"minecraft:recipes/misc/charcoal":{"criteria":{"has_log":"2024-05-01 20:11:02 +0200"},"done":true},
		"DataVersion":3839}`))
	if err != nil || n != 1 {
		t.Fatalf("done %d, %v", n, err)
	}
	if got := time.Unix(f[FirstNether], 0).UTC().Format(time.DateTime); got != "2024-05-01 18:11:02" {
		t.Errorf("nether: %s", got)
	}
	if f[FirstWither] == 0 || f[FirstDragon] != 0 || len(f) != 2 {
		t.Errorf("firsts: %v", f)
	}
}

func TestDeath(t *testing.T) {
	for line, want := range map[string][2]string{
		"[12:00:00] [Server thread/INFO]: Bob fell from a high place":                            {"Bob", DiedFalling},
		"[12:00:00 INFO]: Bob hit the ground too hard whilst trying to escape Zombie":            {"Bob", DiedFalling},
		"[12:00:00 INFO]: .Tim_203 fell off some vines":                                          {".Tim_203", DiedFalling},
		"[12:00:00] [Server thread/INFO] [minecraft/DedicatedServer]: Bob tried to swim in lava": {"Bob", DiedLava},
		"[12:00:00 INFO]: Bob fell out of the world":                                             {"Bob", DiedVoid},
		"[12:00:00 INFO]: Bob drowned":                                                           {"Bob", DiedDrowning},
		"[12:00:00 INFO]: Bob was blown up by Creeper":                                           {"Bob", DiedCreeper},
		"[12:00:00 INFO]: Bob was slain by Zombie":                                               {},
		"[12:00:00 INFO]: Bob joined the game":                                                   {},
		"[12:00:00 INFO]: <Eve> Bob fell from a high place":                                      {},
		"[12:00:00 INFO]: [Eve] Bob fell from a high place":                                      {},
		"[12:00:00 INFO]: * Eve fell from a high place":                                          {},
		"[12:00:00 INFO]: [Not Secure] <Eve> hi: Bob fell from a high place":                     {},
		"Bob fell from a high place":                                                             {},
	} {
		if n, c := Death(line); n != want[0] || c != want[1] {
			t.Errorf("%s: got %q %q", line, n, c)
		}
	}
}
