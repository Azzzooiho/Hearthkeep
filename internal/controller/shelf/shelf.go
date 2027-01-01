// SPDX-License-Identifier: AGPL-3.0-or-later

// Package shelf decides which servers fit into the machine's memory at the
// same time. The check before a start and the "What fits?" page both ask
// it, so they always agree.
package shelf

import (
	"cmp"
	"math/bits"
	"slices"
)

// Reserve is kept free for the system and the panel.
const Reserve = 512 << 20

// Machine is the machine's memory now, in bytes.
type Machine struct {
	Total, Available int64
	// Saves is what compressing memory can still free.
	Saves int64
}

// Server is one that runs or could run.
type Server struct {
	ID, Name string
	// Need is what it is expected to grow to, Used what it holds now.
	Need, Used int64
	Running    bool
	// Compress is set when the system may compress this server's memory.
	Compress bool
	// Played is how long people played on it lately, in seconds.
	Played int64
}

// Size is the room a server takes: what it needs, or more if it already
// holds more.
func (s Server) Size() int64 {
	if s.Running {
		return max(s.Need, s.Used)
	}
	return s.Need
}

// Fit says whether servers fit together.
type Fit string

// Answers.
const (
	Fits  Fit = "fits"
	Tight Fit = "tight" // they fit, with next to nothing left
	No    Fit = "no"
)

// Shelf is the machine and all its servers.
type Shelf struct {
	Machine Machine
	Servers []Server
}

// Room is what all servers together may use.
func (s Shelf) Room() int64 {
	n := s.Machine.Available - Reserve
	for _, o := range s.Servers {
		if o.Running {
			n += o.Used
		}
	}
	return n
}

// System is what everything that is not a game server uses.
func (s Shelf) System() int64 { return max(s.Machine.Total-Reserve-s.Room(), 0) }

// Answer is what a choice of servers comes to.
type Answer struct {
	Need int64 // all of them together
	// Squeezed is what compressed memory takes off that.
	Squeezed int64
	Left     int64 // negative when it is too much
	Fit      Fit
}

// Check works out whether the servers with these IDs fit together.
func (s Shelf) Check(ids []string) Answer {
	return s.check(func(o Server) bool { return slices.Contains(ids, o.ID) })
}

func (s Shelf) check(chosen func(Server) bool) Answer {
	var a Answer
	for _, o := range s.Servers {
		if !chosen(o) {
			continue
		}
		a.Need += o.Size()
		if o.Compress {
			// A careful guess: a quarter of it is rarely touched.
			a.Squeezed += o.Size() / 4
		}
	}
	a.Squeezed = min(a.Squeezed, max(s.Machine.Saves, 0))
	a.Left = s.Room() + a.Squeezed - a.Need
	switch {
	case a.Left < 0:
		a.Fit = No
	case a.Left < s.Machine.Total/16:
		a.Fit = Tight
	default:
		a.Fit = Fits
	}
	return a
}

// combine looks at this many servers at most, those played on the most.
const combine = 12

// Combinations returns sets of servers that fit together and to which no
// other can be added, the most played first.
func (s Shelf) Combinations(most int) [][]string {
	list := slices.Clone(s.Servers)
	slices.SortStableFunc(list, func(a, b Server) int { return cmp.Compare(b.Played, a.Played) })
	list = list[:min(len(list), combine)]
	fits := func(set uint) bool {
		return s.check(func(o Server) bool {
			i := slices.IndexFunc(list, func(l Server) bool { return l.ID == o.ID })
			return i >= 0 && set&(1<<i) != 0
		}).Fit != No
	}
	type option struct {
		set    uint
		played int64
	}
	var out []option
	for set := uint(1); set < 1<<len(list); set++ {
		if !fits(set) {
			continue
		}
		full, played := true, int64(0)
		for i, o := range list {
			if set&(1<<i) != 0 {
				played += o.Played
			} else if fits(set | 1<<i) {
				full = false
				break
			}
		}
		if full {
			out = append(out, option{set, played})
		}
	}
	slices.SortStableFunc(out, func(a, b option) int {
		return cmp.Or(cmp.Compare(b.played, a.played), cmp.Compare(bits.OnesCount(b.set), bits.OnesCount(a.set)), cmp.Compare(a.set, b.set))
	})
	var ids [][]string
	for _, o := range out[:min(len(out), most)] {
		var one []string
		for i := range list {
			if o.set&(1<<i) != 0 {
				one = append(one, list[i].ID)
			}
		}
		ids = append(ids, one)
	}
	return ids
}
