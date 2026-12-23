// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// SeasonChange is a season change that is under way.
type SeasonChange struct {
	InstanceID string
	Step       string
	Plan       json.RawMessage
}

// SeasonChange returns a server's change under way, or ErrNotFound.
func (s *Store) SeasonChange(ctx context.Context, instanceID string) (SeasonChange, error) {
	c := SeasonChange{InstanceID: instanceID}
	var plan string
	err := s.DB.QueryRowContext(ctx, `SELECT step, plan FROM season_changes WHERE instance_id = ?`, instanceID).Scan(&c.Step, &plan)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	c.Plan = json.RawMessage(plan)
	return c, err
}

// PutSeasonChange records how far a change is.
func (s *Store) PutSeasonChange(ctx context.Context, c SeasonChange) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO season_changes (instance_id, step, plan) VALUES (?, ?, ?)
		ON CONFLICT (instance_id) DO UPDATE SET step = excluded.step, plan = excluded.plan`, c.InstanceID, c.Step, string(c.Plan))
	return err
}

// DropSeasonChange forgets a change that is finished or undone.
func (s *Store) DropSeasonChange(ctx context.Context, instanceID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM season_changes WHERE instance_id = ?`, instanceID)
	return err
}

// SeasonEnd is everything that changes in the panel when a season ends.
type SeasonEnd struct {
	InstanceID string
	Number     int
	Name       string
	World      string
	At         time.Time
	Archive    string
	Size       int64
	Settings   map[string]any
	// Rules wait for the new world's first start.
	Rules []GameruleChange
	// KeepStats starts the new season with the players' numbers.
	KeepStats bool
	// Step is what is left to do.
	Step string
}

// EndSeason ends a season and starts the next one, all or nothing.
func (s *Store) EndSeason(ctx context.Context, e SeasonEnd) error {
	settings, err := json.Marshal(e.Settings)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	at := e.At.Unix()
	res, err := tx.ExecContext(ctx, `UPDATE seasons SET name = ?, ended_at = ?, world = ?, archive = ?, archive_size = ? WHERE instance_id = ? AND number = ? AND ended_at IS NULL`,
		e.Name, at, e.World, e.Archive, e.Size, e.InstanceID, e.Number)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	next := e.Number + 1
	type stmt struct {
		q    string
		args []any
	}
	list := []stmt{
		{`INSERT INTO seasons (instance_id, number, started_at, world) VALUES (?, ?, ?, ?)`, []any{e.InstanceID, next, at, e.World}},
		{`UPDATE instances SET settings = ? WHERE id = ?`, []any{string(settings), e.InstanceID}},
		{`DELETE FROM gamerule_changes WHERE instance_id = ? AND world = ?`, []any{e.InstanceID, e.World}},
		{`DELETE FROM pregen_jobs WHERE instance_id = ?`, []any{e.InstanceID}},
		{`UPDATE season_changes SET step = ? WHERE instance_id = ?`, []any{e.Step, e.InstanceID}},
	}
	for _, r := range e.Rules {
		list = append(list, stmt{`INSERT INTO gamerule_changes (instance_id, world, dimension, rule, value) VALUES (?, ?, ?, ?, ?)`,
			[]any{e.InstanceID, e.World, r.Dimension, r.Rule, r.Value}})
	}
	if e.KeepStats {
		list = append(list,
			stmt{`INSERT INTO player_stats (instance_id, season, world, account_id, name, counts, firsts, stats_time, firsts_time, updated_at)
				SELECT instance_id, ?, world, account_id, name, counts, firsts, 0, 0, ? FROM player_stats WHERE instance_id = ? AND season = ? AND world = ?`,
				[]any{next, at, e.InstanceID, e.Number, e.World}},
			stmt{`INSERT INTO year_starts (instance_id, season, world, account_id, year, counts)
				SELECT instance_id, season, world, account_id, ?, counts FROM player_stats WHERE instance_id = ? AND season = ?`,
				[]any{e.At.Year(), e.InstanceID, next}})
	}
	for _, x := range list {
		if _, err := tx.ExecContext(ctx, x.q, x.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RenameSeason changes a season's name.
func (s *Store) RenameSeason(ctx context.Context, instanceID string, number int, name string) error {
	return s.one(ctx, `UPDATE seasons SET name = ? WHERE instance_id = ? AND number = ?`, name, instanceID, number)
}

// DropSeasonArchive notes that a season's world was deleted.
func (s *Store) DropSeasonArchive(ctx context.Context, instanceID string, number int) error {
	return s.one(ctx, `UPDATE seasons SET archive = '', archive_size = 0 WHERE instance_id = ? AND number = ?`, instanceID, number)
}

// YearCounts is what a player's numbers were at two times.
type YearCounts struct {
	InstanceID, AccountID, Name string
	From, To                    map[string]int64
}

// YearCounts returns the numbers every player of a server had when a year
// began and when it ended (or now), for each season and world.
func (s *Store) YearCounts(ctx context.Context, instanceID string, year int) ([]YearCounts, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT p.account_id, p.name, y.counts,
			COALESCE((SELECT n.counts FROM year_starts n WHERE n.instance_id = y.instance_id AND n.season = y.season AND n.world = y.world
				AND n.account_id = y.account_id AND n.year > y.year ORDER BY n.year LIMIT 1), p.counts)
		 FROM year_starts y JOIN player_stats p USING (instance_id, season, world, account_id)
		 WHERE y.instance_id = ? AND y.year = ?`, instanceID, year)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []YearCounts
	for rows.Next() {
		c := YearCounts{InstanceID: instanceID}
		var from, to string
		if err := rows.Scan(&c.AccountID, &c.Name, &from, &to); err != nil {
			return nil, err
		}
		if err := errors.Join(json.Unmarshal([]byte(from), &c.From), json.Unmarshal([]byte(to), &c.To)); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeathsBetween counts deaths by player name and cause.
func (s *Store) DeathsBetween(ctx context.Context, instanceID string, from, to time.Time) (map[string]map[string]int64, error) {
	return s.deaths(ctx, `at_ms >= ? AND at_ms < ?`, instanceID, from.UnixMilli(), to.UnixMilli())
}

func (s *Store) deaths(ctx context.Context, where string, args ...any) (map[string]map[string]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name, cause, COUNT(*) FROM player_deaths WHERE instance_id = ? AND `+where+` GROUP BY name, cause`, args...) //nolint:gosec // where is a constant
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]map[string]int64{}
	for rows.Next() {
		var name, cause string
		var n int64
		if err := rows.Scan(&name, &cause, &n); err != nil {
			return nil, err
		}
		if out[name] == nil {
			out[name] = map[string]int64{}
		}
		out[name][cause] = n
	}
	return out, rows.Err()
}
