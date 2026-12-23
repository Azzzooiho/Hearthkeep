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
	PlayTime  time.Duration
}

// maxPlayGap is the longest time between two looks at the player list that
// still counts as playing. It bridges a panel restart, but not a long time
// in which nobody knows what happened.
const maxPlayGap = 10 * 60

const seeSQL = `INSERT INTO players_seen (instance_id, name, account_id, first_seen, last_seen, online) VALUES (?1, ?2, ?3, ?4, ?4, 1)
	 ON CONFLICT (instance_id, name) DO UPDATE SET
	   play_seconds = play_seconds + CASE WHEN online = 1 AND ?4 - last_seen BETWEEN 0 AND ?5 THEN ?4 - last_seen ELSE 0 END,
	   last_seen = MAX(last_seen, excluded.last_seen),
	   online = 1,
	   account_id = CASE WHEN excluded.account_id = '' THEN account_id ELSE excluded.account_id END`

// PlayerJoined notes that a player joined. An empty account ID keeps the
// one already known. Reading the same log lines again changes nothing.
func (s *Store) PlayerJoined(ctx context.Context, instanceID, name, accountID string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, seeSQL, instanceID, name, accountID, at.Unix(), maxPlayGap)
	return err
}

// PlayerLeft adds the last stretch of play time and marks the player as gone.
func (s *Store) PlayerLeft(ctx context.Context, instanceID, name string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE players_seen SET
		   play_seconds = play_seconds + CASE WHEN online = 1 AND ?3 - last_seen BETWEEN 0 AND ?4 THEN ?3 - last_seen ELSE 0 END,
		   last_seen = MAX(last_seen, ?3), online = 0
		 WHERE instance_id = ?1 AND name = ?2`, instanceID, name, at.Unix(), maxPlayGap)
	return err
}

// PlayersOnline records everyone who is online now; the others are gone.
// ids maps names to account IDs, where known.
func (s *Store) PlayersOnline(ctx context.Context, instanceID string, names []string, ids map[string]string, at time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, n := range names {
		if _, err := tx.ExecContext(ctx, seeSQL, instanceID, n, ids[n], at.Unix(), maxPlayGap); err != nil {
			return err
		}
	}
	// Everyone just recorded has last_seen = at.
	if _, err := tx.ExecContext(ctx, `UPDATE players_seen SET online = 0 WHERE instance_id = ? AND online = 1 AND last_seen < ?`, instanceID, at.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// ServerStarted forgets who was online before the server started at at.
func (s *Store) ServerStarted(ctx context.Context, instanceID string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE players_seen SET online = 0 WHERE instance_id = ? AND last_seen < ?`, instanceID, at.Unix())
	return err
}

// SeenPlayers lists a server's players, most recent first.
func (s *Store) SeenPlayers(ctx context.Context, instanceID string, limit int) ([]SeenPlayer, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT name, account_id, first_seen, last_seen, play_seconds FROM players_seen WHERE instance_id = ? ORDER BY last_seen DESC, name LIMIT ?`,
		instanceID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SeenPlayer{}
	for rows.Next() {
		var p SeenPlayer
		var first, last, played int64
		if err := rows.Scan(&p.Name, &p.AccountID, &first, &last, &played); err != nil {
			return nil, err
		}
		p.FirstSeen, p.LastSeen, p.PlayTime = time.Unix(first, 0), time.Unix(last, 0), time.Duration(played)*time.Second
		out = append(out, p)
	}
	return out, rows.Err()
}
