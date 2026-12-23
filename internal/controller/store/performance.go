// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// LagReport is the last answer to "why is it lagging?".
type LagReport struct {
	At     time.Time
	Report json.RawMessage
	// File is the raw profile in the server's folder.
	File string
}

// LagReport returns a server's last report.
func (s *Store) LagReport(ctx context.Context, instanceID string) (LagReport, error) {
	var r LagReport
	var at int64
	var body string
	err := s.DB.QueryRowContext(ctx, `SELECT at, report, file FROM lag_reports WHERE instance_id = ?`, instanceID).Scan(&at, &body, &r.File)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	r.At, r.Report = time.Unix(at, 0), json.RawMessage(body)
	return r, err
}

// SetLagReport replaces a server's report.
func (s *Store) SetLagReport(ctx context.Context, instanceID string, r LagReport) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO lag_reports (instance_id, at, report, file) VALUES (?, ?, ?, ?)
		ON CONFLICT (instance_id) DO UPDATE SET at = excluded.at, report = excluded.report, file = excluded.file`,
		instanceID, r.At.Unix(), string(r.Report), r.File)
	return err
}

// Pregen is the job of making a server's world in advance.
type Pregen struct {
	InstanceID string
	World      string
	Dimension  string
	X, Z       int
	Radius     int
	Shape      string
	State      string
	Problem    string
	Chunks     int64
	Total      int64
	Rate       float64
	// BytesPerChunk is measured on this server when Measured is true.
	BytesPerChunk int64
	Measured      bool
	UpdatedAt     time.Time
}

const pregenColumns = `instance_id, world, dimension, x, z, radius, shape, state, problem, chunks, total, rate, bytes_per_chunk, measured, updated_at`

func scanPregen(row interface{ Scan(...any) error }) (Pregen, error) {
	var p Pregen
	var at int64
	err := row.Scan(&p.InstanceID, &p.World, &p.Dimension, &p.X, &p.Z, &p.Radius, &p.Shape, &p.State, &p.Problem, &p.Chunks, &p.Total, &p.Rate, &p.BytesPerChunk, &p.Measured, &at)
	p.UpdatedAt = time.Unix(at, 0)
	return p, err
}

// Pregen returns a server's job.
func (s *Store) Pregen(ctx context.Context, instanceID string) (Pregen, error) {
	p, err := scanPregen(s.DB.QueryRowContext(ctx, `SELECT `+pregenColumns+` FROM pregen_jobs WHERE instance_id = ?`, instanceID))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// Pregens returns all jobs.
func (s *Store) Pregens(ctx context.Context) ([]Pregen, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+pregenColumns+` FROM pregen_jobs ORDER BY instance_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Pregen
	for rows.Next() {
		p, err := scanPregen(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SavePregen creates or replaces a server's job.
func (s *Store) SavePregen(ctx context.Context, p Pregen) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO pregen_jobs (`+pregenColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.InstanceID, p.World, p.Dimension, p.X, p.Z, p.Radius, p.Shape, p.State, p.Problem, p.Chunks, p.Total, p.Rate, p.BytesPerChunk, p.Measured, time.Now().Unix())
	return err
}

// PregenProgress records how far a job is, unless it ended meanwhile.
func (s *Store) PregenProgress(ctx context.Context, instanceID string, chunks int64, rate float64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE pregen_jobs SET chunks = ?, rate = CASE WHEN ? > 0 THEN ? ELSE rate END, updated_at = ?
		WHERE instance_id = ? AND state IN ('measuring', 'running', 'paused')`, chunks, rate, rate, time.Now().Unix(), instanceID)
	return err
}

// PregenState moves a job from one of the states to another and reports
// whether it was in one of them.
func (s *Store) PregenState(ctx context.Context, instanceID, to, problem string, from ...string) (bool, error) {
	list, err := json.Marshal(from)
	if err != nil {
		return false, err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE pregen_jobs SET state = ?, problem = ?, updated_at = ?,
		chunks = CASE WHEN ? = 'done' THEN total ELSE chunks END
		WHERE instance_id = ? AND state IN (SELECT value FROM json_each(?))`, to, problem, time.Now().Unix(), to, instanceID, string(list))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// WorldMap is a server's live map.
type WorldMap struct {
	InstanceID  string
	Enabled     bool
	IdleOnly    bool
	ShowPlayers bool
	// Hidden are the accounts that are not shown on it.
	Hidden []string
	// Token is the public link, or empty.
	Token string
	// Frozen are the maps the panel paused, to tell them from the ones
	// somebody froze on purpose. SetWorldMap leaves it alone.
	Frozen []string
}

const mapColumns = `instance_id, enabled, idle_only, show_players, hidden, COALESCE(token, ''), frozen`

func scanMap(row *sql.Row) (WorldMap, error) {
	var w WorldMap
	var hidden, frozen string
	if err := row.Scan(&w.InstanceID, &w.Enabled, &w.IdleOnly, &w.ShowPlayers, &hidden, &w.Token, &frozen); err != nil {
		return w, err
	}
	return w, errors.Join(json.Unmarshal([]byte(hidden), &w.Hidden), json.Unmarshal([]byte(frozen), &w.Frozen))
}

// DrawnMaps lists the servers whose live map is on.
func (s *Store) DrawnMaps(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT instance_id FROM world_maps WHERE enabled = 1`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SetFrozenMaps remembers which maps the panel paused.
func (s *Store) SetFrozenMaps(ctx context.Context, instanceID string, frozen []string) error {
	list, err := json.Marshal(append([]string{}, frozen...))
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE world_maps SET frozen = ? WHERE instance_id = ?`, string(list), instanceID)
	return err
}

// WorldMap returns a server's map settings.
func (s *Store) WorldMap(ctx context.Context, instanceID string) (WorldMap, error) {
	w, err := scanMap(s.DB.QueryRowContext(ctx, `SELECT `+mapColumns+` FROM world_maps WHERE instance_id = ?`, instanceID))
	if errors.Is(err, sql.ErrNoRows) {
		return WorldMap{InstanceID: instanceID, IdleOnly: true, ShowPlayers: true, Hidden: []string{}}, nil
	}
	return w, err
}

// WorldMapByToken finds the map a public link belongs to.
func (s *Store) WorldMapByToken(ctx context.Context, token string) (WorldMap, error) {
	if token == "" {
		return WorldMap{}, ErrNotFound
	}
	w, err := scanMap(s.DB.QueryRowContext(ctx, `SELECT `+mapColumns+` FROM world_maps WHERE token = ? AND enabled = 1`, token))
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

// SetWorldMap saves a server's map settings.
func (s *Store) SetWorldMap(ctx context.Context, w WorldMap) error {
	if w.Hidden == nil {
		w.Hidden = []string{}
	}
	hidden, err := json.Marshal(w.Hidden)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO world_maps (instance_id, enabled, idle_only, show_players, hidden, token) VALUES (?, ?, ?, ?, ?, NULLIF(?, ''))
		ON CONFLICT (instance_id) DO UPDATE SET enabled = excluded.enabled, idle_only = excluded.idle_only, show_players = excluded.show_players,
		  hidden = excluded.hidden, token = excluded.token`, w.InstanceID, w.Enabled, w.IdleOnly, w.ShowPlayers, string(hidden), w.Token)
	return err
}
