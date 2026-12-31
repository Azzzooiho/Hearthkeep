// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// TestMemoryAdviceOnRealServer runs a real Minecraft server under different
// loads and checks that what the panel says about its memory is sensible,
// and that the server is healthy with the memory the panel suggests.
//
// The measurements are real. Only time is not: what was measured is copied
// to the days before, with players, because the panel wants a week first.
func TestMemoryAdviceOnRealServer(t *testing.T) {
	p := newE2EPanelWith(t, "HEARTHKEEP_E2E_MEMORY", nil, func(o *Options) { o.MemoryStretch = 20 * time.Second })
	ctx := context.Background()
	body := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": "Memory", "templateId": "minecraft-java", "acceptEula": true,
		"settings": map[string]any{"flavor": "paper", "memory": 4096, "level_seed": "hearthkeep", "view_distance": 6},
		"ports":    map[string]any{"game": freeTCPPort(t)},
	})
	id := body["id"].(string)
	base := "/api/v1/instances/" + id
	t.Cleanup(func() {
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})
	waitFor(t, p, base, "install", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })

	// run starts the server, keeps areas of 256 chunks loaded with animals
	// in them, stops it, and returns what was recorded of the busy part. A
	// starved server may be too slow to do as it is told, or fall over.
	runs := 0
	run := func(areas, cows int, long time.Duration, starved bool) store.MemoryUse {
		t.Helper()
		if _, err := p.app.Store.DB.ExecContext(ctx, `DELETE FROM memory_use`); err != nil {
			t.Fatal(err)
		}
		p.mustDo(202, "POST", base+"/actions/start?force=true", nil)
		started := waitFor(t, p, base, "ready", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })["startedAt"]
		say := func(line string) {
			_, _, _ = p.do("POST", base+"/command", map[string]any{"line": line}, nil)
		}
		runs++
		say("kill @e[type=minecraft:cow]") // from the run before
		// One area at a time: Paper stops a server that is busy with one
		// command for a minute.
		for i := range areas {
			say(fmt.Sprintf("forceload add %d 0 %d 255", i*256, i*256+255))
			mark := fmt.Sprintf("run %d has area %d", runs, i+1)
			say("say " + mark)
			for n := 0; !strings.Contains(consoleText(t, p, base), mark); n++ {
				if starved && n == 5 {
					break
				}
				if n == 30 {
					logTail(t, p, base)
					t.Fatal("the world does not load")
				}
			}
		}
		for i := range cows {
			say(fmt.Sprintf("summon minecraft:cow %d 100 %d", i%200, i/200*2))
		}
		time.Sleep(15 * time.Second) // all loaded: from here on it counts
		from := time.Now()
		time.Sleep(long)
		if _, b, _ := p.do("GET", base, nil, nil); !starved && (b["state"] != "running" || b["startedAt"] != started) {
			logTail(t, p, base)
			t.Fatalf("the server fell over: %v", b)
		}
		_, _, _ = p.do("POST", base+"/actions/stop", nil, nil)
		deadline := time.Now().Add(90 * time.Second)
		for {
			_, b, _ := p.do("GET", base, nil, nil)
			if s := b["state"]; s == "stopped" || s == "crashed" {
				break
			}
			if time.Now().After(deadline) {
				_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
				deadline = time.Now().Add(time.Minute)
			}
			time.Sleep(time.Second)
		}
		time.Sleep(2 * time.Second)
		rows, err := p.app.Store.MemoryUse(ctx, id, from)
		if err != nil || len(rows) == 0 {
			t.Fatalf("nothing recorded: %v", err)
		}
		// One record of the busy part, put together as the panel does it.
		if _, err := p.app.Store.DB.ExecContext(ctx, `DELETE FROM memory_use`); err != nil {
			t.Fatal(err)
		}
		for i := range rows {
			rows[i].TS = 600
			if err := p.app.Store.AddMemoryUse(ctx, id, rows[i]); err != nil {
				t.Fatal(err)
			}
		}
		if rows, err = p.app.Store.MemoryUse(ctx, id, time.Unix(0, 0)); err != nil || len(rows) != 1 {
			t.Fatalf("%v %v", rows, err)
		}
		u := rows[0]
		if u.HeapLow == nil || u.GCPaused == nil {
			t.Fatalf("Java said nothing: %+v", u)
		}
		t.Logf("%d areas, %d cows, limit %d MiB: own %d MiB, heap low %d high %d MiB, paused %.1f%%, longest %d ms, out of memory %d",
			areas, cows, u.Limit>>20, u.OwnMax>>20, *u.HeapLow>>20, *u.HeapHigh>>20, 100*paused(u), *u.GCWorst, u.OutOfMemory)
		return u
	}
	// spread copies a measurement to n stretches of ten minutes on each of
	// the last days, and moves earlier decisions to before that.
	spread := func(u store.MemoryUse, days, n int) {
		t.Helper()
		for _, q := range []string{`DELETE FROM memory_use`, `UPDATE memory_choices SET at = at - 864000`} {
			if _, err := p.app.Store.DB.ExecContext(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		three := int64(3)
		f := 600 / float64(u.Seconds)
		scale := func(v *int64) *int64 {
			if v == nil {
				return nil
			}
			x := int64(float64(*v) * f)
			return &x
		}
		u.GCCount, u.GCPaused, u.StalledMs = scale(u.GCCount), scale(u.GCPaused), scale(u.StalledMs)
		u.Seconds, u.ReadyS, u.PlayedS, u.PlayersMax = 600, 600, 600, &three
		start := time.Now().Unix()/600*600 - 3600
		for d := range days {
			for i := range n {
				u.TS = start - int64(d)*86400 - int64(i)*600
				if err := p.app.Store.AddMemoryUse(ctx, id, u); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	advice := func() map[string]any {
		t.Helper()
		a := p.mustDo(200, "GET", base+"/memory-advice", nil)["advice"].(map[string]any)
		t.Logf("advice: %v, from %v to %v, need %.0f MiB, signs %v", a["state"], a["fromMiB"], a["toMiB"], a["needBytes"].(float64)/(1<<20), a["signs"])
		return a
	}

	// A server with far too much memory.
	u := run(6, 150, 60*time.Second, false)
	spread(u, 8, 9)
	a := advice()
	to, _ := a["toMiB"].(float64)
	if a["state"] != "lower" || to < 2048 || to > 3072 || int64(to)<<20 < *u.HeapLow*3/2 {
		t.Fatalf("too much memory: %v", a)
	}
	// With the suggested memory the same load is no trouble. It may go in
	// steps, because the panel never takes away more than half at once.
	for i := 0; a["state"] == "lower"; i++ {
		if i == 3 {
			t.Fatalf("no end to it: %v", a)
		}
		a = p.mustDo(200, "POST", base+"/memory-advice", map[string]any{"do": "apply", "toMiB": a["toMiB"]})["advice"].(map[string]any)
		if a["state"] != "fine" || a["undoMiB"] == nil {
			t.Fatalf("after following: %v", a)
		}
		u = run(6, 150, 60*time.Second, false)
		healthy(t, u)
		spread(u, 8, 9)
		a = advice()
	}
	if a["state"] != "fine" {
		t.Fatalf("with the suggested memory: %v", a)
	}

	// The same load with far too little memory.
	enough := a["fromMiB"].(float64)
	p.mustDo(200, "PUT", base+"/settings", map[string]any{"values": map[string]any{"memory": 512}})
	u = run(6, 150, 60*time.Second, true)
	spread(u, 1, 3)
	a = advice()
	if a["state"] != "raise" || a["toMiB"].(float64) < enough {
		t.Fatalf("too little memory, %v was enough: %v", enough, a)
	}
	p.mustDo(200, "POST", base+"/memory-advice", map[string]any{"do": "apply", "toMiB": a["toMiB"]})

	// A world that grows to more than twice as much. If that is too much for
	// what it has now, following what the panel says must end the trouble.
	for i := 0; ; i++ {
		u = run(14, 400, 60*time.Second, true)
		spread(u, 1, 3)
		if a = advice(); a["state"] != "raise" && a["state"] != "back" {
			break
		}
		if i == 3 {
			t.Fatalf("still short: %v", a)
		}
		p.mustDo(200, "POST", base+"/memory-advice", map[string]any{"do": "apply", "toMiB": a["toMiB"]})
	}
	healthy(t, run(14, 400, 60*time.Second, false))
}

func paused(u store.MemoryUse) float64 {
	return float64(*u.GCPaused) / 1000 / float64(max(u.Seconds, 1))
}

func healthy(t *testing.T, u store.MemoryUse) {
	t.Helper()
	if u.OutOfMemory > 0 || paused(u) >= 0.10 {
		t.Errorf("the server struggles with the suggested memory: %.0f%% paused, %+v", 100*paused(u), u)
	}
}
