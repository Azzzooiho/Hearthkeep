// SPDX-License-Identifier: AGPL-3.0-or-later

// Package textdiff compares two texts line by line.
package textdiff

import "strings"

// Kinds of diff lines.
const (
	Same    = "same"
	Added   = "added"
	Removed = "removed"
	// Gap stands for unchanged lines left out.
	Gap = "gap"
)

// Line is one line of a diff.
type Line struct {
	Kind string `json:"kind" enum:"same,added,removed,gap"`
	Text string `json:"text"`
}

// maxCells bounds the comparison table; beyond it the changed part is
// shown as removed and added as a whole.
const maxCells = 4_000_000

// Lines splits text into lines without their line ends.
func Lines(text string) []string {
	if text == "" {
		return nil
	}
	ls := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i := range ls {
		ls[i] = strings.TrimSuffix(ls[i], "\r")
	}
	return ls
}

// Diff returns the changes from a to b with up to context unchanged lines
// around each.
func Diff(a, b []string, context int) []Line {
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	ea, eb := len(a), len(b)
	for ea > start && eb > start && a[ea-1] == b[eb-1] {
		ea--
		eb--
	}
	var all []Line
	add := func(kind string, ls []string) {
		for _, l := range ls {
			all = append(all, Line{kind, l})
		}
	}
	add(Same, a[:start])
	all = append(all, middle(a[start:ea], b[start:eb])...)
	add(Same, a[ea:])
	return trim(all, context)
}

// middle compares by longest common subsequence.
func middle(a, b []string) []Line {
	var out []Line
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > maxCells {
		for _, l := range a {
			out = append(out, Line{Removed, l})
		}
		for _, l := range b {
			out = append(out, Line{Added, l})
		}
		return out
	}
	w := len(b) + 1
	t := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i*w+j] = t[(i+1)*w+j+1] + 1
			} else {
				t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, Line{Same, a[i]})
			i++
			j++
		case j == len(b) || i < len(a) && t[(i+1)*w+j] >= t[i*w+j+1]:
			out = append(out, Line{Removed, a[i]})
			i++
		default:
			out = append(out, Line{Added, b[j]})
			j++
		}
	}
	return out
}

func trim(all []Line, context int) []Line {
	keep := make([]bool, len(all))
	for i, l := range all {
		if l.Kind == Same {
			continue
		}
		for k := max(0, i-context); k <= min(len(all)-1, i+context); k++ {
			keep[k] = true
		}
	}
	out := []Line{}
	for i, l := range all {
		if keep[i] {
			out = append(out, l)
		} else if len(out) > 0 && out[len(out)-1].Kind != Gap {
			out = append(out, Line{Kind: Gap})
		}
	}
	if n := len(out); n > 0 && out[n-1].Kind == Gap {
		out = out[:n-1]
	}
	return out
}
