// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/memlearn"
	"github.com/azzzooiho/hearthkeep/internal/controller/shelf"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// played stores eight days of an hour and a half of play with five players.
func (h *harness) playedDays(t *testing.T, id string, setting, needMiB int64, paused int64) {
	t.Helper()
	five, size, low := int64(5), setting<<20, needMiB<<20
	limit := (setting + setting/4 + 512) << 20
	for d := int64(1); d <= 8; d++ {
		for i := range int64(9) {
			u := store.MemoryUse{
				TS: memorySlot(time.Now().Add(-time.Duration(d) * 24 * time.Hour)) + i*store.MemorySpan, Span: store.MemorySpan,
				Seconds: 600, ReadyS: 600, PlayedS: 600, PlayersMax: &five, Limit: limit, OwnMax: size + 300<<20,
				HeapSize: &size, HeapLow: &low, HeapHigh: &size, HeapNeed: &low, GCPaused: &paused, Setup: h.m.memorySetupOf(context.Background(), id),
			}
			if err := h.store.AddMemoryUse(context.Background(), id, u); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.m.storeMemory(context.Background(), id, nil, false)
	l := h.m.get(id)
	h.m.mu.Lock()
	l.advice = nil
	h.m.mu.Unlock()
}

func TestMemoryAdvice(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.agent.mu.Lock()
	h.agent.memTotal, h.agent.memFree = 16000, 15000
	h.agent.mu.Unlock()
	id := h.installed(t, "A")
	if _, err := h.m.SaveSettings(ctx, id, map[string]any{"memory": int64(6144)}); err != nil {
		t.Fatal(err)
	}
	look := func(want memlearn.State, from, to int) *MemoryAdvice {
		t.Helper()
		a, err := h.m.MemoryAdvice(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if a.State != want || a.From != from || a.To != to {
			t.Errorf("%s from %d to %d, want %s from %d to %d (missing %v, signs %+v)", a.State, a.From, a.To, want, from, to, a.Missing, a.Signs)
		}
		return a
	}
	look(memlearn.Learning, 6144, 6144)
	h.playedDays(t, id, 6144, 2600, 1000)
	look(memlearn.Lower, 6144, 4096)

	// The shelf says how much smaller it would be, and the most it held
	// counts instead of a guess.
	sh, err := h.m.Shelf(ctx)
	if err != nil || !sh.Known || len(sh.Servers) != 1 {
		t.Fatalf("%+v %v", sh, err)
	}
	learned := int64(6444+6444/20) << 20
	if got := sh.Servers[0].Need; got < learned-1<<20 || got > learned+1<<20 || sh.Smaller[id] != got-2048<<20 {
		t.Errorf("need %d MiB, smaller %d", got>>20, sh.Smaller[id]>>20)
	}

	if err := h.m.FollowMemoryAdvice(ctx, id, 3584, "mia"); !errors.Is(err, ErrState) {
		t.Errorf("another number: %v", err)
	}
	if err := h.m.UndoMemoryAdvice(ctx, id, "mia"); !errors.Is(err, ErrState) {
		t.Errorf("nothing to undo: %v", err)
	}
	if err := h.m.FollowMemoryAdvice(ctx, id, 4096, "mia"); err != nil {
		t.Fatal(err)
	}
	if a := look(memlearn.Fine, 4096, 4096); a.Undo == nil || a.Undo.From != 6144 || a.Undo.By != "mia" {
		t.Errorf("undo %+v", a.Undo)
	}
	if err := h.m.UndoMemoryAdvice(ctx, id, "mia"); err != nil {
		t.Fatal(err)
	}
	// Undoing is a no to the same suggestion.
	if a := look(memlearn.Fine, 6144, 6144); a.Undo != nil {
		t.Errorf("undo %+v", a.Undo)
	}

	// Another map: learning starts again.
	if _, err := h.m.SaveSettings(ctx, id, map[string]any{"level_name": "other"}); err != nil {
		t.Fatal(err)
	}
	look(memlearn.Learning, 6144, 6144)
	h.playedDays(t, id, 6144, 2600, 1000)
	look(memlearn.Lower, 6144, 4096)
	if err := h.m.KeepMemory(ctx, id, 4096, "mia"); err != nil {
		t.Fatal(err)
	}
	look(memlearn.Fine, 6144, 6144)
	all, err := h.m.AllMemoryAdvice(ctx)
	if err != nil || len(all) != 1 || all[id].State != memlearn.Fine {
		t.Errorf("%v %v", all, err)
	}
}

func TestMemoryAdviceWaitsForRestart(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.wait(t, id, StateRunning)
	in, tpl, err := h.m.getWithTemplate(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	l := h.m.get(id)
	h.m.mu.Lock()
	l.usage = &Usage{MemoryBytes: 1 << 30, MemoryLimit: uint64(tpl.MemoryLimitBytes(tpl.WithDefaults(in.Settings))), At: time.Now()} //nolint:gosec // positive
	h.m.mu.Unlock()
	if a, err := h.m.MemoryAdvice(ctx, id); err != nil || a.Waiting {
		t.Errorf("%+v %v", a, err)
	}
	if _, err := h.m.SaveSettings(ctx, id, map[string]any{"memory": int64(6144)}); err != nil {
		t.Fatal(err)
	}
	if a, err := h.m.MemoryAdvice(ctx, id); err != nil || !a.Waiting {
		t.Errorf("%+v %v", a, err)
	}
}

// The page and the check before a start must never disagree.
func TestShelfAgreesWithStart(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	a, b := h.installed(t, "A"), h.installed(t, "B")
	set := func(total, free uint64) {
		h.agent.mu.Lock()
		h.agent.memTotal, h.agent.memFree = total, free
		h.agent.mu.Unlock()
	}
	set(16000, 15000)
	if err := h.m.Start(ctx, a); err != nil {
		t.Fatal(err)
	}
	h.wait(t, a, StateRunning)
	in, _ := h.m.Get(ctx, b)
	yes, no := 0, 0
	for free := uint64(500); free < 16000; free += 250 {
		set(16000, free)
		sh, err := h.m.Shelf(ctx)
		if err != nil {
			t.Fatal(err)
		}
		fits := sh.Check([]string{a, b}).Fit != shelf.No
		if err := h.m.checkMemory(ctx, in); (err == nil) != fits {
			t.Fatalf("%d MiB free: the page says %v, the start says %v", free, fits, err)
		}
		if fits {
			yes++
		} else {
			no++
		}
	}
	if yes == 0 || no == 0 {
		t.Errorf("%d fits, %d does not", yes, no)
	}
}

func TestLearnedNeed(t *testing.T) {
	now := time.Now()
	p := store.MemoryPeak{Setup: "a", Limit: 1000, Highest: 400, Since: now.Add(-4 * 24 * time.Hour), Ready: 11 * time.Hour, Played: time.Hour, SeesPlayers: true}
	for _, c := range []struct {
		change func(*store.MemoryPeak)
		want   int64
	}{
		{func(*store.MemoryPeak) {}, 420},
		{func(p *store.MemoryPeak) { p.Highest = 990 }, 1000},
		{func(p *store.MemoryPeak) { p.Setup = "b" }, 0},
		{func(p *store.MemoryPeak) { p.Limit = 1500 }, 0},
		{func(p *store.MemoryPeak) { p.Ready = time.Hour }, 0},
		{func(p *store.MemoryPeak) { p.Since = now }, 0},
		{func(p *store.MemoryPeak) { p.Played = 0 }, 0},
		{func(p *store.MemoryPeak) { p.Played, p.SeesPlayers = 0, false }, 420},
	} {
		q := p
		c.change(&q)
		if got := learnedNeed([]store.MemoryPeak{q}, "a", 1000, now); got != c.want {
			t.Errorf("%+v: %d, want %d", q, got, c.want)
		}
	}
}
