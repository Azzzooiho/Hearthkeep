// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Whether a memory is shown.
const (
	MemoryShown  = 0
	MemoryHidden = 1 // only to those who can change it
	MemoryGone   = 2 // kept so that the panel does not tell it again
)

// Memory is a shared moment on a server.
type Memory struct {
	ID         int64
	InstanceID string
	Season     int
	Kind       string
	// Key names a moment the panel found; empty for people's own.
	Key   string
	Title string
	Body  string
	// Data says who and what, for the moments the panel found.
	Data      map[string]any
	At        time.Time
	UserID    int64 // 0: the panel, or a deleted account
	Author    string
	Photo     string // file name
	PhotoSize int64
	State     int
}

const memoryCols = `id, instance_id, season, kind, COALESCE(key, ''), title, body, data, at, COALESCE(user_id, 0), author, photo, photo_size, hidden`

func scanMemory(row interface{ Scan(...any) error }) (Memory, error) {
	var m Memory
	var data string
	var at int64
	err := row.Scan(&m.ID, &m.InstanceID, &m.Season, &m.Kind, &m.Key, &m.Title, &m.Body, &data, &at, &m.UserID, &m.Author, &m.Photo, &m.PhotoSize, &m.State)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	m.At = time.Unix(at, 0)
	return m, json.Unmarshal([]byte(data), &m.Data)
}

// Memory returns one memory that is not gone.
func (s *Store) Memory(ctx context.Context, instanceID string, id int64) (Memory, error) {
	return scanMemory(s.DB.QueryRowContext(ctx, `SELECT `+memoryCols+` FROM memories WHERE instance_id = ? AND id = ? AND hidden < 2`, instanceID, id))
}

// MemoryFilter picks memories.
type MemoryFilter struct {
	Instances []string
	Season    int // 0: all
	From, To  time.Time
	// Before continues a list after this memory.
	BeforeAt time.Time
	BeforeID int64
	Limit    int
}

// Memories lists memories, the newest first.
func (s *Store) Memories(ctx context.Context, f MemoryFilter) ([]Memory, error) {
	if len(f.Instances) == 0 {
		return nil, nil
	}
	q := `SELECT ` + memoryCols + ` FROM memories WHERE hidden < 2 AND instance_id IN (?` + strings.Repeat(`, ?`, len(f.Instances)-1) + `)` //nolint:gosec // only constants and question marks
	args := make([]any, 0, len(f.Instances)+8)
	for _, id := range f.Instances {
		args = append(args, id)
	}
	if f.Season > 0 {
		q += ` AND season = ?`
		args = append(args, f.Season)
	}
	if !f.From.IsZero() {
		q += ` AND at >= ?`
		args = append(args, f.From.Unix())
	}
	if !f.To.IsZero() {
		q += ` AND at < ?`
		args = append(args, f.To.Unix())
	}
	if f.BeforeID > 0 {
		q += ` AND (at < ? OR at = ? AND id < ?)`
		args = append(args, f.BeforeAt.Unix(), f.BeforeAt.Unix(), f.BeforeID)
	}
	q += ` ORDER BY at DESC, id DESC LIMIT ?`
	rows, err := s.DB.QueryContext(ctx, q, append(args, f.Limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Memory
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// TellMemory adds a moment the panel found, or brings what it knows about
// it up to date. What people changed stays.
func (s *Store) TellMemory(ctx context.Context, m Memory) error {
	data, err := json.Marshal(m.Data)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO memories (instance_id, season, kind, key, data, at, hidden) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (instance_id, key) DO UPDATE SET data = excluded.data, at = excluded.at WHERE data <> excluded.data AND hidden < 2`,
		m.InstanceID, m.Season, m.Kind, m.Key, string(data), m.At.Unix(), m.State)
	return err
}

// ForgetMemory removes a moment that turned out not to have happened, such
// as the win of a deleted race. A photo someone added keeps it.
func (s *Store) ForgetMemory(ctx context.Context, instanceID, key string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM memories WHERE instance_id = ? AND key = ? AND photo = '' AND hidden < 2`, instanceID, key)
	return err
}

// MemoryKeys returns the keys of a kind that a server has.
func (s *Store) MemoryKeys(ctx context.Context, instanceID, kind string) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key FROM memories WHERE instance_id = ? AND kind = ? AND key IS NOT NULL`, instanceID, kind)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// AddMemory saves someone's own memory.
func (s *Store) AddMemory(ctx context.Context, m Memory) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `INSERT INTO memories (instance_id, season, kind, title, body, at, user_id, author)
		VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, 0), ?) RETURNING id`, m.InstanceID, m.Season, m.Kind, m.Title, m.Body, m.At.Unix(), m.UserID, m.Author).Scan(&id)
	return id, err
}

// EditMemory saves a memory's texts, time and whether it is shown.
func (s *Store) EditMemory(ctx context.Context, m Memory) error {
	return s.one(ctx, `UPDATE memories SET title = ?, body = ?, at = ?, hidden = ? WHERE instance_id = ? AND id = ? AND hidden < 2`,
		m.Title, m.Body, m.At.Unix(), m.State, m.InstanceID, m.ID)
}

// SetMemoryPhoto notes a memory's photo; an empty name takes it away.
func (s *Store) SetMemoryPhoto(ctx context.Context, instanceID string, id int64, file string, size int64) error {
	return s.one(ctx, `UPDATE memories SET photo = ?, photo_size = ? WHERE instance_id = ? AND id = ? AND hidden < 2`, file, size, instanceID, id)
}

// DeleteMemory removes a memory for good.
func (s *Store) DeleteMemory(ctx context.Context, instanceID string, id int64) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM memories WHERE instance_id = ? AND id = ? AND key IS NULL`, instanceID, id); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE memories SET hidden = 2, title = '', body = '', data = '{}', photo = '', photo_size = 0 WHERE instance_id = ? AND id = ?`, instanceID, id)
	return err
}

// Photos returns every memory's photo and the space they take.
func (s *Store) Photos(ctx context.Context) (files map[string]bool, total int64, err error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT photo, photo_size FROM memories WHERE photo <> ''`)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	files = map[string]bool{}
	for rows.Next() {
		var f string
		var n int64
		if err := rows.Scan(&f, &n); err != nil {
			return nil, 0, err
		}
		files[f] = true
		total += n
	}
	return files, total, rows.Err()
}

// MemoriesStarted reports whether a server's past was looked at before,
// and notes that it was now.
func (s *Store) MemoriesStarted(ctx context.Context, instanceID string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO memory_starts (instance_id) VALUES (?) ON CONFLICT DO NOTHING`, instanceID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 0, err
}

// CountOwnMemories counts the memories people added to a server.
func (s *Store) CountOwnMemories(ctx context.Context, instanceID string) (n int, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM memories WHERE instance_id = ? AND key IS NULL`, instanceID).Scan(&n)
	return n, err
}

// RecapYears returns the years that there is something to tell about, the
// newest first.
func (s *Store) RecapYears(ctx context.Context, instances []string) ([]int, error) {
	if len(instances) == 0 {
		return nil, nil
	}
	in := `(?` + strings.Repeat(`, ?`, len(instances)-1) + `)`
	args := make([]any, 0, 2*len(instances))
	for range 2 {
		for _, id := range instances {
			args = append(args, id)
		}
	}
	q := `SELECT year FROM year_starts WHERE instance_id IN ` + in + ` UNION SELECT CAST(strftime('%Y', at, 'unixepoch', 'localtime') AS INTEGER) FROM memories WHERE hidden < 2 AND instance_id IN ` + in + ` ORDER BY 1 DESC` //nolint:gosec // only constants and question marks
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []int
	for rows.Next() {
		var y int
		if err := rows.Scan(&y); err != nil {
			return nil, err
		}
		out = append(out, y)
	}
	return out, rows.Err()
}
