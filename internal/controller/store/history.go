// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Where a version of a file came from.
const (
	// VersionBefore is the file as it was before its first known change.
	VersionBefore = "before"
	// VersionForm and VersionEditor are changes made in the panel.
	VersionForm   = "form"
	VersionEditor = "editor"
	// VersionUndo went back to an earlier version.
	VersionUndo = "undo"
	// VersionPanel was written by the panel itself (ports, passwords).
	VersionPanel = "panel"
	// VersionOutside was changed by the game, over SFTP or by hand.
	VersionOutside = "outside"
)

// FileVersion is one version of a server's text file.
type FileVersion struct {
	ID         int64
	InstanceID string
	Path       string
	CreatedAt  time.Time
	CreatedBy  string
	Source     string
	SHA256     string
	// ContentEnc is encrypted; lists leave it out.
	ContentEnc []byte
}

// AddFileVersion stores a version and drops the oldest ones of the same
// file beyond keep.
func (s *Store) AddFileVersion(ctx context.Context, v FileVersion, keep int) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO file_versions (instance_id, path, created_at, created_by, source, sha256, content_enc) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		v.InstanceID, v.Path, v.CreatedAt.Unix(), v.CreatedBy, v.Source, v.SHA256, v.ContentEnc)
	if err != nil {
		return ignoreDeleted(err)
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM file_versions WHERE instance_id = ? AND path = ? AND id NOT IN (
		SELECT id FROM file_versions WHERE instance_id = ? AND path = ? ORDER BY id DESC LIMIT ?)`,
		v.InstanceID, v.Path, v.InstanceID, v.Path, keep)
	return err
}

const versionCols = `id, instance_id, path, created_at, created_by, source, sha256`

func scanVersion(row interface{ Scan(...any) error }, more ...any) (FileVersion, error) {
	var (
		v  FileVersion
		at int64
	)
	err := row.Scan(append([]any{&v.ID, &v.InstanceID, &v.Path, &at, &v.CreatedBy, &v.Source, &v.SHA256}, more...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	v.CreatedAt = time.Unix(at, 0)
	return v, err
}

// FileVersions lists a server's versions, newest first, without content. An
// empty path lists every file.
func (s *Store) FileVersions(ctx context.Context, id, path string, limit int) ([]FileVersion, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+versionCols+` FROM file_versions
		WHERE instance_id = ? AND (? = '' OR path = ?) ORDER BY id DESC LIMIT ?`, id, path, path, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []FileVersion
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// FileVersion returns one version of a server's file with its content.
func (s *Store) FileVersion(ctx context.Context, id string, version int64) (FileVersion, error) {
	var enc []byte
	v, err := scanVersion(s.DB.QueryRowContext(ctx, `SELECT `+versionCols+`, content_enc FROM file_versions WHERE instance_id = ? AND id = ?`, id, version), &enc)
	v.ContentEnc = enc
	return v, err
}

// FileVersionBefore returns the newest version of a file older than the
// given one, or the newest of all when before is 0.
func (s *Store) FileVersionBefore(ctx context.Context, id, path string, before int64) (FileVersion, error) {
	var enc []byte
	v, err := scanVersion(s.DB.QueryRowContext(ctx, `SELECT `+versionCols+`, content_enc FROM file_versions
		WHERE instance_id = ? AND path = ? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT 1`, id, path, before, before), &enc)
	v.ContentEnc = enc
	return v, err
}

// Preset is a set of settings saved under a name.
type Preset struct {
	ID         int64
	TemplateID string
	Name       string
	Settings   map[string]any
	CreatedAt  time.Time
	CreatedBy  string
}

// SavePreset stores a preset. With replace, one of the same name for the
// same game is overwritten; otherwise that is ErrConflict.
func (s *Store) SavePreset(ctx context.Context, p Preset, replace bool) (Preset, error) {
	b, err := json.Marshal(p.Settings)
	if err != nil {
		return p, err
	}
	err = s.DB.QueryRowContext(ctx, `INSERT INTO presets (template_id, name, settings, created_at, created_by) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (template_id, name) DO UPDATE SET settings = excluded.settings, created_at = excluded.created_at, created_by = excluded.created_by
		WHERE ? RETURNING id`, p.TemplateID, p.Name, string(b), p.CreatedAt.Unix(), p.CreatedBy, replace).Scan(&p.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrConflict
	}
	return p, err
}

// Presets lists presets by game and name.
func (s *Store) Presets(ctx context.Context) ([]Preset, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, template_id, name, settings, created_at, created_by FROM presets ORDER BY template_id, name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Preset
	for rows.Next() {
		var (
			p   Preset
			raw string
			at  int64
		)
		if err := rows.Scan(&p.ID, &p.TemplateID, &p.Name, &raw, &at, &p.CreatedBy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &p.Settings); err != nil {
			return nil, err
		}
		p.CreatedAt = time.Unix(at, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePreset removes a preset.
func (s *Store) DeletePreset(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM presets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}
