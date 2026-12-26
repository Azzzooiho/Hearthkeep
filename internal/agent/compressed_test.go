// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import "testing"

func TestCompressedExtra(t *testing.T) {
	for _, c := range []struct {
		limit int64
		size  uint64
		want  int64
	}{{12, 100, 6}, {12, 4, 4}, {12, 0, 0}, {12, 1<<64 - 1, 6}} {
		if got := compressedExtra(c.limit, c.size); got != c.want {
			t.Errorf("limit %d, room %d: %d", c.limit, c.size, got)
		}
	}
}
