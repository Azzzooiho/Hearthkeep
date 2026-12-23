// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"cmp"
	"slices"
	"strings"
)

// Points says what a race is worth.
type Points struct {
	Positions []int `json:"positions"` // for the winner, the second, …
	Pole      int   `json:"pole"`
	Fastest   int   `json:"fastest"`
}

// PointsPresets are ready-made systems.
var PointsPresets = map[string]Points{
	// Formula 1's, as used from 2010 on.
	"grandPrix": {Positions: []int{25, 18, 15, 12, 10, 8, 6, 4, 2, 1}, Fastest: 1},
	// Formula 1's from 1991 to 2002: only the first six score.
	"classic": {Positions: []int{10, 6, 4, 3, 2, 1}},
	// Everybody who finishes a lap gets something.
	"everyone": {Positions: []int{30, 25, 21, 18, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}, Pole: 1, Fastest: 1},
}

// Round is a race that counts, with the qualifying before it.
type Round struct {
	Race        *Session // nil: not raced yet
	Corrections []Correction
	Qualify     *Session
	QualifyFix  []Correction
}

// Team is a group of drivers, by key.
type Team struct {
	Name    string   `json:"name"`
	Drivers []string `json:"drivers"`
}

// Score is what one round brought.
type Score struct {
	Points   int  `json:"points"`
	Position int  `json:"position"` // 0: did not take part, or disqualified
	Out      bool `json:"out"`
	Pole     bool `json:"pole"`
	Fastest  bool `json:"fastest"`
	Dropped  bool `json:"dropped"`
	Raced    bool `json:"raced"`
}

// Standing is one driver or team in a championship.
type Standing struct {
	Key      string // of the driver; empty for a team
	Name     string
	Team     string
	Position int
	Points   int
	Wins     int
	Podiums  int
	Rounds   []Score // one per round
}

// Standings counts a championship from its races. drop is how many of the
// worst rounds do not count; it takes effect once more rounds than that
// were raced.
func Standings(pts Points, drop int, teams []Team, rounds []Round) (drivers, teamTable []Standing) {
	table := map[string]*Standing{}
	places := map[string][]int{} // how often a driver was first, second, …
	get := func(d Driver) *Standing {
		s := table[d.Key]
		if s == nil {
			s = &Standing{Key: d.Key, Rounds: make([]Score, len(rounds))}
			for _, t := range teams {
				if slices.Contains(t.Drivers, d.Key) {
					s.Team = t.Name
				}
			}
			table[d.Key] = s
		}
		if d.Name != "" {
			s.Name = d.Name // the newest name wins
		}
		return s
	}
	raced := 0
	for i, r := range rounds {
		if r.Race == nil {
			continue
		}
		raced++
		rows := Classify(r.Race, r.Corrections)
		fastest, _ := Fastest(r.Race, rows)
		pole := ""
		if r.Qualify != nil {
			if q := Classify(r.Qualify, r.QualifyFix); len(q) > 0 && q[0].Position == 1 && q[0].Best > 0 {
				pole = r.Qualify.Drivers[r.Qualify.Lines[q[0].Line].Drivers[0]].Key
			}
		}
		for _, row := range rows {
			if row.Position == 0 && r.Race.Lines[row.Line].Laps == 0 {
				continue // had a seat, but did not race
			}
			for _, d := range r.Race.Lines[row.Line].Drivers {
				who := r.Race.Drivers[d]
				sc := &get(who).Rounds[i]
				if sc.Raced && (sc.Position > 0 || row.Position == 0) {
					continue // in two cars: the better result counts
				}
				*sc = Score{Raced: true, Position: row.Position, Out: row.Out}
				if row.Position > 0 && row.Position <= len(pts.Positions) {
					sc.Points = pts.Positions[row.Position-1]
				}
				if !row.Out && d == fastest {
					sc.Fastest = true
					sc.Points += pts.Fastest
				}
				if !row.Out && who.Key == pole {
					sc.Pole = true
					sc.Points += pts.Pole
				}
			}
		}
	}
	for _, s := range table {
		n := make([]int, 3)
		for _, sc := range s.Rounds {
			if sc.Position > 0 {
				for len(n) < sc.Position {
					n = append(n, 0)
				}
				n[sc.Position-1]++
			}
		}
		places[s.Key] = n
		s.Wins, s.Podiums = n[0], n[0]+n[1]+n[2]
		if raced > drop {
			dropWorst(s.Rounds, rounds, drop)
		}
		for _, sc := range s.Rounds {
			if !sc.Dropped {
				s.Points += sc.Points
			}
		}
		drivers = append(drivers, *s)
	}
	better := func(a, b Standing) int {
		if c := cmp.Compare(b.Points, a.Points); c != 0 {
			return c
		}
		return slices.Compare(places[b.Key], places[a.Key]) // more wins, then more second places, …
	}
	order(drivers, better)

	for _, t := range teams {
		s := Standing{Name: t.Name, Rounds: make([]Score, len(rounds))}
		for _, d := range t.Drivers {
			ds := table[d]
			if ds == nil {
				continue
			}
			s.Wins, s.Podiums = s.Wins+ds.Wins, s.Podiums+ds.Podiums
			for i, sc := range ds.Rounds {
				s.Rounds[i].Points += sc.Points
				s.Rounds[i].Raced = s.Rounds[i].Raced || sc.Raced
				s.Points += sc.Points
			}
		}
		teamTable = append(teamTable, s)
	}
	order(teamTable, func(a, b Standing) int {
		return cmp.Or(cmp.Compare(b.Points, a.Points), cmp.Compare(b.Wins, a.Wins))
	})
	return drivers, teamTable
}

// dropWorst marks the rounds that do not count. A race someone missed is
// their worst result and goes first.
func dropWorst(scores []Score, rounds []Round, drop int) {
	var held []int
	for i := range rounds {
		if rounds[i].Race != nil {
			held = append(held, i)
		}
	}
	slices.SortStableFunc(held, func(a, b int) int {
		if c := cmp.Compare(scores[a].Points, scores[b].Points); c != 0 {
			return c
		}
		x, y := 0, 0
		if scores[a].Raced {
			x = 1
		}
		if scores[b].Raced {
			y = 1
		}
		return x - y
	})
	for _, i := range held[:min(drop, len(held))] {
		scores[i].Dropped = true
	}
}

// order sorts a table and gives equal results the same position.
func order(list []Standing, better func(a, b Standing) int) {
	slices.SortFunc(list, func(a, b Standing) int {
		return cmp.Or(better(a, b), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Key, b.Key))
	})
	for i := range list {
		list[i].Position = i + 1
		if i > 0 && better(list[i-1], list[i]) == 0 {
			list[i].Position = list[i-1].Position
		}
	}
}
