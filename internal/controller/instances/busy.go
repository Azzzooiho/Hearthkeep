// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"sort"
)

// Busy names the servers with an operation under way that a restart of the
// panel would cut off (an install, a backup, a stop…).
func (m *Manager) Busy(ctx context.Context) ([]string, error) {
	all, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, in := range all {
		l := m.get(in.ID)
		m.mu.Lock()
		busy := l.busy != ""
		m.mu.Unlock()
		if busy {
			out = append(out, in.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}
