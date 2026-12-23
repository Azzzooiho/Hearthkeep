// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// JoinPage is a server's "How to join" page.
type JoinPage struct {
	InstanceID string
	Place      string // home, internet or tailscale
	Token      string // empty while the link is off
	// ExpiresAt is when the link stops working, or nil for never.
	ExpiresAt *time.Time
	// ShowAddress shows everyone with the link how to connect, not only
	// those the owner said yes to.
	ShowAddress bool
}

const joinPageColumns = `instance_id, place, COALESCE(token, ''), expires_at, show_address`

func scanJoinPage(row *sql.Row) (JoinPage, error) {
	var p JoinPage
	var exp sql.NullInt64
	err := row.Scan(&p.InstanceID, &p.Place, &p.Token, &exp, &p.ShowAddress)
	if exp.Valid {
		t := time.Unix(exp.Int64, 0)
		p.ExpiresAt = &t
	}
	return p, err
}

// JoinPage returns a server's page settings.
func (s *Store) JoinPage(ctx context.Context, instanceID string) (JoinPage, error) {
	p, err := scanJoinPage(s.DB.QueryRowContext(ctx, `SELECT `+joinPageColumns+` FROM join_pages WHERE instance_id = ?`, instanceID))
	if errors.Is(err, sql.ErrNoRows) {
		return JoinPage{InstanceID: instanceID, Place: "internet"}, nil
	}
	return p, err
}

// SetJoinPage saves a server's page settings.
func (s *Store) SetJoinPage(ctx context.Context, p JoinPage) error {
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO join_pages (instance_id, place, token, expires_at, show_address) VALUES (?, ?, NULLIF(?, ''), ?, ?)
		 ON CONFLICT (instance_id) DO UPDATE SET place = excluded.place, token = excluded.token,
		   expires_at = excluded.expires_at, show_address = excluded.show_address`,
		p.InstanceID, p.Place, p.Token, unixOrNil(p.ExpiresAt), p.ShowAddress)
	return err
}

func unixOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

// JoinPageByToken finds the page a link belongs to. A link that ran out is
// not found.
func (s *Store) JoinPageByToken(ctx context.Context, token string, now time.Time) (JoinPage, error) {
	p, err := scanJoinPage(s.DB.QueryRowContext(ctx,
		`SELECT `+joinPageColumns+` FROM join_pages WHERE token = ? AND (expires_at IS NULL OR expires_at > ?)`, token, now.Unix()))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// States of a request to join.
const (
	RequestWaiting  = "waiting"
	RequestApproved = "approved"
	RequestDeclined = "declined"
)

// JoinRequest is someone asking to join a server.
type JoinRequest struct {
	ID         int64
	InstanceID string
	Edition    string // java, bedrock, or empty for other games
	Name       string
	// AccountID is the Java UUID or Xbox number, when it could be found.
	AccountID string
	Message   string
	State     string
	// CodeHash is the hash of the secret in the asker's browser.
	CodeHash  string
	CreatedAt time.Time
	DecidedAt *time.Time
	DecidedBy string
}

var (
	// ErrTooManyWaiting means the server's list of requests is full.
	ErrTooManyWaiting = errors.New("too many requests are waiting")
	// ErrAlreadyWaiting means someone asked with this name before.
	ErrAlreadyWaiting = errors.New("this name is already waiting")
)

// AddJoinRequest saves a new request, unless limit are waiting already.
func (s *Store) AddJoinRequest(ctx context.Context, r JoinRequest, limit int) error {
	// One statement, so two people at the same moment cannot pass the limit.
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO join_requests (instance_id, edition, name, account_id, message, code_hash, created_at)
		 SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7
		 WHERE (SELECT COUNT(*) FROM join_requests WHERE instance_id = ?1 AND state = 'waiting') < ?8
		   AND NOT EXISTS (SELECT 1 FROM join_requests WHERE instance_id = ?1 AND state = 'waiting' AND edition = ?2 AND name = ?3 COLLATE NOCASE)`,
		r.InstanceID, r.Edition, r.Name, r.AccountID, r.Message, r.CodeHash, r.CreatedAt.Unix(), limit)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	waiting, err := s.CountWaiting(ctx, r.InstanceID)
	if err != nil {
		return err
	}
	if waiting >= limit {
		return ErrTooManyWaiting
	}
	return ErrAlreadyWaiting
}

const requestColumns = `id, instance_id, edition, name, account_id, message, state, code_hash, created_at, decided_at, decided_by`

func scanRequest(row interface{ Scan(...any) error }) (JoinRequest, error) {
	var r JoinRequest
	var created int64
	var decided sql.NullInt64
	err := row.Scan(&r.ID, &r.InstanceID, &r.Edition, &r.Name, &r.AccountID, &r.Message, &r.State, &r.CodeHash, &created, &decided, &r.DecidedBy)
	r.CreatedAt = time.Unix(created, 0)
	if decided.Valid {
		t := time.Unix(decided.Int64, 0)
		r.DecidedAt = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return r, err
}

// JoinRequests lists a server's requests: the waiting ones, oldest first,
// then the latest answered ones.
func (s *Store) JoinRequests(ctx context.Context, instanceID string) ([]JoinRequest, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+requestColumns+` FROM join_requests WHERE instance_id = ?
		 ORDER BY state <> 'waiting', CASE WHEN state = 'waiting' THEN created_at ELSE -decided_at END, id LIMIT 100`, instanceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []JoinRequest{}
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// JoinRequest returns one of a server's requests.
func (s *Store) JoinRequest(ctx context.Context, instanceID string, id int64) (JoinRequest, error) {
	return scanRequest(s.DB.QueryRowContext(ctx, `SELECT `+requestColumns+` FROM join_requests WHERE instance_id = ? AND id = ?`, instanceID, id))
}

// JoinRequestByCode finds the request made from a browser.
func (s *Store) JoinRequestByCode(ctx context.Context, instanceID, codeHash string) (JoinRequest, error) {
	return scanRequest(s.DB.QueryRowContext(ctx, `SELECT `+requestColumns+` FROM join_requests WHERE instance_id = ? AND code_hash = ?`, instanceID, codeHash))
}

// CountWaiting counts a server's requests nobody answered.
func (s *Store) CountWaiting(ctx context.Context, instanceID string) (n int, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM join_requests WHERE instance_id = ? AND state = 'waiting'`, instanceID).Scan(&n)
	return n, err
}

// AnswerJoinRequest records the answer to a waiting request. ErrNotFound
// means somebody else was faster.
func (s *Store) AnswerJoinRequest(ctx context.Context, instanceID string, id int64, state, by string, at time.Time) error {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE join_requests SET state = ?, decided_at = ?, decided_by = ? WHERE instance_id = ? AND id = ? AND state = 'waiting'`,
		state, at.Unix(), by, instanceID, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return ErrNotFound
}

// PruneJoinRequests forgets requests that were declined, or never
// answered, before t. Approved ones stay: they let a friend's browser see
// how to connect.
func (s *Store) PruneJoinRequests(ctx context.Context, t time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM join_requests WHERE (state = 'declined' AND decided_at < ?1) OR (state = 'waiting' AND created_at < ?1)`, t.Unix())
	return err
}
