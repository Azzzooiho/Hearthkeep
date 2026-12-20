// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Backup kinds.
const (
	BackupManual     = "manual"
	BackupScheduled  = "scheduled"
	BackupPreUpdate  = "pre-update"
	BackupPreRestore = "pre-restore"
)

// Backup states.
const (
	BackupRunning = "running"
	BackupOK      = "ok"
	BackupFailed  = "failed"
)

// Default backup retention for new instances.
const (
	DefaultKeepLast  = 7
	DefaultKeepDaily = 7
)

// Backup is the index entry for one backup archive.
type Backup struct {
	ID         string
	InstanceID string
	Kind       string
	Status     string
	Note       string
	Files      int64
	Bytes      int64
	Size       int64
	SHA256     string
	Pinned     bool
	Error      string
	CreatedBy  string
	CreatedAt  time.Time
	FinishedAt *time.Time
}

const backupCols = `id, instance_id, kind, status, note, files, bytes, size, sha256, pinned, error, created_by, created_at, finished_at`

func scanBackup(row interface{ Scan(...any) error }) (Backup, error) {
	var (
		b        Backup
		pinned   int
		created  int64
		finished sql.NullInt64
	)
	err := row.Scan(&b.ID, &b.InstanceID, &b.Kind, &b.Status, &b.Note, &b.Files, &b.Bytes, &b.Size, &b.SHA256,
		&pinned, &b.Error, &b.CreatedBy, &created, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	b.Pinned = pinned == 1
	b.CreatedAt, b.FinishedAt = time.Unix(created, 0), unixPtr(finished)
	return b, err
}

// CreateBackup stores a new backup in the running state.
func (s *Store) CreateBackup(ctx context.Context, b Backup) (Backup, error) {
	return scanBackup(s.DB.QueryRowContext(ctx, `INSERT INTO backups (id, instance_id, kind, status, note, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING `+backupCols,
		b.ID, b.InstanceID, b.Kind, BackupRunning, b.Note, b.CreatedBy, s.now()))
}

// FinishBackup records the result of a backup.
func (s *Store) FinishBackup(ctx context.Context, b Backup) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE backups SET status = ?, files = ?, bytes = ?, size = ?, sha256 = ?, error = ?,
		finished_at = ? WHERE id = ?`, b.Status, b.Files, b.Bytes, b.Size, b.SHA256, b.Error, s.now(), b.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Backup returns one backup of an instance.
func (s *Store) Backup(ctx context.Context, instanceID, id string) (Backup, error) {
	return scanBackup(s.DB.QueryRowContext(ctx, `SELECT `+backupCols+` FROM backups WHERE instance_id = ? AND id = ?`, instanceID, id))
}

// Backups lists an instance's backups, newest first.
func (s *Store) Backups(ctx context.Context, instanceID string) ([]Backup, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+backupCols+` FROM backups WHERE instance_id = ?
		ORDER BY created_at DESC, rowid DESC`, instanceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Backup{}
	for rows.Next() {
		b, err := scanBackup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// SetBackupPinned pins or unpins a backup. Pinned backups are never removed
// by retention.
func (s *Store) SetBackupPinned(ctx context.Context, instanceID, id string, pinned bool) (Backup, error) {
	return scanBackup(s.DB.QueryRowContext(ctx, `UPDATE backups SET pinned = ? WHERE instance_id = ? AND id = ? RETURNING `+backupCols,
		b2i(pinned), instanceID, id))
}

// DeleteBackup removes a backup's index entry.
func (s *Store) DeleteBackup(ctx context.Context, instanceID, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM backups WHERE instance_id = ? AND id = ?`, instanceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FailInterruptedBackups marks backups that were running when the panel
// stopped as failed and returns them, so their partial files can be removed.
func (s *Store) FailInterruptedBackups(ctx context.Context) ([]Backup, error) {
	rows, err := s.DB.QueryContext(ctx, `UPDATE backups SET status = ?, error = ?, finished_at = ? WHERE status = ? RETURNING `+backupCols,
		BackupFailed, "The panel stopped while this backup was running.", s.now(), BackupRunning)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Backup
	for rows.Next() {
		b, err := scanBackup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ExpiredBackups applies a retention policy to a list of backups (newest
// first, as Backups returns them) and returns the ones to delete.
//
// It keeps the newest keepLast successful backups and the newest successful
// backup of each of the keepDaily most recent days that have one, counting
// days in loc. Pinned and running backups are always kept. Failed backups
// are kept only while they are newer than the newest successful one, so a
// failure stays visible until a backup works again.
func ExpiredBackups(list []Backup, keepLast, keepDaily int, loc *time.Location) []Backup {
	keep := map[string]bool{}
	var newestOK *time.Time
	last, days := 0, map[string]bool{}
	for i := range list {
		b := &list[i]
		if b.Status != BackupOK {
			continue
		}
		if newestOK == nil {
			newestOK = &b.CreatedAt
		}
		if last < keepLast {
			keep[b.ID] = true
			last++
		}
		day := b.CreatedAt.In(loc).Format(time.DateOnly)
		if !days[day] && len(days) < keepDaily {
			days[day] = true
			keep[b.ID] = true
		}
	}
	var out []Backup
	for _, b := range list {
		switch {
		case b.Pinned, b.Status == BackupRunning, keep[b.ID]:
		case b.Status == BackupFailed && (newestOK == nil || b.CreatedAt.After(*newestOK)):
		default:
			out = append(out, b)
		}
	}
	return out
}
