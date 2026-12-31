// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store holds the controller's database queries.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = say.New("not found")

// ErrConflict is returned when a unique constraint is violated.
var ErrConflict = errors.New("already exists")

// Store wraps the database.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
	// OnAudit is told every entry of the audit log. It must not wait.
	OnAudit func(AuditEntry)
}

// New returns a Store.
func New(db *sql.DB) *Store { return &Store{DB: db, Now: time.Now} }

func (s *Store) now() int64 { return s.Now().Unix() }

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// User is a panel account.
type User struct {
	ID           int64
	Username     string
	PasswordHash string
	IsAdmin      bool
	Disabled     bool
	// TwoFactor says two-step login is on.
	TwoFactor bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

const userCols = `id, username, password_hash, is_admin, disabled, totp_secret_enc IS NOT NULL, created_at, updated_at`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var created, updated int64
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.IsAdmin, &u.Disabled, &u.TwoFactor, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	u.CreatedAt, u.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	return u, err
}

// CountUsers returns the number of accounts.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser inserts a user.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string, isAdmin bool) (User, error) {
	now := s.now()
	row := s.DB.QueryRowContext(ctx,
		`INSERT INTO users (username, password_hash, is_admin, created_at, updated_at, tour)
		 VALUES (?, ?, ?, ?, ?, ?) RETURNING `+userCols,
		username, passwordHash, isAdmin, now, now, newTour)
	u, err := scanUser(row)
	if isUniqueViolation(err) {
		return User{}, ErrConflict
	}
	return u, err
}

// CreateFirstAdmin creates the initial admin account, but only if there
// are no users yet. The check and insert run in one transaction so two
// concurrent setup requests cannot both succeed.
func (s *Store) CreateFirstAdmin(ctx context.Context, username, passwordHash string) (User, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return User{}, err
	}
	if n > 0 {
		return User{}, ErrConflict
	}
	now := s.now()
	u, err := scanUser(tx.QueryRowContext(ctx,
		`INSERT INTO users (username, password_hash, is_admin, created_at, updated_at, tour)
		 VALUES (?, ?, 1, ?, ?, ?) RETURNING `+userCols, username, passwordHash, now, now, newTour))
	if err != nil {
		return User{}, err
	}
	return u, tx.Commit()
}

// UserByUsername looks a user up, case-insensitively.
func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, username))
}

// UserByID looks a user up by ID.
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

// SetPasswordHash replaces a user's password hash.
func (s *Store) SetPasswordHash(ctx context.Context, id int64, hash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, s.now(), id)
	return err
}

// Session is a browser session. The ID itself is never stored.
type Session struct {
	IDHash     []byte
	UserID     int64
	CSRFToken  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	IP         string
	UserAgent  string
}

// CreateSession inserts a session.
func (s *Store) CreateSession(ctx context.Context, se Session) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO sessions (id_hash, user_id, csrf_token, created_at, last_seen_at, expires_at, ip, user_agent)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		se.IDHash, se.UserID, se.CSRFToken, se.CreatedAt.Unix(), se.LastSeenAt.Unix(), se.ExpiresAt.Unix(), se.IP, se.UserAgent)
	return err
}

// SessionByHash returns a session by the hash of its ID.
func (s *Store) SessionByHash(ctx context.Context, idHash []byte) (Session, error) {
	var se Session
	var c, l, e int64
	err := s.DB.QueryRowContext(ctx,
		`SELECT id_hash, user_id, csrf_token, created_at, last_seen_at, expires_at, ip, user_agent
		 FROM sessions WHERE id_hash = ?`, idHash).
		Scan(&se.IDHash, &se.UserID, &se.CSRFToken, &c, &l, &e, &se.IP, &se.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	se.CreatedAt, se.LastSeenAt, se.ExpiresAt = time.Unix(c, 0), time.Unix(l, 0), time.Unix(e, 0)
	return se, err
}

// TouchSession records activity on a session.
func (s *Store) TouchSession(ctx context.Context, idHash []byte, at time.Time, ip string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ?, ip = ? WHERE id_hash = ?`, at.Unix(), ip, idHash)
	return err
}

// DeleteSession removes one session.
func (s *Store) DeleteSession(ctx context.Context, idHash []byte) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, idHash)
	return err
}

// DeleteUserSessions removes all sessions of a user (e.g. after a password change).
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}

// DeleteOtherSessions signs a user out everywhere but one session.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID int64, keep []byte) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id_hash != ?`, userID, keep)
	return err
}

// DeleteExpiredSessions removes sessions past their absolute expiry or idle
// for longer than idle.
func (s *Store) DeleteExpiredSessions(ctx context.Context, idle time.Duration) (int64, error) {
	now := s.Now()
	res, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ? OR last_seen_at <= ?`,
		now.Unix(), now.Add(-idle).Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// AuditEntry is one audit log record.
type AuditEntry struct {
	ID       int64
	TS       time.Time
	UserID   *int64
	Username string
	IP       string
	Action   string
	Target   string
	Details  map[string]any
}

// Audit appends an entry to the audit log.
func (s *Store) Audit(ctx context.Context, e AuditEntry) error {
	details := "{}"
	if len(e.Details) > 0 {
		b, err := json.Marshal(e.Details)
		if err != nil {
			return err
		}
		details = string(b)
	}
	ts := e.TS
	if ts.IsZero() {
		ts = s.Now()
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO audit_log (ts, user_id, username, ip, action, target, details) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ts.Unix(), e.UserID, e.Username, e.IP, e.Action, e.Target, details)
	if err == nil && s.OnAudit != nil {
		s.OnAudit(e)
	}
	return err
}

// AuditFilter narrows ListAudit. Empty fields match everything.
type AuditFilter struct {
	// Username matches exactly, case-insensitively.
	Username string
	// Action matches a whole action ("auth.login") or a group of them by
	// prefix ("auth.").
	Action string
	// Target matches exactly, e.g. "instance:abc123".
	Target string
	// BeforeID pages backwards: only entries older than this ID.
	BeforeID int64
	Limit    int
}

// ListAudit returns the newest entries first.
func (s *Store) ListAudit(ctx context.Context, limit int, beforeID int64) ([]AuditEntry, error) {
	return s.FindAudit(ctx, AuditFilter{Limit: limit, BeforeID: beforeID})
}

// FindAudit returns matching entries, newest first.
func (s *Store) FindAudit(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	limit, beforeID := f.Limit, f.BeforeID
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if beforeID <= 0 {
		beforeID = 1<<63 - 1
	}
	q := `SELECT ` + auditCols + ` FROM audit_log WHERE id < ?`
	args := []any{beforeID}
	if f.Username != "" {
		q += ` AND username = ? COLLATE NOCASE`
		args = append(args, f.Username)
	}
	if f.Action != "" {
		if strings.HasSuffix(f.Action, ".") {
			q += ` AND substr(action, 1, ?) = ?`
			args = append(args, len(f.Action), f.Action)
		} else {
			q += ` AND action = ?`
			args = append(args, f.Action)
		}
	}
	if f.Target != "" {
		q += ` AND target = ?`
		args = append(args, f.Target)
	}
	return s.queryAudit(ctx, q, args, limit)
}

// AuditScope is a set of actions on a set of targets; no targets means any.
type AuditScope struct {
	Targets []string
	Actions []string
}

// AuditIn returns entries that fall in any of the scopes, newest first.
func (s *Store) AuditIn(ctx context.Context, scopes []AuditScope, beforeID int64, limit int) ([]AuditEntry, error) {
	if beforeID <= 0 {
		beforeID = 1<<63 - 1
	}
	args := []any{beforeID}
	list := func(vs []string) string {
		for _, v := range vs {
			args = append(args, v)
		}
		return "(?" + strings.Repeat(", ?", len(vs)-1) + ")"
	}
	var parts []string
	for _, sc := range scopes {
		if len(sc.Actions) == 0 {
			continue
		}
		p := `action IN ` + list(sc.Actions)
		if len(sc.Targets) > 0 {
			p += ` AND target IN ` + list(sc.Targets)
		}
		parts = append(parts, `(`+p+`)`)
	}
	if len(parts) == 0 {
		return nil, nil
	}
	return s.queryAudit(ctx, `SELECT `+auditCols+` FROM audit_log WHERE id < ? AND (`+strings.Join(parts, ` OR `)+`)`, args, limit)
}

const auditCols = `id, ts, user_id, username, ip, action, target, details`

func (s *Store) queryAudit(ctx context.Context, q string, args []any, limit int) ([]AuditEntry, error) {
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var ts int64
		var details string
		if err := rows.Scan(&e.ID, &ts, &e.UserID, &e.Username, &e.IP, &e.Action, &e.Target, &details); err != nil {
			return nil, err
		}
		e.TS = time.Unix(ts, 0)
		_ = json.Unmarshal([]byte(details), &e.Details)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Guessing passwords can produce thousands of entries. The same visitor's
// attempts within an hour become one entry with a count, and so do everyone's
// once there are more than foldAfter in that hour.
const foldAfter = 50

// AuditFold records an event like Audit, or counts it in the entry that is
// there already. network is the visitor's home connection.
func (s *Store) AuditFold(ctx context.Context, e AuditEntry, network string) error {
	since := s.Now().Add(-time.Hour).Unix()
	var id sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(
			(SELECT max(id) FROM audit_log WHERE action = ?1 AND ts >= ?2 AND json_extract(details, '$.network') = ?3),
			(SELECT max(id) FROM audit_log WHERE action = ?1 AND ts >= ?2 GROUP BY action HAVING count(*) >= ?4))`,
		e.Action, since, network, foldAfter).Scan(&id)
	if err != nil {
		return err
	}
	if !id.Valid {
		if e.Details == nil {
			e.Details = map[string]any{}
		}
		e.Details["network"] = network
		return s.Audit(ctx, e)
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE audit_log SET details = json_set(details,
			'$.count', COALESCE(json_extract(details, '$.count'), 1) + 1,
			'$.last_username', ?1, '$.last_ip', ?2, '$.last_time', ?3) WHERE id = ?4`,
		e.Username, e.IP, s.Now().UTC().Format(time.RFC3339), id.Int64)
	return err
}

// GetSetting returns a panel setting, or ErrNotFound.
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// SetSetting stores a panel setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, s.now())
	return err
}

// DeleteSetting removes a panel setting, if it is there.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	return err
}

// PruneAudit deletes entries older than before and returns how many.
func (s *Store) PruneAudit(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM audit_log WHERE ts < ?`, before.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
