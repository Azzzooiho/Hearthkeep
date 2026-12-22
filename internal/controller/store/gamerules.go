// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"time"
)

// GameruleChange is a rule set in the panel that the world's files may not
// have yet.
type GameruleChange struct {
	InstanceID string
	World      string
	Dimension  string
	Rule       string
	Value      string
	// AppliedAt is when the running game was told, or nil while it waits
	// for the next start.
	AppliedAt *time.Time
}

// GameruleChanges returns the changes made to a world.
func (s *Store) GameruleChanges(ctx context.Context, id, world string) ([]GameruleChange, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT dimension, rule, value, applied_at FROM gamerule_changes
		WHERE instance_id = ? AND world = ? ORDER BY dimension, rule`, id, world)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []GameruleChange
	for rows.Next() {
		c := GameruleChange{InstanceID: id, World: world}
		var at sql.NullInt64
		if err := rows.Scan(&c.Dimension, &c.Rule, &c.Value, &at); err != nil {
			return nil, err
		}
		if at.Valid {
			t := time.Unix(at.Int64, 0)
			c.AppliedAt = &t
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PutGameruleChange records a change, in place of an earlier one.
func (s *Store) PutGameruleChange(ctx context.Context, c GameruleChange) error {
	var at any
	if c.AppliedAt != nil {
		at = c.AppliedAt.Unix()
	}
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO gamerule_changes (instance_id, world, dimension, rule, value, applied_at)
		VALUES (?, ?, ?, ?, ?, ?)`, c.InstanceID, c.World, c.Dimension, c.Rule, c.Value, at)
	return err
}

// DropGameruleChange forgets a change, for example once it is in the files.
func (s *Store) DropGameruleChange(ctx context.Context, c GameruleChange) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM gamerule_changes WHERE instance_id = ? AND world = ? AND dimension = ? AND rule = ?`,
		c.InstanceID, c.World, c.Dimension, c.Rule)
	return err
}
