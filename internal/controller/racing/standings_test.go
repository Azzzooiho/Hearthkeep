// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"slices"
	"testing"
)

// race makes a race whose drivers finish one second apart, all on the same lap.
func race(kind string, order ...string) *Session {
	s := &Session{Kind: kind, Track: "spa"}
	for i, n := range order {
		ms := int64(100_000 + 1000*i)
		s.Drivers = append(s.Drivers, Driver{Key: n, Name: n})
		s.Lines = append(s.Lines, Line{Drivers: []int{i}, Best: ms, Total: ms, Laps: 1})
		s.Laps = append(s.Laps, Lap{Line: i, Driver: i, Time: ms, Valid: true})
	}
	return s
}

func TestCorrections(t *testing.T) {
	s := race(Race, "a", "b", "c", "d")
	for name, c := range map[string]struct {
		fix  []Correction
		want string
	}{
		"none":                 {nil, "a b c d"},
		"late winner":          {[]Correction{{"a", AddTime, 1500}}, "b a c d"},
		"last after a penalty": {[]Correction{{"a", AddTime, 9000}}, "b c d a"},
		"time back":            {[]Correction{{"c", AddTime, -1500}}, "a c b d"},
		"both":                 {[]Correction{{"a", AddTime, 2500}, {"b", AddTime, 5000}}, "c a d b"},
		"disqualified":         {[]Correction{{"a", Disqualify, 0}, {"b", AddTime, 1500}}, "c b d"},
		"added up":             {[]Correction{{"a", AddTime, 1000}, {"a", AddTime, 1500}}, "b c a d"},
		"stranger":             {[]Correction{{"x", Disqualify, 0}}, "a b c d"},
	} {
		rows := Classify(s, c.fix)
		if got := names(s, rows); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	rows := Classify(s, []Correction{{"a", Disqualify, 0}})
	if last := rows[3]; !last.Out || last.Position != 0 {
		t.Errorf("last: %+v", last)
	}
	if d, _ := Fastest(s, rows); d != 1 {
		t.Errorf("the fastest lap of a disqualified car counted: %d", d)
	}
	// Someone a lap behind stays behind, whatever the penalty.
	s.Lines[3].Laps = 0
	s.Lines[0].Laps = 2
	if got := names(s, Classify(s, []Correction{{"a", AddTime, 60_000}})); got != "a b c d" {
		t.Errorf("laps count before time: %s", got)
	}
}

func find(list []Standing, name string) Standing {
	return list[slices.IndexFunc(list, func(s Standing) bool { return s.Name == name })]
}

func TestStandings(t *testing.T) {
	pts := Points{Positions: []int{10, 6, 4}, Pole: 2, Fastest: 1}
	rounds := []Round{
		{Race: race(Race, "a", "b", "c"), Qualify: race(Qualify, "b", "a", "c")},
		{Race: race(Race, "b", "c", "a")},
		{Race: race(Race, "c", "b")},
		{}, // not raced yet
	}
	drivers, teams := Standings(pts, 0, []Team{{"Red", []string{"a", "c"}}, {"Blue", []string{"b"}}}, rounds)
	// The winner is also the fastest here.
	for name, want := range map[string]int{"a": 11 + 4, "b": 6 + 2 + 11 + 6, "c": 4 + 6 + 11} {
		if s := find(drivers, name); s.Points != want {
			t.Errorf("%s: %d points, want %d", name, s.Points, want)
		}
	}
	if drivers[0].Name != "b" || drivers[0].Position != 1 || drivers[0].Wins != 1 || drivers[0].Podiums != 3 || !drivers[0].Rounds[0].Pole {
		t.Errorf("leader: %+v", drivers[0])
	}
	if teams[0].Name != "Red" || teams[0].Points != 15+21 || find(drivers, "a").Team != "Red" {
		t.Errorf("teams: %+v", teams)
	}

	// The worst round does not count; a race someone missed is the worst.
	drivers, _ = Standings(pts, 1, nil, rounds)
	if s := find(drivers, "a"); s.Points != 15 || !s.Rounds[2].Dropped || s.Rounds[3].Dropped {
		t.Errorf("a: %+v", s)
	}
	if s := find(drivers, "b"); s.Points != 11+8 {
		t.Errorf("b: %+v", s)
	}
	// Nothing is dropped before more rounds were raced than can be dropped.
	drivers, _ = Standings(pts, 3, nil, rounds)
	if s := find(drivers, "a"); s.Points != 15 {
		t.Errorf("dropped too early: %+v", s)
	}

	// A correction changes the standings, and the fastest lap moves on.
	rounds[0].Corrections = []Correction{{"a", Disqualify, 0}}
	drivers, _ = Standings(pts, 0, nil, rounds)
	if a, b := find(drivers, "a"), find(drivers, "b"); a.Points != 4 || !a.Rounds[0].Out || b.Rounds[0].Points != 10+2+1 {
		t.Errorf("after a disqualification: %+v %+v", a, b)
	}
}

func TestTies(t *testing.T) {
	pts := Points{Positions: []int{3, 2, 1}}
	// a: 3 + 1, b: 2 + 2. Same points, a has a win.
	drivers, _ := Standings(pts, 0, nil, []Round{{Race: race(Race, "a", "b", "c")}, {Race: race(Race, "c", "b", "a")}})
	if drivers[0].Name != "a" || drivers[1].Name != "c" || drivers[2].Name != "b" || drivers[1].Position != 1 || drivers[2].Position != 3 {
		t.Errorf("%+v", drivers)
	}
}

func TestRealChampionship(t *testing.T) {
	rounds := []Round{
		{Race: load(t, "2019_3_2_21_36_RACE.json"), Qualify: load(t, "2019_3_2_21_21_QUALIFY.json")},
		{Race: load(t, "2019_3_2_22_28_RACE.json")},
	}
	drivers, _ := Standings(PointsPresets["grandPrix"], 0, nil, rounds)
	if len(drivers) != 7 { // everyone who drove a lap in one of them
		t.Errorf("%d drivers", len(drivers))
	}
	// Two wins and second places each; Grace also has both fastest laps.
	if drivers[0].Name != "Grace Hopper" || drivers[0].Points != 25+1+18+1 || drivers[1].Name != "Fermat Pierre" || drivers[1].Points != 43 {
		t.Errorf("%+v", drivers[:2])
	}
}
