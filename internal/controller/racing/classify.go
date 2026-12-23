// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"cmp"
	"slices"
)

// Kinds of corrections.
const (
	Disqualify = "disqualify"
	AddTime    = "time"
)

// Correction is a decision made after the session. The result itself stays
// as the game wrote it.
type Correction struct {
	Driver string // key of a driver of the car
	Kind   string
	// Millis are added to the race time; less than 0 gives time back.
	Millis int64
}

// Row is one car in the final order.
type Row struct {
	Line     int
	Position int // 0: disqualified, or never finished a lap
	Out      bool
	Best     int64
	Total    int64 // with the corrections; 0 outside races
	Laps     int
	// Gap to the winner (races) or the best lap (other sessions), or how
	// many laps behind.
	Gap     int64
	GapLaps int
	// Correction is the time added by hand.
	Correction int64
}

// Classify puts the cars in their final order. Without corrections a race
// keeps the game's order; practice and qualifying go by best lap, because
// ACC lists drivers who left early at the bottom.
func Classify(s *Session, corrections []Correction) []Row {
	rows := make([]Row, len(s.Lines))
	for i, l := range s.Lines {
		r := Row{Line: i, Out: l.Out, Best: l.Best, Laps: l.Laps}
		if s.Kind == Race {
			r.Total = l.Total
		}
		for _, c := range corrections {
			if !slices.ContainsFunc(l.Drivers, func(d int) bool { return s.Drivers[d].Key == c.Driver }) {
				continue
			}
			switch c.Kind {
			case Disqualify:
				r.Out = true
			case AddTime:
				if s.Kind == Race && r.Total > 0 {
					r.Correction += c.Millis
				}
			}
		}
		r.Total = max(0, r.Total+r.Correction)
		rows[i] = r
	}
	if s.Kind == Race {
		reorder(rows)
	} else {
		slices.SortStableFunc(rows, func(a, b Row) int {
			switch {
			case a.Best == b.Best:
				return 0
			case a.Best == 0:
				return 1
			case b.Best == 0:
				return -1
			}
			return cmp.Compare(a.Best, b.Best)
		})
	}
	counted := func(r Row) bool { return !r.Out && (r.Laps > 0 || r.Best > 0) }
	slices.SortStableFunc(rows, func(a, b Row) int { return rank(a, counted) - rank(b, counted) })
	for i := range rows {
		r := &rows[i]
		if !counted(*r) {
			continue
		}
		r.Position = i + 1
		first := rows[0]
		switch {
		case s.Kind != Race:
			if r.Best > 0 && first.Best > 0 {
				r.Gap = r.Best - first.Best
			}
		case r.Laps < first.Laps:
			r.GapLaps = first.Laps - r.Laps
		case r.Total > 0 && first.Total > 0:
			r.Gap = max(0, r.Total-first.Total)
		}
	}
	return rows
}

// rank: classified cars, then cars without a lap, then disqualified ones.
func rank(r Row, counted func(Row) bool) int {
	switch {
	case counted(r):
		return 0
	case !r.Out:
		return 1
	}
	return 2
}

// reorder moves cars whose time was corrected past the cars that now beat
// them. Everyone else keeps the game's order.
func reorder(rows []Row) {
	corrected := []int{}
	for _, r := range rows {
		if r.Correction != 0 {
			corrected = append(corrected, r.Line)
		}
	}
	beats := func(a, b Row) bool { return a.Laps == b.Laps && a.Total > 0 && b.Total > 0 && a.Total < b.Total }
	// Several corrections can depend on each other; one more round than
	// there are corrections is always enough.
	for range len(corrected) + 1 {
		for _, line := range corrected {
			i := slices.IndexFunc(rows, func(r Row) bool { return r.Line == line })
			for ; i+1 < len(rows) && beats(rows[i+1], rows[i]); i++ {
				rows[i], rows[i+1] = rows[i+1], rows[i]
			}
			for ; i > 0 && beats(rows[i], rows[i-1]); i-- {
				rows[i], rows[i-1] = rows[i-1], rows[i]
			}
		}
	}
}

// Fastest is the best valid lap of a car that was not disqualified; its
// driver's place in the session's list, or -1.
func Fastest(s *Session, rows []Row) (driver int, ms int64) {
	out := map[int]bool{}
	for _, r := range rows {
		out[r.Line] = r.Out
	}
	driver = -1
	for _, l := range s.Laps {
		if l.Valid && l.Line >= 0 && !out[l.Line] && (ms == 0 || l.Time < ms) {
			driver, ms = l.Driver, l.Time
		}
	}
	return driver, ms
}

// Chart is the position of each car after each lap: Chart[line][lap-1].
// The laps are in the order they were finished, so counting is enough.
func Chart(s *Session) [][]int {
	out := make([][]int, len(s.Lines))
	var done []int // cars that finished lap n+1
	for _, l := range s.Laps {
		if l.Line < 0 {
			continue
		}
		n := len(out[l.Line])
		if n == len(done) {
			done = append(done, 0)
		}
		done[n]++
		out[l.Line] = append(out[l.Line], done[n])
	}
	return out
}

// BestLap is a driver's best valid lap with one car.
type BestLap struct {
	Driver int
	Model  string
	Time   int64
}

// BestLaps lists the best valid lap of every driver with every car.
func BestLaps(s *Session) []BestLap {
	type key struct {
		driver int
		model  string
	}
	at := map[key]int{}
	var out []BestLap
	add := func(d int, model string, ms int64) {
		k := key{d, model}
		i, ok := at[k]
		if !ok {
			at[k] = len(out)
			out = append(out, BestLap{d, model, ms})
		} else if ms < out[i].Time {
			out[i].Time = ms
		}
	}
	for _, l := range s.Laps {
		if l.Valid {
			add(l.Driver, l.Model, l.Time)
		}
	}
	if len(s.Laps) == 0 { // a file without laps still has each car's best
		for _, l := range s.Lines {
			if l.Best > 0 && len(l.Drivers) == 1 {
				add(l.Drivers[0], l.Model, l.Best)
			}
		}
	}
	return out
}
