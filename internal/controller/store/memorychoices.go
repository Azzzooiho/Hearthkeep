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

// MemoryPeak sums up a server's use with one setup and one limit.
type MemoryPeak struct {
	Setup string
	Limit int64
	// Highest is the most it held, with what was put away.
	Highest       int64
	Since         time.Time
	Ready, Played time.Duration
	SeesPlayers   bool
}

// MemoryPeaks sums up all servers' use since a time.
func (s *Store) MemoryPeaks(ctx context.Context, since time.Time) (map[string][]MemoryPeak, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT instance_id, setup, limit_bytes, MAX(own_max + COALESCE(swap_max, 0)), MIN(ts), SUM(ready_s), SUM(played_s), COUNT(players_max) > 0
		FROM memory_use WHERE ts >= ? AND limit_bytes > 0 GROUP BY instance_id, setup, limit_bytes`, since.Unix())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]MemoryPeak{}
	for rows.Next() {
		var id string
		var p MemoryPeak
		var ts, ready, played int64
		if err := rows.Scan(&id, &p.Setup, &p.Limit, &p.Highest, &ts, &ready, &played, &p.SeesPlayers); err != nil {
			return nil, err
		}
		p.Since, p.Ready, p.Played = time.Unix(ts, 0), time.Duration(ready)*time.Second, time.Duration(played)*time.Second
		out[id] = append(out[id], p)
	}
	return out, rows.Err()
}
