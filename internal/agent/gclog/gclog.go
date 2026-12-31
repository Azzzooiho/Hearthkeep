// SPDX-License-Identifier: AGPL-3.0-or-later

// Package gclog reads what Java prints after cleaning up its memory. A
// Java server keeps all the memory it is given, so only this tells how
// much it really needs.
//
// The lines come from -Xlog:gc:stdout:uptime,level,tags (Java 9 and later)
// or -verbose:gc (Java 8). The examples in testdata are real, from Eclipse
// Temurin 8 and 25 with every collector, December 2026.
package gclog

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Event is one clean-up, or a wait for memory.
type Event struct {
	// Used is what was in use afterwards, and Size what Java held, in bytes.
	Used, Size int64
	// Pause is how long the game stood still, 0 when it kept running.
	Pause time.Duration
	// Full is set when everything was cleaned, so Used is what is needed.
	Full bool
	// Mixed is one of a row of clean-ups that together are thorough.
	Mixed bool
}

var (
	modern = regexp.MustCompile(`^\[\d+[.,]\d+s\]\[[a-z]+ *\]\[gc[a-z0-9,+]* *\] (.*)$`)
	old    = regexp.MustCompile(`^\[(?:(?:Full )?GC\b|(?:PSYoungGen|Times:)).*\]\s*$`)
	// "512M->200M(1024M)", ZGC's "228M(89%)->120M(47%)" and "3324K->3210K(11904K)".
	sizes  = regexp.MustCompile(`(\d+)([KMG])(?:\(\d+%\))?->(\d+)([KMG])(?:\((\d+)(?:([KMG])|%)\))?`)
	millis = regexp.MustCompile(`(\d+)[.,](\d+)ms$`)
	secs   = regexp.MustCompile(`(\d+)[.,](\d+) secs\]\s*$`)
)

// Parse reads a console line. ours is true for every line that these
// options add to the console, also those without numbers.
func Parse(line string) (e Event, counts, ours bool) {
	text := ""
	if m := modern.FindStringSubmatch(line); m != nil {
		text = m[1]
	} else if old.MatchString(line) {
		text = line
	} else {
		return e, false, false
	}
	m := sizes.FindStringSubmatch(text)
	if m != nil {
		e.Used = bytesOf(m[3], m[4])
		if m[6] != "" {
			e.Size = bytesOf(m[5], m[6])
		}
	}
	stands := strings.Contains(text, "Pause") || strings.Contains(text, "Allocation Stall") || strings.HasPrefix(text, "[")
	if p := millis.FindStringSubmatch(text); p != nil && stands {
		e.Pause = fraction(p[1], p[2], time.Millisecond)
	} else if p := secs.FindStringSubmatch(text); p != nil && stands {
		e.Pause = fraction(p[1], p[2], time.Second)
	}
	if m == nil {
		return e, e.Pause > 0, true
	}
	e.Full = strings.Contains(text, "Full") || strings.Contains(text, "Major Collection") || strings.Contains(text, "Concurrent cleanup") ||
		strings.Contains(text, "Garbage Collection (") // ZGC before generations
	e.Mixed = strings.Contains(strings.ToLower(text), "(mixed)")
	return e, true, true
}

func bytesOf(n, unit string) int64 {
	v, _ := strconv.ParseInt(n, 10, 40)
	return v << map[string]int{"K": 10, "M": 20, "G": 30}[unit]
}

func fraction(whole, part string, unit time.Duration) time.Duration {
	v, _ := strconv.ParseFloat(whole+"."+part, 64)
	return time.Duration(v * float64(unit))
}

// Sum is what happened since the last look.
type Sum struct {
	// Low and High are the least and most in use after a clean-up, and
	// Need the most after a thorough one. 0 means there was none.
	Low, High, Need int64
	Size            int64
	Count           int64
	Paused, Longest time.Duration
}

// Tracker adds up events.
type Tracker struct {
	mu    sync.Mutex
	sum   Sum
	mixed int64 // used after the newest of a row of mixed clean-ups
}

// Line reads a console line and reports whether it is Java's own.
func (t *Tracker) Line(line string) bool {
	e, counts, ours := Parse(line)
	if !counts {
		return ours
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s := &t.sum
	s.Paused += e.Pause
	s.Longest = max(s.Longest, e.Pause)
	if e.Used == 0 {
		return true
	}
	s.Count++
	if s.Low == 0 || e.Used < s.Low {
		s.Low = e.Used
	}
	s.High, s.Size = max(s.High, e.Used), max(s.Size, e.Size)
	switch {
	case e.Full:
		s.Need, t.mixed = max(s.Need, e.Used), 0
	case e.Mixed:
		t.mixed = e.Used
	case t.mixed > 0:
		s.Need, t.mixed = max(s.Need, t.mixed), 0
	}
	return true
}

// Take returns what was added up and starts again.
func (t *Tracker) Take() Sum {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.sum
	t.sum = Sum{}
	return s
}
