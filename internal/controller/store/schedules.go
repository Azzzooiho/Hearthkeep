// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Schedule actions.
const (
	ActionRestart     = "restart"
	ActionStop        = "stop"
	ActionStart       = "start"
	ActionBackup      = "backup"
	ActionCommand     = "command"
	ActionUpdate      = "update"
	ActionUpdateCheck = "update-check"
)

// Results of a scheduled run.
const (
	RunRunning = "running"
	RunOK      = "ok"
	RunSkipped = "skipped"
	RunFailed  = "failed"
)

// Schedule is a recurring task on an instance.
type Schedule struct {
	ID            int64
	InstanceID    string
	Name          string
	Cron          string
	Action        string
	Command       string
	WarnMinutes   int
	OnlyWhenEmpty bool
	Enabled       bool
	LastRunAt     *time.Time
	LastResult    string
	LastMessage   string
	CreatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

const scheduleCols = `id, instance_id, name, cron, action, command, warn_minutes, only_when_empty, enabled,
	last_run_at, last_result, last_message, created_by, created_at, updated_at`

func scanSchedule(row interface{ Scan(...any) error }) (Schedule, error) {
	var (
		s                Schedule
		empty, enabled   int
		lastRun          sql.NullInt64
		created, updated int64
	)
	err := row.Scan(&s.ID, &s.InstanceID, &s.Name, &s.Cron, &s.Action, &s.Command, &s.WarnMinutes, &empty, &enabled,
		&lastRun, &s.LastResult, &s.LastMessage, &s.CreatedBy, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNotFound
	}
	s.OnlyWhenEmpty, s.Enabled = empty == 1, enabled == 1
	s.LastRunAt = unixPtr(lastRun)
	s.CreatedAt, s.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	return s, err
}

func (s *Store) querySchedules(ctx context.Context, where string, args ...any) ([]Schedule, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+scheduleCols+` FROM schedules `+where+` ORDER BY id`, args...) //nolint:gosec // where is a constant
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Schedule{}
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// Schedules lists an instance's schedules.
func (s *Store) Schedules(ctx context.Context, instanceID string) ([]Schedule, error) {
	return s.querySchedules(ctx, `WHERE instance_id = ?`, instanceID)
}

// EnabledSchedules lists every enabled schedule.
func (s *Store) EnabledSchedules(ctx context.Context) ([]Schedule, error) {
	return s.querySchedules(ctx, `WHERE enabled = 1`)
}

// Schedule returns one schedule of an instance.
func (s *Store) Schedule(ctx context.Context, instanceID string, id int64) (Schedule, error) {
	return scanSchedule(s.DB.QueryRowContext(ctx, `SELECT `+scheduleCols+` FROM schedules WHERE instance_id = ? AND id = ?`, instanceID, id))
}

// CreateSchedule stores a new schedule.
func (s *Store) CreateSchedule(ctx context.Context, sc Schedule) (Schedule, error) {
	now := s.now()
	return scanSchedule(s.DB.QueryRowContext(ctx, `INSERT INTO schedules
		(instance_id, name, cron, action, command, warn_minutes, only_when_empty, enabled, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING `+scheduleCols,
		sc.InstanceID, sc.Name, sc.Cron, sc.Action, sc.Command, sc.WarnMinutes, b2i(sc.OnlyWhenEmpty), b2i(sc.Enabled),
		sc.CreatedBy, now, now))
}

// UpdateSchedule changes a schedule's definition.
func (s *Store) UpdateSchedule(ctx context.Context, sc Schedule) (Schedule, error) {
	return scanSchedule(s.DB.QueryRowContext(ctx, `UPDATE schedules SET name = ?, cron = ?, action = ?, command = ?,
		warn_minutes = ?, only_when_empty = ?, enabled = ?, updated_at = ? WHERE instance_id = ? AND id = ? RETURNING `+scheduleCols,
		sc.Name, sc.Cron, sc.Action, sc.Command, sc.WarnMinutes, b2i(sc.OnlyWhenEmpty), b2i(sc.Enabled), s.now(),
		sc.InstanceID, sc.ID))
}

// DeleteSchedule removes a schedule.
func (s *Store) DeleteSchedule(ctx context.Context, instanceID string, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM schedules WHERE instance_id = ? AND id = ?`, instanceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordScheduleRun stores the outcome of a run. A missing schedule (deleted
// while it ran) is not an error.
func (s *Store) RecordScheduleRun(ctx context.Context, id int64, at time.Time, result, message string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE schedules SET last_run_at = ?, last_result = ?, last_message = ? WHERE id = ?`,
		at.Unix(), result, message, id)
	return err
}

// ResetRunningSchedules marks runs cut off by a panel restart as failed.
func (s *Store) ResetRunningSchedules(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE schedules SET last_result = ?, last_message = ? WHERE last_result = ?`,
		RunFailed, "The panel stopped while this task was running.", RunRunning)
	return err
}
