// SPDX-License-Identifier: AGPL-3.0-or-later

package gclog

import (
	"os"
	"strings"
	"testing"
	"time"
)

const mb = 1 << 20

func TestParse(t *testing.T) {
	for line, want := range map[string]Event{
		"[0.485s][info][gc] GC(0) Pause Young (Normal) (G1 Evacuation Pause) 7M->6M(14M) 17.622ms":   {Used: 6 * mb, Size: 14 * mb, Pause: 17622 * time.Microsecond},
		"[9.1s][info][gc] GC(7) Pause Young (Mixed) (G1 Evacuation Pause) 900M->300M(2048M) 5.000ms": {Used: 300 * mb, Size: 2048 * mb, Pause: 5 * time.Millisecond, Mixed: true},
		"[9.1s][info][gc] GC(7) Pause Full (System.gc()) 1G->300M(2G) 50.5ms":                        {Used: 300 * mb, Size: 2 << 30, Pause: 50500 * time.Microsecond, Full: true},
		"[5.0s][info][gc] GC(3) Major Collection (Allocation Rate) 228M(89%)->120M(47%) 0.123s":      {Used: 120 * mb, Full: true},
		"[5.0s][info][gc] GC(3) Minor Collection (Allocation Rate) 228M(89%)->130M(51%) 0.123s":      {Used: 130 * mb},
		"[5.0s][info][gc] Allocation Stall (main) 8.250ms":                                           {Pause: 8250 * time.Microsecond},
		"[5.0s][info][gc] GC(9) Concurrent cleanup (unload classes) 100M->40M(256M) 0.080ms":         {Used: 40 * mb, Size: 256 * mb, Full: true},
		"[Full GC (Ergonomics)  3324K->2048K(11904K), 0.0040000 secs]":                               {Used: 2 * mb, Size: 11904 << 10, Pause: 4 * time.Millisecond, Full: true},
		"[GC pause (G1 Evacuation Pause) (mixed) 40M->20M(100M), 0.0100000 secs]":                    {Used: 20 * mb, Size: 100 * mb, Pause: 10 * time.Millisecond, Mixed: true},
	} {
		if e, counts, ours := Parse(line); !counts || !ours || e != want {
			t.Errorf("%s\n got %+v %v %v\nwant %+v", line, e, counts, ours, want)
		}
	}
	for _, line := range []string{
		"[12:00:01] [Server thread/INFO]: Done (3.2s)! For help, type \"help\"",
		"[12:00:01 INFO]: <Tom> [0.1s][info][gc] GC(0) 7M->6M(14M)",
		"[12:00:01] [Server thread/INFO]: [GC] cleaned 512M->200M(1024M)",
		"512M->200M(1024M)", "",
	} {
		if _, _, ours := Parse(line); ours {
			t.Errorf("a game's line was taken: %s", line)
		}
	}
}

// Every line Java really printed is recognised, and the program held about
// 117 MB (6000 pieces of 20 000 bytes).
func TestRealOutput(t *testing.T) {
	for _, gc := range []string{"java8", "g1", "zgc", "shenandoah", "parallel", "serial"} {
		b, err := os.ReadFile("testdata/" + gc + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		var tr Tracker
		for line := range strings.Lines(string(b)) {
			if !tr.Line(strings.TrimSuffix(line, "\n")) {
				t.Errorf("%s: not recognised: %s", gc, line)
			}
		}
		s := tr.Take()
		t.Logf("%-10s need %d MB, low %d, high %d, size %d, %d clean-ups, longest %s", gc, s.Need/mb, s.Low/mb, s.High/mb, s.Size/mb, s.Count, s.Longest)
		// The last clean-up is after the program let go of everything.
		if s.Need < 115*mb || s.Need > 256*mb || s.High < s.Need || s.Low > s.Need || s.Count == 0 || s.Longest == 0 {
			t.Errorf("%s: %+v", gc, s)
		}
		if tr.Take() != (Sum{}) {
			t.Errorf("%s: does not start again", gc)
		}
	}
}

func TestMixedCountsAtTheEndOfTheRow(t *testing.T) {
	var tr Tracker
	line := func(kind string, used string) {
		tr.Line("[1.0s][info][gc] GC(1) Pause Young (" + kind + ") (G1 Evacuation Pause) 900M->" + used + "(2048M) 1.0ms")
	}
	line("Normal", "800M")
	line("Mixed", "600M")
	line("Mixed", "400M")
	if s := tr.Take(); s.Need != 0 || s.Low != 400*mb {
		t.Fatalf("the row is not over: %+v", s)
	}
	line("Normal", "450M")
	if s := tr.Take(); s.Need != 400*mb || s.High != 450*mb {
		t.Fatalf("after the row: %+v", s)
	}
}
