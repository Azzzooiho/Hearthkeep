// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
)

// RaceNames are the names of a track and its cars for people.
type RaceNames struct {
	Track string            `json:"track"`
	Cars  map[string]string `json:"cars"`
}

// RaceResult is a session that was driven on a server.
type RaceResult struct {
	ID         int64
	InstanceID string
	File       string
	Hash       string
	UploadedBy string
	Names      RaceNames
	Session    *racing.Session
}

const raceCols = `id, instance_id, file, hash, uploaded_by, names, data`

func scanRace(row interface{ Scan(...any) error }) (RaceResult, error) {
	var r RaceResult
	var names, data string
	if err := row.Scan(&r.ID, &r.InstanceID, &r.File, &r.Hash, &r.UploadedBy, &names, &data); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return r, err
	}
	if err := json.Unmarshal([]byte(names), &r.Names); err != nil {
		return r, err
	}
	return r, json.Unmarshal([]byte(data), &r.Session)
}

// AddRace saves a result. added is false when the same file was there
// already; id is then the one it has.
func (s *Store) AddRace(ctx context.Context, r RaceResult) (id int64, added bool, err error) {
	names, err := json.Marshal(r.Names)
	if err != nil {
		return 0, false, err
	}
	data, err := json.Marshal(r.Session)
	if err != nil {
		return 0, false, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, `SELECT id FROM race_results WHERE instance_id = ? AND hash = ?`, r.InstanceID, r.Hash).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, false, err
	}
	x := r.Session
	err = tx.QueryRowContext(ctx, `INSERT INTO race_results (instance_id, file, hash, track, layout, kind, at, uploaded_by, names, data)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		r.InstanceID, r.File, r.Hash, x.Track, x.Layout, x.Kind, x.At.Unix(), r.UploadedBy, string(names), string(data)).Scan(&id)
	if err != nil {
		return 0, false, err
	}
	for _, b := range racing.BestLaps(x) {
		d := x.Drivers[b.Driver]
		if _, err := tx.ExecContext(ctx, `INSERT INTO race_bests (result_id, driver, name, model, ms) VALUES (?, ?, ?, ?, ?)`, id, d.Key, d.Name, b.Model, b.Time); err != nil {
			return 0, false, err
		}
	}
	return id, true, tx.Commit()
}

// Race returns one result of a server.
func (s *Store) Race(ctx context.Context, instanceID string, id int64) (RaceResult, error) {
	return scanRace(s.DB.QueryRowContext(ctx, `SELECT `+raceCols+` FROM race_results WHERE instance_id = ? AND id = ?`, instanceID, id))
}

// Races lists a server's results, the newest first. kind may be empty.
func (s *Store) Races(ctx context.Context, instanceID, kind string, limit, offset int) ([]RaceResult, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+raceCols+` FROM race_results WHERE instance_id = ?1 AND (?2 = '' OR kind = ?2)
		ORDER BY at DESC, id DESC LIMIT ?3 OFFSET ?4`, instanceID, kind, limit, offset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []RaceResult{}
	for rows.Next() {
		r, err := scanRace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// QualifyingFor finds the qualifying that belongs to a race: the last one
// on the same track in the six hours before it. 0 is none.
func (s *Store) QualifyingFor(ctx context.Context, r RaceResult) (int64, error) {
	var id int64
	x := r.Session
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM race_results WHERE instance_id = ? AND kind = 'qualify' AND track = ? AND layout = ? AND at <= ? AND at > ?
		ORDER BY at DESC LIMIT 1`, r.InstanceID, x.Track, x.Layout, x.At.Unix(), x.At.Add(-6*time.Hour).Unix()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// DeleteRace removes a result with its corrections.
func (s *Store) DeleteRace(ctx context.Context, instanceID string, id int64) error {
	return s.one(ctx, `DELETE FROM race_results WHERE instance_id = ? AND id = ?`, instanceID, id)
}

// one runs a statement that must change a row.
func (s *Store) one(ctx context.Context, query string, args ...any) error {
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// RaceFile is a result file that was looked at.
type RaceFile struct {
	File, Stamp string
	Problem     json.RawMessage // nil: read without trouble
}

// RaceFiles lists the files looked at.
func (s *Store) RaceFiles(ctx context.Context, instanceID string) (map[string]RaceFile, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT file, stamp, problem FROM race_files WHERE instance_id = ?`, instanceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]RaceFile{}
	for rows.Next() {
		var f RaceFile
		var p string
		if err := rows.Scan(&f.File, &f.Stamp, &p); err != nil {
			return nil, err
		}
		if p != "" {
			f.Problem = json.RawMessage(p)
		}
		out[f.File] = f
	}
	return out, rows.Err()
}

// SetRaceFile notes that a file was looked at.
func (s *Store) SetRaceFile(ctx context.Context, instanceID string, f RaceFile) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO race_files (instance_id, file, stamp, problem) VALUES (?, ?, ?, ?)
		ON CONFLICT (instance_id, file) DO UPDATE SET stamp = excluded.stamp, problem = excluded.problem`, instanceID, f.File, f.Stamp, string(f.Problem))
	return err
}

// RaceRecord is a driver's best lap on a track with a car.
type RaceRecord struct {
	Track, Layout, Model string
	Driver, Name         string
	Millis               int64
	At                   time.Time
	ResultID             int64
	Names                RaceNames
}

// RaceRecords lists the best laps on a server, the fastest first.
func (s *Store) RaceRecords(ctx context.Context, instanceID string) ([]RaceRecord, error) {
	// With MIN(), SQLite takes the other columns from the row that has it.
	rows, err := s.DB.QueryContext(ctx, `SELECT r.track, r.layout, b.model, b.driver, b.name, MIN(b.ms), r.at, r.id, r.names
		FROM race_bests b JOIN race_results r ON r.id = b.result_id WHERE r.instance_id = ?
		GROUP BY r.track, r.layout, b.model, b.driver ORDER BY r.track, r.layout, MIN(b.ms) LIMIT 5000`, instanceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []RaceRecord{}
	for rows.Next() {
		var r RaceRecord
		var at int64
		var names string
		if err := rows.Scan(&r.Track, &r.Layout, &r.Model, &r.Driver, &r.Name, &r.Millis, &at, &r.ResultID, &names); err != nil {
			return nil, err
		}
		r.At = time.Unix(at, 0)
		if err := json.Unmarshal([]byte(names), &r.Names); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RaceCorrection is a decision about a result.
type RaceCorrection struct {
	ID       int64
	ResultID int64
	racing.Correction
	Reason string
	By     string
	At     time.Time
}

// RaceCorrections lists the corrections of a result, the oldest first.
func (s *Store) RaceCorrections(ctx context.Context, resultID int64) ([]RaceCorrection, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, result_id, driver, kind, millis, reason, by_name, at FROM race_corrections WHERE result_id = ? ORDER BY id`, resultID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []RaceCorrection{}
	for rows.Next() {
		var c RaceCorrection
		var at int64
		if err := rows.Scan(&c.ID, &c.ResultID, &c.Driver, &c.Kind, &c.Millis, &c.Reason, &c.By, &at); err != nil {
			return nil, err
		}
		c.At = time.Unix(at, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}

// AddRaceCorrection saves a correction.
func (s *Store) AddRaceCorrection(ctx context.Context, c RaceCorrection) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO race_corrections (result_id, driver, kind, millis, reason, by_name, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ResultID, c.Driver, c.Kind, c.Millis, c.Reason, c.By, c.At.Unix())
	return err
}

// DeleteRaceCorrection takes a correction back.
func (s *Store) DeleteRaceCorrection(ctx context.Context, resultID, id int64) error {
	return s.one(ctx, `DELETE FROM race_corrections WHERE result_id = ? AND id = ?`, resultID, id)
}

// RaceDrivers maps drivers to panel accounts.
func (s *Store) RaceDrivers(ctx context.Context) (map[string]User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.driver, u.id, u.username FROM race_drivers d JOIN users u ON u.id = d.user_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]User{}
	for rows.Next() {
		var d string
		var u User
		if err := rows.Scan(&d, &u.ID, &u.Username); err != nil {
			return nil, err
		}
		out[d] = u
	}
	return out, rows.Err()
}

// LinkRaceDriver says which account a driver is; 0 is none.
func (s *Store) LinkRaceDriver(ctx context.Context, driver string, userID int64) error {
	if userID == 0 {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM race_drivers WHERE driver = ?`, driver)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO race_drivers (driver, user_id) VALUES (?, ?) ON CONFLICT (driver) DO UPDATE SET user_id = excluded.user_id`, driver, userID)
	return err
}

// Championship is a series of races.
type Championship struct {
	ID         int64
	InstanceID string
	Name       string
	Points     racing.Points
	Drop       int
	Teams      []racing.Team
	Rounds     []ChampionshipRound
	CreatedAt  time.Time
	FinishedAt *time.Time
}

// ChampionshipRound is a race that counts, or will. IDs are 0 when there is
// no result yet.
type ChampionshipRound struct {
	Name      string
	RaceID    int64
	QualifyID int64
}

const champCols = `id, instance_id, name, points, drop_rounds, teams, created_at, finished_at`

func (s *Store) scanChampionship(ctx context.Context, row interface{ Scan(...any) error }) (Championship, error) {
	var c Championship
	var points, teams string
	var created int64
	var finished sql.NullInt64
	if err := row.Scan(&c.ID, &c.InstanceID, &c.Name, &points, &c.Drop, &teams, &created, &finished); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return c, err
	}
	c.CreatedAt = time.Unix(created, 0)
	if finished.Valid {
		t := time.Unix(finished.Int64, 0)
		c.FinishedAt = &t
	}
	if err := errors.Join(json.Unmarshal([]byte(points), &c.Points), json.Unmarshal([]byte(teams), &c.Teams)); err != nil {
		return c, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT name, COALESCE(race_id, 0), COALESCE(qualify_id, 0) FROM championship_rounds WHERE championship_id = ? ORDER BY number`, c.ID)
	if err != nil {
		return c, err
	}
	defer func() { _ = rows.Close() }()
	c.Rounds = []ChampionshipRound{}
	for rows.Next() {
		var r ChampionshipRound
		if err := rows.Scan(&r.Name, &r.RaceID, &r.QualifyID); err != nil {
			return c, err
		}
		c.Rounds = append(c.Rounds, r)
	}
	return c, rows.Err()
}

// Championship returns one of a server's championships.
func (s *Store) Championship(ctx context.Context, instanceID string, id int64) (Championship, error) {
	return s.scanChampionship(ctx, s.DB.QueryRowContext(ctx, `SELECT `+champCols+` FROM championships WHERE instance_id = ? AND id = ?`, instanceID, id))
}

// Championships lists a server's championships, the newest first.
func (s *Store) Championships(ctx context.Context, instanceID string) ([]Championship, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM championships WHERE instance_id = ? ORDER BY id DESC`, instanceID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out := []Championship{}
	for _, id := range ids {
		c, err := s.Championship(ctx, instanceID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// SaveChampionship adds a championship (ID 0) or replaces one.
func (s *Store) SaveChampionship(ctx context.Context, c Championship) (int64, error) {
	points, err := json.Marshal(c.Points)
	if err != nil {
		return 0, err
	}
	if c.Teams == nil {
		c.Teams = []racing.Team{}
	}
	teams, err := json.Marshal(c.Teams)
	if err != nil {
		return 0, err
	}
	var finished any
	if c.FinishedAt != nil {
		finished = c.FinishedAt.Unix()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if c.ID == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO championships (instance_id, name, points, drop_rounds, teams, created_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			c.InstanceID, c.Name, string(points), c.Drop, string(teams), c.CreatedAt.Unix(), finished).Scan(&c.ID)
	} else {
		var res sql.Result
		res, err = tx.ExecContext(ctx, `UPDATE championships SET name = ?, points = ?, drop_rounds = ?, teams = ?, finished_at = ? WHERE id = ? AND instance_id = ?`,
			c.Name, string(points), c.Drop, string(teams), finished, c.ID, c.InstanceID)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				return 0, ErrNotFound
			}
		}
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM championship_rounds WHERE championship_id = ?`, c.ID); err != nil {
		return 0, err
	}
	for i, r := range c.Rounds {
		if _, err := tx.ExecContext(ctx, `INSERT INTO championship_rounds (championship_id, number, name, race_id, qualify_id) VALUES (?, ?, ?, NULLIF(?, 0), NULLIF(?, 0))`,
			c.ID, i+1, r.Name, r.RaceID, r.QualifyID); err != nil {
			return 0, err
		}
	}
	return c.ID, tx.Commit()
}

// DeleteChampionship removes a championship. Its races stay.
func (s *Store) DeleteChampionship(ctx context.Context, instanceID string, id int64) error {
	return s.one(ctx, `DELETE FROM championships WHERE instance_id = ? AND id = ?`, instanceID, id)
}

// SavedWeekend is a race weekend kept for later.
type SavedWeekend struct {
	ID         int64
	InstanceID string
	Name       string
	// Preset: only the length, the weather and the rules.
	Preset    bool
	Plan      racing.Weekend
	UpdatedAt time.Time
}

// SavedWeekends lists what was saved for a server.
func (s *Store) SavedWeekends(ctx context.Context, instanceID string) ([]SavedWeekend, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, preset, plan, updated_at FROM race_weekends WHERE instance_id = ? ORDER BY name COLLATE NOCASE, id`, instanceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SavedWeekend{}
	for rows.Next() {
		w := SavedWeekend{InstanceID: instanceID}
		var plan string
		var at int64
		if err := rows.Scan(&w.ID, &w.Name, &w.Preset, &plan, &at); err != nil {
			return nil, err
		}
		w.UpdatedAt = time.Unix(at, 0)
		if err := json.Unmarshal([]byte(plan), &w.Plan); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// SaveWeekend adds a weekend, or replaces the one with the same name.
func (s *Store) SaveWeekend(ctx context.Context, w SavedWeekend) error {
	plan, err := json.Marshal(w.Plan)
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE race_weekends SET plan = ?, updated_at = ? WHERE instance_id = ? AND name = ? AND preset = ?`, string(plan), w.UpdatedAt.Unix(), w.InstanceID, w.Name, w.Preset)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO race_weekends (instance_id, name, preset, plan, updated_at) VALUES (?, ?, ?, ?, ?)`, w.InstanceID, w.Name, w.Preset, string(plan), w.UpdatedAt.Unix())
	return err
}

// DeleteWeekend removes a saved weekend.
func (s *Store) DeleteWeekend(ctx context.Context, instanceID string, id int64) error {
	return s.one(ctx, `DELETE FROM race_weekends WHERE instance_id = ? AND id = ?`, instanceID, id)
}
