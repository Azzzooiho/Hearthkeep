// SPDX-License-Identifier: AGPL-3.0-or-later

package nbt

import (
	"os"
	"testing"
)

func TestGameRules(t *testing.T) {
	for file, want := range map[string]map[string]any{
		"level-1.21.4.dat":      {"keepInventory": false, "doDaylightCycle": true, "randomTickSpeed": int64(3), "spawnChunkRadius": int64(2)},
		"level-1.21.11.dat":     {"keep_inventory": false, "advance_time": true, "random_tick_speed": int64(3)},
		"game_rules-26.4.1.dat": {"keep_inventory": false, "advance_time": true, "random_tick_speed": int64(3), "pvp": true},
	} {
		data, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		got, err := GameRules(data)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if len(got) < 40 {
			t.Errorf("%s: only %d rules", file, len(got))
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s = %v (%T), want %v", file, k, got[k], got[k], v)
			}
		}
	}
	if _, err := GameRules([]byte("not a world")); err == nil {
		t.Error("read a file that is no world")
	}
}
