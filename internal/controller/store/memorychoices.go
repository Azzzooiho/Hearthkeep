// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"time"
)

// What someone did with a suggestion for a server's memory.
const (
	MemoryApplied = "applied"
	MemoryUndone  = "undone"
	MemoryKept    = "kept" // they want to keep what it has
)

// MemoryChoice is one such decision. From and To are the memory setting,
// in MiB.
type MemoryChoice struct {
	ID         int64
	InstanceID string
	At         time.Time
	Kind       string
	From, To   int
	Setup      string
	By         string
}

// AddMemoryChoice records a decision.
func (s *Store) AddMemoryChoice(ctx context.Context, c MemoryChoice) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO memory_choices (instance_id, at, kind, from_mib, to_mib, setup, created_by) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.InstanceID, c.At.Unix(), c.Kind, c.From, c.To, c.Setup, c.By)
	return ignoreDeleted(err)
}

// MemoryChoices returns a server's decisions, oldest first.
func (s *Store) MemoryChoices(ctx context.Context, id string) ([]MemoryChoice, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, instance_id, at, kind, from_mib, to_mib, setup, created_by FROM memory_choices WHERE instance_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []MemoryChoice
	for rows.Next() {
		var c MemoryChoice
		var at int64
		if err := rows.Scan(&c.ID, &c.InstanceID, &at, &c.Kind, &c.From, &c.To, &c.Setup, &c.By); err != nil {
			return nil, err
		}
		c.At = time.Unix(at, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}
