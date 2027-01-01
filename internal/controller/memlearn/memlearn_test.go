// SPDX-License-Identifier: AGPL-3.0-or-later

package memlearn

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

var now = time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC)

func ptr(v int64) *int64 { return &v }

func javaLimit(m int) int64  { return int64(m+m/4+512) * mib }
func plainLimit(m int) int64 { return int64(m) * mib }

// played is ten minutes in which people played.
func played(daysAgo, piece int, players int64, limit int64) store.MemoryUse {
	at := time.Date(2027, 1, 20-daysAgo, 18, 0, 0, 0, time.UTC).Unix() + int64(piece)*store.MemorySpan
	return store.MemoryUse{TS: at, Span: store.MemorySpan, Seconds: 600, ReadyS: 600, PlayedS: 600, PlayersMax: ptr(players), Limit: limit, Setup: "a"}
}

// javaWeek is eight days with an hour and a half of play each.
func javaWeek(setting int, needMiB, players int64) []store.MemoryUse {
	var out []store.MemoryUse
	for d := 8; d >= 1; d-- {
		for i := range 9 {
			u := played(d, i, players, javaLimit(setting))
			u.HeapSize, u.HeapLow, u.HeapHigh, u.HeapNeed = ptr(int64(setting)*mib), ptr((needMiB-100+int64(i)*10)*mib), ptr((needMiB+300)*mib), ptr((needMiB+50)*mib)
			u.OwnMax = int64(setting+300) * mib
			u.GCCount, u.GCPaused, u.GCWorst = ptr(20), ptr(3000), ptr(120)
			if d == 3 && i == 8 {
				u.HeapLow = ptr(needMiB * mib)
			}
			out = append(out, u)
		}
	}
	return out
}

func javaIn(setting int, use []store.MemoryUse) Input {
	return Input{Kind: Java, Now: now, Use: use, Setup: "a", Setting: setting, Min: 1024, Max: 262144, LimitOf: javaLimit, Machine: 15 << 30}
}

func plainIn(k Kind, setting int, use []store.MemoryUse) Input {
	return Input{Kind: k, Now: now, Use: use, Setup: "a", Setting: setting, Min: 512, Max: 262144, LimitOf: plainLimit, Machine: 15 << 30}
}

func check(t *testing.T, a Advice, s State, to int) {
	t.Helper()
	if a.State != s || a.To != to {
		t.Errorf("%s to %d MiB, want %s to %d; missing %v, need %d MiB, signs %+v", a.State, a.To, s, to, a.Missing, a.Need/mib, a.Signs)
	}
}

// The examples of docs/memory.md, in its order and with its numbers.
func TestExamples(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/memory.md")
	if err != nil {
		t.Fatal(err)
	}
	inDoc := func(t *testing.T, lines ...string) {
		t.Helper()
		for _, l := range lines {
			if !strings.Contains(string(doc), l) {
				t.Errorf("docs/memory.md does not say %q", l)
			}
		}
	}
	t.Run("a Minecraft server with too much", func(t *testing.T) {
		inDoc(t, "2600 + 1300 = 3900", "4096 MB")
		a := Judge(javaIn(6144, javaWeek(6144, 2600, 5)))
		check(t, a, Lower, 4096)
		if a.Need != 2600*mib || *a.Evidence.Players != 5 || a.Evidence.Played != 12*time.Hour || len(a.Points) != 8 {
			t.Errorf("%+v", a)
		}
	})
	t.Run("a small one", func(t *testing.T) {
		inDoc(t, "700 + 512 = 1212", "2048 MB")
		week := javaWeek(4096, 700, 3)
		check(t, Judge(javaIn(4096, week)), Lower, 2048)
		// Followed: first it has to be seen with 2048.
		in := javaIn(2048, week)
		in.Choices = []store.MemoryChoice{{At: now.Add(-day), Kind: store.MemoryApplied, From: 4096, To: 2048, Setup: "a"}}
		check(t, Judge(in), Fine, 2048)
		in.Use = append(week, javaWeek(2048, 700, 3)...)
		check(t, Judge(in), Lower, 1536)
	})
	t.Run("not worth a restart", func(t *testing.T) {
		inDoc(t, "2200 + 1100 = 3300", "3584 MB")
		check(t, Judge(javaIn(4096, javaWeek(4096, 2200, 3))), Fine, 4096)
	})
	t.Run("a Minecraft server that keeps cleaning up", func(t *testing.T) {
		inDoc(t, "1700 + 850 = 2550", "Suggestion: 2560 MB")
		use := javaWeek(2048, 1700, 5)
		for i := range 3 {
			use[len(use)-1-i].GCPaused = ptr(96_000)
		}
		a := Judge(javaIn(2048, use))
		check(t, a, Raise, 2560)
		if a.Signs.Tidying != 3 || a.Signs.TidyShare != 0.16 {
			t.Errorf("%+v", a.Signs)
		}
	})
	t.Run("ran out on its first day", func(t *testing.T) {
		inDoc(t, "1024 + 512 = 1536")
		u := played(0, -60, 1, javaLimit(1024))
		u.OutOfMemory = 1
		check(t, Judge(javaIn(1024, []store.MemoryUse{u})), Raise, 1536)
	})
	t.Run("a Bedrock server at its ceiling", func(t *testing.T) {
		inDoc(t, "1000 of 1024", "1280 MB")
		var use []store.MemoryUse
		for i := range 3 {
			u := played(1, i, 4, plainLimit(1024))
			u.OwnMax = 1000 * mib
			use = append(use, u)
		}
		check(t, Judge(plainIn(Plain, 1024, use)), Raise, 1280)
		if got := Judge(plainIn(Plain, 1024, use[:2])); got.State != Learning {
			t.Errorf("twenty minutes were enough: %s", got.State)
		}
	})
	t.Run("ARK", func(t *testing.T) {
		inDoc(t, "between 18:00 and 20:00")
		var use []store.MemoryUse
		for d := 8; d >= 1; d-- {
			for i := -60; i < 9; i++ {
				u := played(d, i, 3, plainLimit(16384))
				u.OwnMax, u.SwapMax = 9000*mib, ptr(1500*mib)
				if i < 0 {
					u.PlayedS, u.PlayersMax = 0, ptr(0)
				}
				use = append(use, u)
			}
		}
		a := Judge(plainIn(Fixed, 16384, use))
		check(t, a, Fine, 16384)
		if a.Need != 10500*mib || a.Times == nil || a.Times.From != 18 || a.Times.To != 20 || a.Times.Played != 12*time.Hour || a.Times.Ran != 92*time.Hour {
			t.Errorf("%+v %+v", a, a.Times)
		}
	})
}

func TestLearning(t *testing.T) {
	want := func(name string, in Input, missing ...string) {
		t.Helper()
		if a := Judge(in); a.State != Learning || !slices.Equal(a.Missing, missing) {
			t.Errorf("%s: %s, missing %v, want %v", name, a.State, a.Missing, missing)
		}
	}
	want("nothing", javaIn(4096, nil), MissingDays, MissingPlay)
	week := javaWeek(4096, 700, 3)
	want("four days", javaIn(4096, week[4*9:]), MissingDays, MissingPlay)
	quiet := javaWeek(4096, 700, 3)
	for i := range quiet {
		quiet[i].PlayedS = 60
	}
	want("nobody plays", javaIn(4096, quiet), MissingPlay)

	// Before the change five played, since then two at most.
	old := javaWeek(4096, 700, 5)
	for i := range old {
		old[i].Setup, old[i].TS = "old", old[i].TS-30*86400
	}
	more := slices.Concat(old, old)
	for i := range old {
		more[i].TS -= 10 * 86400
	}
	want("fewer than usual", javaIn(4096, slices.Concat(more, javaWeek(4096, 700, 2))), MissingPlayers)
	if a := Judge(javaIn(4096, slices.Concat(more, javaWeek(4096, 700, 5)))); a.State != Lower || a.Evidence.Usual != 5 {
		t.Errorf("%s, usual %d", a.State, a.Evidence.Usual)
	}
	in := javaIn(4096, javaWeek(4096, 700, 5))
	in.Setup = "new map"
	want("a new map", in, MissingDays, MissingPlay)

	// Games whose players the panel cannot see.
	blind := javaWeek(4096, 700, 0)
	for i := range blind {
		blind[i].PlayersMax, blind[i].PlayedS = nil, 0
	}
	want("unseen players", javaIn(4096, blind), MissingPlay)
	for i := range blind {
		blind[i].ReadyS, blind[i].Seconds = 2400, 2400
	}
	if a := Judge(javaIn(4096, blind)); a.State != Lower {
		t.Errorf("48 hours of running: %s %v", a.State, a.Missing)
	}
}

func TestChanges(t *testing.T) {
	applied := store.MemoryChoice{At: now.Add(-10 * day), Kind: store.MemoryApplied, From: 4096, To: 2048, Setup: "a"}
	bad := javaWeek(2048, 1700, 5)
	for i := range 4 {
		bad[len(bad)-1-i].GCPaused = ptr(90_000)
	}
	in := javaIn(2048, bad)
	in.Choices = []store.MemoryChoice{applied}
	check(t, Judge(in), Back, 4096)

	// Back at 4 GB it is not told to go to 2 GB again, also after the month
	// in which an undo counts as a no.
	in = javaIn(4096, slices.Concat(bad, javaWeek(4096, 700, 5)))
	in.Choices = []store.MemoryChoice{applied, {At: now.Add(-40 * day), Kind: store.MemoryUndone, From: 2048, To: 4096, Setup: "a"}}
	check(t, Judge(in), Lower, 2560)

	// Trouble from before a change does not count against it.
	in = javaIn(3072, bad)
	in.Choices = []store.MemoryChoice{{At: now.Add(-time.Hour), Kind: store.MemoryApplied, From: 2048, To: 3072, Setup: "a"}}
	if a := Judge(in); a.State == Raise || a.State == Back || a.Undo == nil {
		t.Errorf("%s, undo %v", a.State, a.Undo)
	}
	// Someone changed the setting by hand since: nothing to undo.
	in.Setting = 3584
	if a := Judge(in); a.Undo != nil {
		t.Errorf("undo %+v", a.Undo)
	}

	for name, c := range map[string]store.MemoryChoice{
		"kept":   {At: now.Add(-5 * day), Kind: store.MemoryKept, From: 6144, To: 4096, Setup: "a"},
		"undone": {At: now.Add(-5 * day), Kind: store.MemoryUndone, From: 4096, To: 6144, Setup: "a"},
	} {
		in = javaIn(6144, javaWeek(6144, 2600, 5))
		in.Choices = []store.MemoryChoice{c}
		if a := Judge(in); a.State != Fine {
			t.Errorf("%s: %s", name, a.State)
		}
		in.Choices[0].At = now.Add(-31 * day)
		if a := Judge(in); a.State != Lower {
			t.Errorf("%s a month ago: %s", name, a.State)
		}
	}
}

func TestLimits(t *testing.T) {
	// The machine has no more to give.
	bad := javaWeek(8192, 7600, 5)
	for i := range 3 {
		bad[len(bad)-1-i].OutOfMemory = 1
	}
	in := javaIn(8192, bad)
	in.Machine = 11 << 30
	check(t, Judge(in), Full, 8192)
	in.Machine = 13 << 30
	check(t, Judge(in), Raise, 10240)

	// Much room outside Java's memory: a lower setting must keep it.
	use := javaWeek(8192, 1500, 5)
	for i := range use {
		use[i].OwnMax = (8192 + 1900) * mib
	}
	check(t, Judge(javaIn(8192, use)), Fine, 8192)

	// Without a thorough clean-up the highest number counts.
	use = javaWeek(8192, 2000, 5)
	use[4].HeapNeed, use[4].HeapLow = nil, ptr(3500*mib)
	if a := Judge(javaIn(8192, use)); a.Need != 2000*mib {
		t.Errorf("old rubbish counted as need: %d MiB", a.Need/mib)
	}
	for i := range use {
		use[i].HeapNeed = nil
	}
	if a := Judge(javaIn(8192, use)); a.Need != 3500*mib || a.To != 5632 {
		t.Errorf("need %d MiB, to %d", a.Need/mib, a.To)
	}

	// Starting is always hard work.
	use = javaWeek(2048, 900, 5)
	for i := range 5 {
		use[len(use)-1-i].GCPaused, use[len(use)-1-i].ReadyS = ptr(200_000), 60
	}
	if a := Judge(javaIn(2048, use)); a.Signs.Tidying != 0 {
		t.Errorf("starting counted as trouble: %+v", a.Signs)
	}

	// The machine as a whole was short: not the server's setting.
	use = javaWeek(1536, 900, 5)
	for i := range 5 {
		use[len(use)-1-i].StalledMs = ptr(60_000)
	}
	if a := Judge(javaIn(1536, use)); a.State != Fine || a.Signs.MachineShort != 5 {
		t.Errorf("%s %+v", a.State, a.Signs)
	}
}

// Whatever was recorded, the answer stays within bounds.
func FuzzJudge(f *testing.F) {
	f.Add(int64(4096), int64(700), int64(3), int64(0), int64(100), false)
	f.Add(int64(1024), int64(1000), int64(0), int64(3), int64(400_000), true)
	f.Fuzz(func(t *testing.T, setting, need, players, oom, paused int64, fixed bool) {
		setting = 512 + max(setting, -setting, 0)%200_000
		need, players, paused, oom = max(need, 0)%setting, max(players, 0)%100, max(paused, 0)%600_000, max(oom, 0)%5
		use := javaWeek(int(setting), need+100, players)
		for i := range use {
			use[i].GCPaused, use[i].OutOfMemory = ptr(paused), oom
			if fixed {
				use[i].Limit = plainLimit(int(setting))
			}
		}
		in := javaIn(int(setting), use)
		in.Machine = 0
		if fixed {
			in = plainIn(Fixed, int(setting), use)
		}
		a := Judge(in)
		if a.State == Lower && (fixed || a.To >= a.From || int64(a.To)*mib < a.Need || a.To < in.Min || a.To*2 < a.From) || a.State == Raise && a.To <= a.From || a.To > in.Max {
			t.Errorf("%+v", a)
		}
	})
}
