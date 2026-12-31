// SPDX-License-Identifier: AGPL-3.0-or-later

package shelf

import (
	"slices"
	"testing"
	"time"
)

const gib = 1 << 30

func home() Shelf {
	return Shelf{
		Machine: Machine{Total: 16 * gib, Available: 11 * gib},
		Servers: []Server{
			{ID: "survival", Need: 5 * gib, Used: 4 * gib, Running: true, Played: 900},
			{ID: "modded", Need: 8 * gib, Played: 500},
			{ID: "acc", Need: gib / 2, Played: 100},
			{ID: "ark", Need: 11 * gib, Compress: true, Played: 300},
		},
	}
}

// The numbers are the example in docs/memory.md.
func TestCheck(t *testing.T) {
	s := home()
	// 11 free + 4 of Survival, less the half that stays free.
	if s.Room() != 14*gib+gib/2 || s.System() != gib {
		t.Fatalf("room %d, system %d", s.Room(), s.System())
	}
	for _, c := range []struct {
		ids  []string
		left int64
		fit  Fit
	}{
		{nil, 14*gib + gib/2, Fits},
		{[]string{"survival"}, 9*gib + gib/2, Fits},
		{[]string{"survival", "modded"}, gib + gib/2, Fits},
		{[]string{"survival", "modded", "acc"}, gib, Fits},
		{[]string{"ark", "acc"}, 3 * gib, Fits},
		{[]string{"ark", "survival"}, -(gib + gib/2), No},
		{[]string{"gone"}, 14*gib + gib/2, Fits},
	} {
		if a := s.Check(c.ids); a.Left != c.left || a.Fit != c.fit {
			t.Errorf("%v: %+v", c.ids, a)
		}
	}
	// Compressed memory makes room, but never more than there is of it.
	s.Machine.Saves = 2 * gib
	if a := s.Check([]string{"ark", "survival"}); a.Squeezed != 2*gib || a.Left != gib/2 || a.Fit != Tight {
		t.Errorf("%+v", a)
	}
	s.Machine.Saves = 8 * gib
	if a := s.Check([]string{"ark", "survival"}); a.Squeezed != 11*gib/4 {
		t.Errorf("%+v", a)
	}
	// A server that already holds more than expected counts with that.
	s.Servers[0].Used = 6 * gib
	if a := s.Check([]string{"survival"}); a.Need != 6*gib {
		t.Errorf("%+v", a)
	}
}

func TestCombinations(t *testing.T) {
	got := home().Combinations(3)
	want := [][]string{{"survival", "modded", "acc"}, {"ark", "acc"}}
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("%v", got)
	}
	big := Shelf{Machine: Machine{Total: 64 * gib, Available: 60 * gib}}
	for i := range 30 {
		big.Servers = append(big.Servers, Server{ID: string(rune('a' + i)), Need: int64(i+3) * gib, Played: int64(i)})
	}
	start := time.Now()
	for _, set := range big.Combinations(3) {
		if big.Check(set).Fit == No {
			t.Errorf("%v does not fit", set)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %s", d)
	}
	if n := len((Shelf{}).Combinations(3)); n != 0 {
		t.Errorf("%d combinations of nothing", n)
	}
}
