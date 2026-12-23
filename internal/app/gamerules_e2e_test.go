// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"net/url"
	"testing"
	"time"
)

// TestMinecraftGamerules changes game rules on real servers of different
// ages: while they run, while they rest, and per dimension on Paper. It has
// the same needs as TestMinecraftEndToEnd.
func TestMinecraftGamerules(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_MINECRAFT")
	newest, _ := e2eVersions(t, p, "vanilla", 1)
	paper, _ := e2eVersions(t, p, "paper", 1)
	for _, c := range []struct{ flavor, version, keep string }{
		{"vanilla", "1.21.4", "keepInventory"},
		{"vanilla", "1.21.11", "keep_inventory"},
		{"vanilla", newest, "keep_inventory"},
		{"paper", "1.21.4", "keepInventory"},
		{"paper", paper, "keep_inventory"},
	} {
		t.Run(c.flavor+" "+c.version, func(t *testing.T) {
			p.t = t
			base := e2eServer(t, p, c.flavor, c.version)
			if c.flavor == "paper" {
				// Paper fetches this file itself when it can.
				sendE2E(t, p, base+"/files/upload?path="+url.QueryEscape("cache/mojang_"+c.version+".jar"), mojangJar(t, c.version))
			}
			testGamerules(t, p, base, c.flavor == "paper", c.keep)
		})
	}
}

func testGamerules(t *testing.T, p *testPanel, base string, perDimension bool, keep string) {
	start := func() {
		t.Helper()
		p.mustDo(202, "POST", base+"/actions/start", nil)
		waitFor(t, p, base, "ready", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
	}
	stop := func() {
		t.Helper()
		p.mustDo(202, "POST", base+"/actions/stop", nil)
		waitFor(t, p, base, "stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	}
	// rule returns a rule in the dimension with the given number.
	rule := func(dim int, name string) map[string]any {
		t.Helper()
		sets := p.mustDo(200, "GET", base+"/gamerules", nil)["sets"].([]any)
		if want := map[bool]int{false: 1, true: 3}[perDimension]; len(sets) != want {
			t.Fatalf("%d sets of rules, want %d", len(sets), want)
		}
		rules := sets[dim].(map[string]any)["rules"].([]any)
		for _, x := range rules {
			r := x.(map[string]any)
			if r["group"] == "other" {
				t.Logf("not described yet: %v", r["name"])
			}
			if r["name"] == name {
				return r
			}
		}
		t.Fatalf("no %s in %d rules", name, len(rules))
		return nil
	}
	set := func(dim, name string, on bool) {
		t.Helper()
		c := map[string]any{"rule": name, "enabled": on}
		if dim != "" {
			c["dimension"] = dim
		}
		p.mustDo(200, "PUT", base+"/gamerules", map[string]any{"changes": []any{c}})
	}
	fall := map[bool]string{true: "fall_damage", false: "fallDamage"}[keep == "keep_inventory"]
	first, second, last := "", "", 0
	if perDimension {
		first, second, last = "minecraft:overworld", "minecraft:the_nether", 1
	}

	if s := p.mustDo(200, "GET", base+"/gamerules", nil)["sets"].([]any); len(s) != 0 {
		t.Fatalf("rules before there is a world: %v", s)
	}
	start()
	stop()
	if r := rule(0, keep); r["enabled"] != false || r["defaultEnabled"] != false {
		t.Fatalf("a fresh world: %v", r)
	}

	set(first, keep, true) // waits
	if r := rule(0, keep); r["enabled"] != true || r["waiting"] != true {
		t.Fatalf("while resting: %v", r)
	}
	start()
	for i := 0; rule(0, keep)["waiting"] == true; i++ {
		if i > 30 {
			t.Fatal("the waiting rule was not used")
		}
		time.Sleep(time.Second)
	}
	if perDimension {
		if r := rule(1, keep); r["enabled"] != false {
			t.Fatalf("the Nether changed too: %v", r)
		}
	}
	set(second, fall, false) // live
	stop()

	// What the game itself saved. The remembered changes are older.
	if r := rule(0, keep); r["enabled"] != true || r["waiting"] == true {
		t.Fatalf("not saved: %v", r)
	}
	if r := rule(last, fall); r["enabled"] != false || r["waiting"] == true {
		t.Fatalf("live change not saved: %v", r)
	}
}
