// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"time"
)

// SeenPlayer is a player who joined a server.
type SeenPlayer struct {
	Name      string
	AccountID string
	FirstSeen time.Time
	LastSeen  time.Time
}

// RecordPlayer notes that a player joined. An empty account ID keeps the
// one already known.
func (s *Store) RecordPlayer(ctx context.Context, instanceID, name, accountID string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO players_seen (instance_id, name, account_id, first_seen, last_seen) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (instance_id, name) DO UPDATE SET
		   last_seen = excluded.last_seen,
		   account_id = CASE WHEN excluded.account_id = '' THEN players_seen.account_id ELSE excluded.account_id END`,
		instanceID, name, accountID, at.Unix(), at.Unix())
	return err
}

// SeenPlayers lists a server's players, most recent first.
func (s *Store) SeenPlayers(ctx context.Context, instanceID string, limit int) ([]SeenPlayer, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT name, account_id, first_seen, last_seen FROM players_seen WHERE instance_id = ? ORDER BY last_seen DESC, name LIMIT ?`,
		instanceID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SeenPlayer{}
	for rows.Next() {
		var p SeenPlayer
		var first, last int64
		if err := rows.Scan(&p.Name, &p.AccountID, &first, &last); err != nil {
			return nil, err
		}
		p.FirstSeen, p.LastSeen = time.Unix(first, 0), time.Unix(last, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}
