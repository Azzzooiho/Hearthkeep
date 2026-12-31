// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"testing"
	"time"
)

func num(v int64) *int64 { return &v }

func TestMemoryUse(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.CreateInstance(ctx, Instance{ID: "a", Name: "a", TemplateID: "t", NodeID: "local"}); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_790_000_000/memoryDay*memoryDay+3*3600, 0)
	add := func(at time.Time, u MemoryUse) {
		t.Helper()
		u.TS, u.Span = at.Unix()/MemorySpan*MemorySpan, MemorySpan
		if err := s.AddMemoryUse(ctx, "a", u); err != nil {
			t.Fatal(err)
		}
	}
	read := func(want int) []MemoryUse {
		t.Helper()
		got, err := s.MemoryUse(ctx, "a", time.Unix(0, 0))
		if err != nil || len(got) != want {
			t.Fatalf("%d rows, want %d: %v", len(got), want, err)
		}
		return got
	}

	// The panel restarted in the middle: both halves count, by their length.
	add(now, MemoryUse{Seconds: 100, OwnAvg: 400, OwnMax: 500, Limit: 1000, Setup: "x", HeapLow: num(70), HeapNeed: num(90), GCCount: num(2)})
	add(now, MemoryUse{Seconds: 300, OwnAvg: 800, OwnMax: 450, Limit: 1000, Setup: "x", HeapLow: num(60), PlayersMax: num(3), GCCount: num(1), OutOfMemory: 1})
	u := read(1)[0]
	if u.OwnAvg != 700 || u.OwnMax != 500 || u.Seconds != 400 || *u.HeapLow != 60 || *u.HeapNeed != 90 || *u.PlayersMax != 3 || *u.GCCount != 3 || u.OutOfMemory != 1 {
		t.Fatalf("merged %+v", u)
	}
	if u.SwapMax != nil || u.StalledMs != nil || u.HeapHigh != nil {
		t.Fatalf("what nobody told must stay unknown: %+v", u)
	}
	// Another map is another story.
	add(now, MemoryUse{Seconds: 10, Setup: "y"})
	read(2)

	// Older than a month becomes days; older than a year is forgotten.
	old := now.Add(-40 * 24 * time.Hour)
	add(old, MemoryUse{Seconds: 600, PlayedS: 600, OwnAvg: 100, OwnMax: 200, Setup: "x", HeapLow: num(50)})
	add(old.Add(time.Hour), MemoryUse{Seconds: 600, OwnAvg: 300, OwnMax: 900, Setup: "x", HeapLow: num(80), SwapMax: num(7)})
	add(now.Add(-500*24*time.Hour), MemoryUse{Seconds: 600, Setup: "x"})
	for range 2 { // running it again changes nothing
		if err := s.RollupMemoryUse(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	d := read(3)[0]
	if d.Span != memoryDay || d.TS != old.Unix()/memoryDay*memoryDay || d.Seconds != 1200 || d.PlayedS != 600 || d.OwnAvg != 200 || d.OwnMax != 900 || *d.HeapLow != 80 || *d.SwapMax != 7 {
		t.Fatalf("day %+v", d)
	}
	if err := s.AddMemoryUse(ctx, "gone", MemoryUse{Setup: "x"}); err != nil {
		t.Errorf("a deleted server: %v", err)
	}
}
