// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Season is a stretch of a server's life with its own leaderboards.
type Season struct {
	Number    int
	Name      string // empty until someone names it
	StartedAt time.Time
	EndedAt   *time.Time
	// World is the world it is played in, as last seen.
	World string
	// Archive is the file with its world, or empty.
	Archive     string
	ArchiveSize int64
}

// Seasons lists a server's seasons, the current one first. There is always
// a current one.
func (s *Store) Seasons(ctx context.Context, instanceID string) ([]Season, error) {
	if _, err := s.DB.ExecContext(ctx,
		`INSERT INTO seasons (instance_id, number, started_at)
		 SELECT id, 1, created_at FROM instances WHERE id = ?1 AND NOT EXISTS (SELECT 1 FROM seasons WHERE instance_id = ?1)`, instanceID); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT number, name, started_at, ended_at, world, archive, archive_size FROM seasons WHERE instance_id = ? ORDER BY number DESC`, instanceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Season{}
	for rows.Next() {
		var x Season
		var started int64
		var ended sql.NullInt64
		if err := rows.Scan(&x.Number, &x.Name, &started, &ended, &x.World, &x.Archive, &x.ArchiveSize); err != nil {
			return nil, err
		}
		x.StartedAt = time.Unix(started, 0)
		if ended.Valid {
			t := time.Unix(ended.Int64, 0)
			x.EndedAt = &t
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SetSeasonWorld notes which world a season is played in.
func (s *Store) SetSeasonWorld(ctx context.Context, instanceID string, number int, world string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE seasons SET world = ?3 WHERE instance_id = ?1 AND number = ?2 AND world <> ?3`, instanceID, number, world)
	return err
}

// PlayerStats is what the game counted for one player in one world.
type PlayerStats struct {
	AccountID string
	Name      string
	Counts    map[string]int64
	// Firsts are the times (Unix seconds) things were first done.
	Firsts map[string]int64
	// StatsTime and FirstsTime are when the files read last were written.
	StatsTime, FirstsTime int64
	UpdatedAt             time.Time
}

// PlayerStats returns every player's numbers for a season and world.
func (s *Store) PlayerStats(ctx context.Context, instanceID string, season int, world string) ([]PlayerStats, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT account_id, name, counts, firsts, stats_time, firsts_time, updated_at FROM player_stats
		 WHERE instance_id = ? AND season = ? AND world = ? ORDER BY name COLLATE NOCASE`, instanceID, season, world)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []PlayerStats{}
	for rows.Next() {
		var p PlayerStats
		var counts, firsts string
		var updated int64
		if err := rows.Scan(&p.AccountID, &p.Name, &counts, &firsts, &p.StatsTime, &p.FirstsTime, &updated); err != nil {
			return nil, err
		}
		if err := errors.Join(json.Unmarshal([]byte(counts), &p.Counts), json.Unmarshal([]byte(firsts), &p.Firsts)); err != nil {
			return nil, err
		}
		p.UpdatedAt = time.Unix(updated, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SavePlayerStats replaces one player's numbers.
func (s *Store) SavePlayerStats(ctx context.Context, instanceID string, season int, world string, p PlayerStats) error {
	counts, err := json.Marshal(p.Counts)
	if err != nil {
		return err
	}
	firsts, err := json.Marshal(p.Firsts)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// The first numbers of a year are counted from the last ones before.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO year_starts (instance_id, season, world, account_id, year, counts)
		 VALUES (?1, ?2, ?3, ?4, ?5, COALESCE((SELECT counts FROM player_stats WHERE instance_id = ?1 AND season = ?2 AND world = ?3 AND account_id = ?4), '{}'))
		 ON CONFLICT DO NOTHING`, instanceID, season, world, p.AccountID, p.UpdatedAt.Year()); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO player_stats (instance_id, season, world, account_id, name, counts, firsts, stats_time, firsts_time, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (instance_id, season, world, account_id) DO UPDATE SET name = excluded.name, counts = excluded.counts,
		   firsts = excluded.firsts, stats_time = excluded.stats_time, firsts_time = excluded.firsts_time, updated_at = excluded.updated_at`,
		instanceID, season, world, p.AccountID, p.Name, string(counts), string(firsts), p.StatsTime, p.FirstsTime, p.UpdatedAt.Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}

// PlayerDied notes a death in the current season. Noting the same one
// again changes nothing.
func (s *Store) PlayerDied(ctx context.Context, instanceID, name, cause string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO player_deaths (instance_id, season, name, cause, at_ms)
		 VALUES (?1, COALESCE((SELECT MAX(number) FROM seasons WHERE instance_id = ?1), 1), ?2, ?3, ?4) ON CONFLICT DO NOTHING`,
		instanceID, name, cause, at.UnixMilli())
	return err
}

// DeathCauses counts a season's deaths by player name and cause.
func (s *Store) DeathCauses(ctx context.Context, instanceID string, season int) (map[string]map[string]int64, error) {
	return s.deaths(ctx, `season = ?`, instanceID, season)
}

// HiddenPlayers returns the accounts that are kept off the leaderboards.
func (s *Store) HiddenPlayers(ctx context.Context, instanceID string) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT account_id FROM hidden_players WHERE instance_id = ?`, instanceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// HidePlayer keeps an account off the leaderboards, or shows it again.
func (s *Store) HidePlayer(ctx context.Context, instanceID, accountID string, hidden bool) error {
	q := `DELETE FROM hidden_players WHERE instance_id = ? AND account_id = ?`
	if hidden {
		q = `INSERT INTO hidden_players (instance_id, account_id) VALUES (?, ?) ON CONFLICT DO NOTHING`
	}
	_, err := s.DB.ExecContext(ctx, q, instanceID, accountID)
	return err
}
