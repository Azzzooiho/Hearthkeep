// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Run is the current or last run of a server.
type Run struct {
	InstanceID string
	StartedAt  time.Time
	EndedAt    *time.Time
	PeakMemory int64
	PeakCPU    float64
	// Problem explains a crash, or is nil.
	Problem *Problem
	// Image the server ran on, and its exact copy ("sha256:…"), if known.
	Image, ImageDigest string
}

// Problem is a known fault in plain words.
type Problem struct {
	Title string `json:"title"`
	Fix   string `json:"fix"`
}

// RunStarted records that a server's container started at the given time.
// Reporting the same run again (after a panel restart) keeps its numbers.
func (s *Store) RunStarted(ctx context.Context, id string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO instance_runs (instance_id, started_at) VALUES (?, ?)
		ON CONFLICT (instance_id) DO UPDATE SET started_at = excluded.started_at, ended_at = NULL,
			peak_memory = 0, peak_cpu = 0, problem = ''
		WHERE instance_runs.started_at <> excluded.started_at`, id, at.Unix())
	return ignoreDeleted(err)
}

// RunPeak raises the peaks of a server's current run.
func (s *Store) RunPeak(ctx context.Context, id string, memory int64, cpu float64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE instance_runs SET peak_memory = MAX(peak_memory, ?), peak_cpu = MAX(peak_cpu, ?) WHERE instance_id = ?`,
		memory, cpu, id)
	return err
}

// RunEnded records when the current run ended.
func (s *Store) RunEnded(ctx context.Context, id string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE instance_runs SET ended_at = ? WHERE instance_id = ? AND ended_at IS NULL`, at.Unix(), id)
	return err
}

// SetRunProblem records why the run that started at the given time failed.
func (s *Store) SetRunProblem(ctx context.Context, id string, started time.Time, p Problem) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE instance_runs SET problem = ? WHERE instance_id = ? AND started_at = ?`, string(b), id, started.Unix())
	return err
}

// RunImage records the image a server runs on.
func (s *Store) RunImage(ctx context.Context, id, image, digest string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE instance_runs SET image = ?, image_digest = ? WHERE instance_id = ?`, image, digest, id)
	return err
}

// Runs returns the current or last run of every server that ever ran.
func (s *Store) Runs(ctx context.Context) (map[string]Run, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT instance_id, started_at, ended_at, peak_memory, peak_cpu, problem, image, image_digest FROM instance_runs`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out[r.InstanceID] = r
	}
	return out, rows.Err()
}

// LastRun returns a server's current or last run, or ErrNotFound.
func (s *Store) LastRun(ctx context.Context, id string) (Run, error) {
	return scanRun(s.DB.QueryRowContext(ctx, `SELECT instance_id, started_at, ended_at, peak_memory, peak_cpu, problem, image, image_digest FROM instance_runs WHERE instance_id = ?`, id))
}

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var (
		r       Run
		started int64
		ended   sql.NullInt64
		problem string
	)
	err := row.Scan(&r.InstanceID, &started, &ended, &r.PeakMemory, &r.PeakCPU, &problem, &r.Image, &r.ImageDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.StartedAt, r.EndedAt = time.Unix(started, 0), unixPtr(ended)
	if problem != "" {
		r.Problem = &Problem{}
		if err := json.Unmarshal([]byte(problem), r.Problem); err != nil {
			return r, err
		}
	}
	return r, nil
}

// keepStarts is how many start times are kept for each server.
const keepStarts = 20

// StartTook records how long a start took. The same start counts once.
func (s *Store) StartTook(ctx context.Context, id string, started time.Time, took time.Duration) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO instance_starts (instance_id, started_at, seconds) VALUES (?, ?, ?)`,
		id, started.Unix(), int64(took.Round(time.Second)/time.Second))
	if err != nil {
		return ignoreDeleted(err)
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM instance_starts WHERE instance_id = ? AND started_at NOT IN
		(SELECT started_at FROM instance_starts WHERE instance_id = ? ORDER BY started_at DESC LIMIT ?)`, id, id, keepStarts)
	return err
}

// TypicalStart is the middle one of a server's last start times, or 0
// without any. One slow start (a new world) hardly moves it.
func (s *Store) TypicalStart(ctx context.Context, id string) (time.Duration, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT seconds FROM instance_starts WHERE instance_id = ? ORDER BY seconds`, id)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var all []int64
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
		all = append(all, n)
	}
	if err := rows.Err(); err != nil || len(all) == 0 {
		return 0, err
	}
	return time.Duration(all[len(all)/2]) * time.Second, nil
}

// ignoreDeleted drops the error of writing about a server that was deleted
// in the meantime.
func ignoreDeleted(err error) error {
	if isForeignKeyViolation(err) {
		return nil
	}
	return err
}

// SetSleep changes when an empty server stops and whether joining wakes it.
func (s *Store) SetSleep(ctx context.Context, id string, minutes int, wake bool) error {
	return s.update(ctx, id, `stop_when_empty = ?, wake_on_join = ?`, minutes, b2i(wake))
}

// SetCompressedMemory changes whether the server's memory may be compressed.
func (s *Store) SetCompressedMemory(ctx context.Context, id string, on bool) error {
	return s.update(ctx, id, `compressed_memory = ?`, b2i(on))
}

// SetAsleep records whether the panel waits for players on the server's port.
func (s *Store) SetAsleep(ctx context.Context, id string, on bool) error {
	return s.update(ctx, id, `asleep = ?`, b2i(on))
}

// SetMaintenance changes whether only administrators can start a server.
func (s *Store) SetMaintenance(ctx context.Context, id string, on bool) error {
	return s.update(ctx, id, `maintenance = ?`, b2i(on))
}

// SetHomeAccess changes whether the game may reach the home network.
func (s *Store) SetHomeAccess(ctx context.Context, id string, on bool) error {
	return s.update(ctx, id, `home_access = ?`, b2i(on))
}

// HomeAccess lists the servers that may reach the home network.
func (s *Store) HomeAccess(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM instances WHERE home_access = 1`)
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
