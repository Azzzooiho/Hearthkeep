// SPDX-License-Identifier: AGPL-3.0-or-later

// Package memlearn works out from recorded use how much memory a server
// needs, and says why. It only calculates: docs/memory.md has the same
// formulas in words, and its worked examples are this package's tests.
package memlearn

import (
	"cmp"
	"slices"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// Kind is how a game treats the memory it is given.
type Kind string

// Kinds of games.
const (
	// Java takes all it is given and says after each clean-up what it needs.
	Java Kind = "java"
	// Plain games take what they need. Their setting is only a ceiling, so
	// lowering it frees nothing.
	Plain Kind = "plain"
	// Fixed games need a lot whatever the setting says, such as ARK.
	Fixed Kind = "fixed"
)

// State is what the panel has to say.
type State string

// States.
const (
	Learning State = "learning" // not enough seen yet
	Fine     State = "fine"
	Lower    State = "lower"
	Raise    State = "raise"
	Back     State = "back" // it struggles since a suggestion was followed
	Full     State = "full" // it needs more than it can get
)

// Missing is what has to happen before the panel suggests less.
const (
	MissingDays    = "days"
	MissingPlay    = "play"
	MissingPlayers = "players"
)

const (
	mib = 1 << 20
	day = 24 * time.Hour

	// NeedDays and NeedPlay are enough to go by, with as many players as
	// usual.
	NeedDays = 7
	// NeedPlay is ten hours of play.
	NeedPlay = 10 * time.Hour
	// NeedRan stands in for play when the panel cannot see who plays.
	NeedRan = 4 * NeedPlay

	// Java gets half as much again as it needs, and at least this much.
	// Measured in December 2026 with Temurin 25 (G1): with 1.2 times the
	// need it spent 16% of the time cleaning, with 1.4 times 3%.
	javaSpareMiB = 512
	javaStep     = 512

	// tidyBad is the share of time Java stands still for cleaning at which
	// players notice. A healthy Paper server stayed below 2%.
	tidyBad = 0.10
	// pauseBad is a freeze players notice; it counts only when Java is
	// also nearly full, because other things cause freezes too.
	pauseBad = 1000 // ms
	nearFull = 0.80
	overFull = 0.90
	// stalledBad is the share of time the system waited for memory.
	stalledBad = 0.05

	// A sign has to come back before it counts; running out counts at once.
	badPieces = 3
	recent    = 14 * day
	// keptFor is how long "keep it as it is" silences a suggestion.
	keptFor = 30 * day
)

// Input is everything the answer depends on.
type Input struct {
	Kind Kind
	Now  time.Time
	// Use is what was recorded, oldest first, also from other setups.
	Use []store.MemoryUse
	// Setup is the server's setup now; see instances.memorySetup.
	Setup string
	// Setting is the memory setting now, Min and Max its bounds, in MiB.
	Setting, Min, Max int
	// LimitOf is what the server may use at a setting, in bytes.
	LimitOf func(mib int) int64
	// Machine is the most a server can get on this machine, or 0.
	Machine int64
	Choices []store.MemoryChoice
}

// Signs of too little memory in the last two weeks, at the memory the
// server has now. Each counts stretches of ten minutes.
type Signs struct {
	OutOfMemory int
	Tidying     int // Java was busy cleaning up
	Full        int // it used nearly all it may have
	// MachineShort is not the server's fault: the whole machine was short.
	MachineShort int
	// TidyShare is the worst share of time spent cleaning, and Pause the
	// longest freeze in ms.
	TidyShare float64
	Pause     int64
}

func (s Signs) struggles() bool { return s.OutOfMemory > 0 || s.Tidying+s.Full >= badPieces }

// Evidence is what was seen since the server is as it is now.
type Evidence struct {
	Since  time.Time
	Days   int
	Ran    time.Duration
	Played time.Duration
	// Players is the most seen, or nil when the panel cannot see them.
	// Usual is what is normal for this server.
	Players *int
	Usual   int
}

// Point is one day of the graph. Need is comparable to the setting.
type Point struct {
	Day     time.Time
	Need    int64
	Players *int
}

// Times is when the server is really used, from the last four weeks.
type Times struct {
	Ran, Played time.Duration
	// From and To are hours of the day between which nine tenths of the
	// playing happens. Equal when nobody played.
	From, To int
}

// Advice is the answer.
type Advice struct {
	Kind  Kind
	State State
	// From and To are the setting now and the suggested one, in MiB.
	From, To int
	// Need is the most it really needed, 0 when unknown. For Java that is
	// inside Java's own memory.
	Need     int64
	Missing  []string
	Evidence Evidence
	Signs    Signs
	Points   []Point
	// Undo is the last change made from a suggestion, if it can be undone.
	Undo  *store.MemoryChoice
	Times *Times
}

// Enough reports whether the evidence is good enough to go by.
func (a Advice) Enough() bool { return len(a.Missing) == 0 }

// need is what a stretch says about the real need. Java's lowest use after
// a clean-up is the closest to it: later ones carry new rubbish. In a day,
// the record already holds the highest of its lows.
func need(k Kind, u store.MemoryUse) int64 {
	if k == Java {
		if u.HeapLow == nil {
			return 0
		}
		return *u.HeapLow
	}
	n := u.OwnMax
	if u.SwapMax != nil {
		n += *u.SwapMax // put away, but still needed
	}
	return n
}

// thorough tells whether Java cleaned everything in this stretch. Without
// that, old rubbish counts as need, so the number is too high.
func thorough(u store.MemoryUse) bool { return u.HeapNeed != nil }

// Judge works out the advice.
func Judge(in Input) Advice {
	a := Advice{Kind: in.Kind, State: Learning, From: in.Setting, To: in.Setting}
	var now []store.MemoryUse // since the setup is what it is
	for _, u := range in.Use {
		if u.Setup == in.Setup {
			now = append(now, u)
		}
	}
	a.Evidence = evidence(now, in)
	a.Points = points(in.Kind, now, in.Now.Location())
	a.Undo = undoable(in)
	a.Missing = missing(a.Evidence)
	a.Need = highest(in.Kind, now, a.Evidence.Usual)
	if in.Kind == Fixed {
		a.Times = times(in.Use, in.Now)
	}

	struggled := struggles(in, now)
	since := in.Now.Add(-recent)
	if c := lastChange(in.Choices); c != nil && c.At.After(since) {
		since = c.At
	}
	limit := in.LimitOf(in.Setting)
	a.Signs = signs(in.Kind, now, since, func(l int64) bool { return same(l, limit) })
	if a.Signs.struggles() {
		return more(in, a)
	}
	if len(a.Missing) > 0 {
		return a
	}
	a.State = Fine
	if in.Kind != Java || a.Need == 0 {
		return a
	}

	// Once there is enough seen with the memory it has now, only that
	// counts: a bigger Java leaves more rubbish lying around.
	var here []store.MemoryUse
	for _, u := range now {
		if same(u.Limit, limit) {
			here = append(here, u)
		}
	}
	if e := evidence(here, in); len(missing(e)) == 0 {
		if n := highest(in.Kind, here, a.Evidence.Usual); n > 0 {
			a.Need = n
		}
	} else if a.Undo != nil {
		return a // first see how it does with the last suggestion
	}
	// Never less than half in one step, however little it seems to need.
	to := max(JavaFor(a.Need, now, in), up(in.Setting/2, javaStep))
	for struggled > 0 && in.LimitOf(to) <= struggled {
		to += javaStep // it had this much before, and that was too little
	}
	if to >= in.Setting || (in.Setting-to)*5 < in.Setting || refused(in, to) {
		return a // not worth a restart
	}
	a.State, a.To = Lower, to
	return a
}

// JavaFor is the setting for a real need, in MiB: half as much again, at
// least 512 MiB more, room for what Java needs besides, rounded up.
func JavaFor(need int64, use []store.MemoryUse, in Input) int {
	n := int((need + mib - 1) / mib)
	to := up(n+max(n/2, javaSpareMiB), javaStep)
	// Besides its own memory Java needs room for its threads and code. The
	// panel gives that on top; it is only checked here.
	besides := int64(0)
	for _, u := range use {
		if u.HeapSize != nil {
			besides = max(besides, u.OwnMax-*u.HeapSize)
		}
	}
	to = max(to, up(in.Min, javaStep))
	for besides > 0 && to < in.Setting && in.LimitOf(to)-int64(to)*mib < besides+besides/10 {
		to += javaStep
	}
	return to
}

// more answers when a server struggles.
func more(in Input, a Advice) Advice {
	if u := a.Undo; u != nil && u.From > in.Setting {
		a.State, a.To = Back, u.From
		return a
	}
	step := javaStep
	if in.Setting < 1024 {
		step = 128
	} else if in.Kind != Java && in.Setting < 4096 {
		step = 256
	}
	to := in.Setting + in.Setting/4
	if a.Signs.OutOfMemory > 0 {
		to = in.Setting + in.Setting/2 // how much was missing is not known
	}
	if in.Kind == Java && a.Need > 0 {
		to = max(to, JavaFor(a.Need, nil, in))
	}
	to = up(to, step)
	for to > in.Setting && (in.Max > 0 && to > in.Max || in.Machine > 0 && in.LimitOf(to) > in.Machine) {
		to -= step
	}
	if to <= in.Setting {
		a.State = Full
		return a
	}
	a.State, a.To = Raise, to
	if refused(in, to) && a.Signs.OutOfMemory == 0 {
		a.State, a.To = Fine, in.Setting
	}
	return a
}

func up(n, step int) int { return (n + step - 1) / step * step }

// same compares limits; the system rounds them to its pages.
func same(a, b int64) bool {
	d := a - b
	return max(d, -d) <= b/100
}

func evidence(use []store.MemoryUse, in Input) Evidence {
	var e Evidence
	seen := map[int64]bool{}
	for _, u := range use {
		if u.Seconds == 0 {
			continue
		}
		at := time.Unix(u.TS, 0)
		if e.Since.IsZero() {
			e.Since = at
		}
		seen[dayOf(at, in.Now.Location()).Unix()] = true
		e.Ran += time.Duration(u.ReadyS) * time.Second
		e.Played += time.Duration(u.PlayedS) * time.Second
		if u.PlayersMax != nil {
			n := int(*u.PlayersMax)
			if e.Players == nil || *e.Players < n {
				e.Players = &n
			}
		}
	}
	if !e.Since.IsZero() {
		e.Days = int(in.Now.Sub(e.Since) / day)
	}
	e.Usual = usual(in.Use, in.Now.Location())
	return e
}

func missing(e Evidence) []string {
	var out []string
	if e.Days < NeedDays {
		out = append(out, MissingDays)
	}
	if e.Players == nil {
		if e.Ran < NeedRan {
			out = append(out, MissingPlay)
		}
		return out
	}
	if e.Played < NeedPlay {
		out = append(out, MissingPlay)
	}
	if *e.Players < e.Usual {
		out = append(out, MissingPlayers)
	}
	return out
}

func dayOf(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// usual is how many players are normally on: the middle one of the days'
// highest counts, over all days on which someone played.
func usual(use []store.MemoryUse, loc *time.Location) int {
	days := map[time.Time]int{}
	for _, u := range use {
		if u.PlayersMax != nil && *u.PlayersMax > 0 {
			d := dayOf(time.Unix(u.TS, 0), loc)
			days[d] = max(days[d], int(*u.PlayersMax))
		}
	}
	if len(days) == 0 {
		return 0
	}
	n := make([]int, 0, len(days))
	for _, v := range days {
		n = append(n, v)
	}
	slices.Sort(n)
	return n[(len(n)-1)/2]
}

// highest is the most a server needed. For Java, stretches with a thorough
// clean-up count alone if there are some, also with the usual players on.
func highest(k Kind, use []store.MemoryUse, usual int) int64 {
	var all, clean int64
	n, busy := 0, usual == 0
	for _, u := range use {
		v := need(k, u)
		all = max(all, v)
		if k == Java && thorough(u) && v > 0 {
			n++
			clean = max(clean, v)
			busy = busy || u.PlayersMax != nil && int(*u.PlayersMax) >= usual
		}
	}
	if n >= badPieces && busy {
		return clean
	}
	return all
}

func points(k Kind, use []store.MemoryUse, loc *time.Location) []Point {
	var out []Point
	for _, u := range use {
		v := need(k, u)
		if v == 0 {
			continue
		}
		d := dayOf(time.Unix(u.TS, 0), loc)
		if len(out) == 0 || !out[len(out)-1].Day.Equal(d) {
			out = append(out, Point{Day: d})
		}
		p := &out[len(out)-1]
		p.Need = max(p.Need, v)
		if u.PlayersMax != nil {
			n := int(*u.PlayersMax)
			if p.Players == nil || *p.Players < n {
				p.Players = &n
			}
		}
	}
	return out
}

// bad says what a stretch shows. A server that is still starting is always
// busy, so that does not count.
func bad(k Kind, u store.MemoryUse) (s Signs) {
	s.OutOfMemory = int(u.OutOfMemory)
	if u.Seconds < 120 || u.ReadyS*2 < u.Seconds {
		return s
	}
	if k == Java {
		if u.GCPaused != nil {
			s.TidyShare = float64(*u.GCPaused) / 1000 / float64(u.Seconds)
		}
		if u.GCWorst != nil {
			s.Pause = *u.GCWorst
		}
		full := 0.0
		if u.HeapSize != nil && u.HeapLow != nil && *u.HeapSize > 0 {
			full = float64(*u.HeapLow) / float64(*u.HeapSize)
		}
		switch {
		case s.TidyShare >= tidyBad, s.Pause >= pauseBad && full >= nearFull:
			s.Tidying = 1
		case full >= overFull:
			s.Full = 1
		}
	} else if u.Limit > 0 && need(k, u)*20 >= u.Limit*19 {
		s.Full = 1
	}
	if u.StalledMs != nil && float64(*u.StalledMs)/1000/float64(u.Seconds) >= stalledBad && s.Tidying+s.Full == 0 {
		s.MachineShort = 1
	}
	return s
}

func signs(k Kind, use []store.MemoryUse, since time.Time, at func(int64) bool) Signs {
	var out Signs
	for _, u := range use {
		// A stretch that began before the change may be from before it.
		if time.Unix(u.TS, 0).Before(since) || u.Limit > 0 && !at(u.Limit) {
			continue
		}
		s := bad(k, u)
		out.OutOfMemory += s.OutOfMemory
		out.Tidying += s.Tidying
		out.Full += s.Full
		out.MachineShort += s.MachineShort
		if s.Tidying > 0 {
			out.TidyShare, out.Pause = max(out.TidyShare, s.TidyShare), max(out.Pause, s.Pause)
		}
	}
	return out
}

// struggles returns the highest limit at which the server had trouble in
// this setup, or 0.
func struggles(in Input, use []store.MemoryUse) int64 {
	by := map[int64]Signs{}
	for _, u := range use {
		s := bad(in.Kind, u)
		t := by[u.Limit]
		t.OutOfMemory += s.OutOfMemory
		t.Tidying += s.Tidying
		t.Full += s.Full
		by[u.Limit] = t
	}
	var out int64
	for limit, s := range by {
		if s.struggles() {
			out = max(out, limit)
		}
	}
	return out
}

func lastChange(cs []store.MemoryChoice) *store.MemoryChoice {
	for i := len(cs) - 1; i >= 0; i-- {
		if cs[i].Kind != store.MemoryKept {
			return &cs[i]
		}
	}
	return nil
}

// undoable is the last followed suggestion, unless someone changed the
// setting since.
func undoable(in Input) *store.MemoryChoice {
	c := lastChange(in.Choices)
	if c == nil || c.Kind != store.MemoryApplied || c.To != in.Setting {
		return nil
	}
	return c
}

// refused tells whether someone said no to this lately: by keeping what the
// server has, or by undoing it.
func refused(in Input, to int) bool {
	for _, c := range in.Choices {
		if c.Setup != in.Setup || in.Now.Sub(c.At) > keptFor {
			continue
		}
		switch c.Kind {
		case store.MemoryKept:
			if c.From == in.Setting && (c.To < c.From) == (to < in.Setting) {
				return true
			}
		case store.MemoryUndone:
			// From is what was undone.
			if c.To == in.Setting && (c.From < c.To) == (to < in.Setting) {
				return true
			}
		}
	}
	return false
}

// times finds out when a server is used, from the ten-minute stretches of
// the last four weeks.
func times(use []store.MemoryUse, now time.Time) *Times {
	var t Times
	var by [24]int64
	var total int64
	for _, u := range use {
		at := time.Unix(u.TS, 0)
		if u.Span != store.MemorySpan || now.Sub(at) > 28*day {
			continue
		}
		t.Ran += time.Duration(u.Seconds) * time.Second
		t.Played += time.Duration(u.PlayedS) * time.Second
		by[at.In(now.Location()).Hour()] += u.PlayedS
		total += u.PlayedS
	}
	if t.Ran == 0 {
		return nil
	}
	if total == 0 {
		return &t
	}
	type window struct{ from, hours int }
	best := window{0, 24}
	for from := range 24 {
		sum := int64(0)
		for n := range 24 {
			sum += by[(from+n)%24]
			if sum*10 >= total*9 {
				if n+1 < best.hours {
					best = window{from, n + 1}
				}
				break
			}
		}
	}
	t.From, t.To = best.from, (best.from+best.hours)%24
	return &t
}

// Order sorts advice by how much it matters.
func Order(a, b State) int {
	rank := []State{Back, Raise, Full, Lower, Fine, Learning}
	return cmp.Compare(slices.Index(rank, a), slices.Index(rank, b))
}
