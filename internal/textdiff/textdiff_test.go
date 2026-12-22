// SPDX-License-Identifier: AGPL-3.0-or-later

package textdiff

import (
	"slices"
	"strings"
	"testing"
)

func show(ls []Line) string {
	mark := map[string]string{Same: " ", Added: "+", Removed: "-", Gap: "~"}
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(mark[l.Kind] + l.Text + "|")
	}
	return b.String()
}

func TestDiff(t *testing.T) {
	for _, c := range []struct{ name, a, b, want string }{
		{"same", "a\nb\n", "a\r\nb", ""},
		{"change", "a\nb\nc\nd\ne\nf\n", "a\nb\nc\nX\ne\nf\n", " c|-d|+X| e|"},
		{"two places", "1\n2\n3\n4\n5\n6\n7\n", "0\n1\n2\n3\n4\n5\n6\n", "+0| 1|~| 6|-7|"},
		{"from nothing", "", "a\n", "+a|"},
		{"to nothing", "a\n", "", "-a|"},
		{"moved", "a\nb\nc\n", "b\nc\na\n", "-a| b| c|+a|"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := show(Diff(Lines(c.a), Lines(c.b), 1)); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestDiffHuge(t *testing.T) {
	a, b := slices.Repeat([]string{"a"}, 3000), slices.Repeat([]string{"b"}, 3000)
	if n := len(Diff(a, b, 1)); n != 6000 {
		t.Fatalf("%d lines", n)
	}
}
