// SPDX-License-Identifier: AGPL-3.0-or-later

// Package defaults picks good settings for a new server, and says why.
package defaults

import "github.com/azzzooiho/hearthkeep/internal/controller/templates"

// Reasons for an amount of memory. The web page has the words.
const (
	// Recommended: what the game runs well with, and there is room for it.
	Recommended = "recommended"
	// Less than recommended, because the machine has no more free.
	Less = "less"
	// Tight: even the least the game needs does not fit right now.
	Tight = "tight"
	// Unknown: the machine's memory could not be read.
	Unknown = "unknown"
)

// Memory is a suggested value for a template's memory setting.
type Memory struct {
	Setting string
	MiB     int
	Reason  string
	// RecommendedMiB is what the game would like to have.
	RecommendedMiB int
	// FreeMiB is what the machine can give away now.
	FreeMiB int
}

const step = 512

// PickMemory chooses the memory for a new server. free is what the machine
// can give away now, in bytes, or negative when unknown. want is what the
// content needs (a modpack), or 0 for the game's own recommendation.
func PickMemory(t *templates.Template, free int64, want int) (Memory, bool) {
	key := t.Runtime.Memory.Setting
	if key == "" {
		return Memory{}, false
	}
	least := t.Requirements.MinMemoryMiB
	most := 0
	for i := range t.Settings {
		if s := &t.Settings[i]; s.Key == key {
			if s.Min != nil {
				least = max(least, int(*s.Min))
			}
			if s.Max != nil {
				most = int(*s.Max)
			}
		}
	}
	rec := max(t.Requirements.RecommendedMemoryMiB, want, least)
	if most > 0 {
		rec = min(rec, most)
	}
	m := Memory{Setting: key, MiB: rec, RecommendedMiB: rec, Reason: Recommended, FreeMiB: int(max(free, 0) >> 20)}
	if free < 0 {
		m.Reason, m.FreeMiB = Unknown, 0
		return m, true
	}
	fits := func(mib int) bool {
		return t.MemoryLimitBytes(templates.Values{key: int64(mib)}) <= free
	}
	if fits(rec) {
		return m, true
	}
	m.Reason = Less
	for mib := (rec - 1) / step * step; mib > least; mib -= step {
		if fits(mib) {
			m.MiB = mib
			return m, true
		}
	}
	m.MiB = least
	if !fits(least) {
		m.Reason = Tight
	}
	return m, true
}
