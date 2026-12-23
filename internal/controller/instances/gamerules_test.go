// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// putRules copies a real server's file into a server's folder.
func (h *harness) putRules(t *testing.T, id, sample, dest string, at time.Time) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "nbt", "testdata", sample))
	if err != nil {
		t.Fatal(err)
	}
	h.writeFile(t, id, dest, string(data))
	if err := os.Chtimes(h.agent.path(id, dest), at, at); err != nil {
		t.Fatal(err)
	}
}

func ruleOf(t *testing.T, g Gamerules, dim, name string) Gamerule {
	t.Helper()
	for _, s := range g.Sets {
		if i := slices.IndexFunc(s.Rules, func(r Gamerule) bool { return r.Name == name }); s.Dimension == dim && i >= 0 {
			return s.Rules[i]
		}
	}
	t.Fatalf("no rule %s in %q: %+v", name, dim, g)
	return Gamerule{}
}

func TestGamerules(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "Rules")
	h.agent.mu.Lock()
	h.agent.rconReply = "Gamerule is now set to: something"
	h.agent.mu.Unlock()

	g, err := h.m.Gamerules(ctx, id)
	if err != nil || len(g.Sets) != 0 {
		t.Fatalf("before the world exists: %+v, %v", g, err)
	}
	if err := h.m.SetGamerules(ctx, id, []GameruleEdit{{Rule: "keep_inventory", Value: true}}); !errors.Is(err, ErrNoWorldYet) {
		t.Fatalf("no world: %v", err)
	}

	// Vanilla: one set for the whole world, here in the old format.
	old := time.Now().Add(-time.Hour)
	h.putRules(t, id, "level-1.21.4.dat", "world/level.dat", old.Add(-time.Hour))
	if g, err = h.m.Gamerules(ctx, id); err != nil || len(g.Sets) != 1 {
		t.Fatalf("vanilla: %+v, %v", g, err)
	}
	if r := ruleOf(t, g, "", "keepInventory"); r.Value != false || r.Default != false || r.Group != "players" {
		t.Fatalf("%+v", r)
	}

	// Paper, 26.4.1: each dimension has its own rules.
	if _, err := h.store.DB.ExecContext(ctx, `UPDATE instances SET install = json_set(install, '$.flavor', 'paper') WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"overworld", "the_nether"} {
		h.putRules(t, id, "game_rules-26.4.1.dat", "world/dimensions/minecraft/"+d+"/data/minecraft/game_rules.dat", old)
	}
	// An older Paper's End, still without a file in the new place, and its
	// Nether, left behind by the update.
	h.putRules(t, id, "level-1.21.4.dat", "world_the_end/level.dat", old.Add(-time.Hour))
	h.putRules(t, id, "level-1.21.4.dat", "world_nether/level.dat", old.Add(-time.Hour))
	if g, err = h.m.Gamerules(ctx, id); err != nil || len(g.Sets) != 3 {
		t.Fatalf("%+v, %v", g, err)
	}
	ruleOf(t, g, End, "keepInventory")
	r := ruleOf(t, g, Nether, "keep_inventory")
	if r.Value != false || r.Default != false || r.Group != "players" || r.Waiting {
		t.Fatalf("%+v", r)
	}
	if r := ruleOf(t, g, Overworld, "random_tick_speed"); r.Value != int64(3) {
		t.Fatalf("%+v", r)
	}

	for _, bad := range []GameruleEdit{
		{Dimension: Nether, Rule: "keepInventory", Value: true},      // the old name
		{Rule: "keep_inventory", Value: true},                        // no dimension
		{Dimension: Nether, Rule: "keep_inventory", Value: int64(1)}, // wrong kind
		{Dimension: Nether, Rule: "random_tick_speed", Value: int64(1) << 40},
		{Dimension: Nether, Rule: "keep_inventory\nop x", Value: true},
	} {
		if err := h.m.SetGamerules(ctx, id, []GameruleEdit{bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}

	// At rest: it waits for the start.
	if err := h.m.SetGamerules(ctx, id, []GameruleEdit{{Dimension: Nether, Rule: "keep_inventory", Value: true}}); err != nil {
		t.Fatal(err)
	}
	g, _ = h.m.Gamerules(ctx, id)
	if r := ruleOf(t, g, Nether, "keep_inventory"); r.Value != true || !r.Waiting {
		t.Fatalf("%+v", r)
	}
	if r := ruleOf(t, g, Overworld, "keep_inventory"); r.Value != false || r.Waiting {
		t.Fatalf("%+v", r)
	}
	start := func() {
		t.Helper()
		if err := h.m.Start(ctx, id); err != nil {
			t.Fatal(err)
		}
		eventually(t, "running", func() bool { return h.m.isRunning(id) && h.state(t, id).Busy == "" })
		h.agent.mu.Lock()
		defer h.agent.mu.Unlock()
		h.agent.addLines(id, &agentv1.ConsoleLine{Text: `[12:00:00] [Server thread/INFO]: Done (3.2s)! For help, type "help"`, Stream: agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT})
	}
	const cmd = "execute in minecraft:the_nether run gamerule keep_inventory true"
	count := func() (n int) {
		for _, c := range h.rcons(id) {
			if c == cmd {
				n++
			}
		}
		return n
	}
	start()
	eventually(t, "applied at the start", func() bool { return count() == 1 })
	eventually(t, "no longer waiting", func() bool {
		g, _ := h.m.Gamerules(ctx, id)
		r := ruleOf(t, g, Nether, "keep_inventory")
		return r.Value == true && !r.Waiting
	})

	// While it runs, a change is sent at once, and a refusal is an error.
	if err := h.m.SetGamerules(ctx, id, []GameruleEdit{{Dimension: Overworld, Rule: "random_tick_speed", Value: int64(9)}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.rcons(id), "execute in minecraft:overworld run gamerule random_tick_speed 9") {
		t.Fatalf("%v", h.rcons(id))
	}
	h.agent.mu.Lock()
	h.agent.rconReply = "Integer must not be less than 0, found -1"
	h.agent.mu.Unlock()
	if err := h.m.SetGamerules(ctx, id, []GameruleEdit{{Dimension: Overworld, Rule: "random_tick_speed", Value: int64(-1)}}); !errors.Is(err, errRuleRefused) {
		t.Fatalf("refused: %v", err)
	}
	h.agent.mu.Lock()
	h.agent.rconReply = "Game rule is already set to true"
	h.agent.mu.Unlock()

	// It crashed before saving: the next start sends them again.
	if err := h.m.Kill(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "stopped", func() bool { return !h.m.isRunning(id) && h.state(t, id).Busy == "" })
	start()
	eventually(t, "sent again", func() bool { return count() == 2 })
}
