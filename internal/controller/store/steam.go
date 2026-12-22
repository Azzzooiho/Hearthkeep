// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// SteamAccount is a Steam login saved in the panel.
type SteamAccount struct {
	ID       int64
	Username string
	// Sealed is the password sealed with the panel's secret box.
	Sealed     []byte
	CreatedAt  time.Time
	CreatedBy  string
	LastUsedAt *time.Time
}

// ErrSteamAccountExists is returned for a username saved twice.
var ErrSteamAccountExists = say.New("this Steam account is already saved")

// SteamAAD is the additional data a Steam password is sealed with.
func SteamAAD(id int64) []byte { return []byte("steam-account:" + strconv.FormatInt(id, 10)) }

// CreateSteamAccount saves an account; seal turns its new ID into the
// sealed password, so the ciphertext is bound to the row.
func (s *Store) CreateSteamAccount(ctx context.Context, username, by string, seal func(id int64) ([]byte, error)) (SteamAccount, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return SteamAccount{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO steam_accounts (username, password_sealed, created_at, created_by) VALUES (?, x'', ?, ?)`,
		username, now.Unix(), by)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return SteamAccount{}, ErrSteamAccountExists
		}
		return SteamAccount{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return SteamAccount{}, err
	}
	sealed, err := seal(id)
	if err != nil {
		return SteamAccount{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE steam_accounts SET password_sealed = ? WHERE id = ?`, sealed, id); err != nil {
		return SteamAccount{}, err
	}
	if err := tx.Commit(); err != nil {
		return SteamAccount{}, err
	}
	return SteamAccount{ID: id, Username: username, Sealed: sealed, CreatedAt: time.Unix(now.Unix(), 0), CreatedBy: by}, nil
}

// SetSteamPassword replaces an account's sealed password.
func (s *Store) SetSteamPassword(ctx context.Context, id int64, sealed []byte) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE steam_accounts SET password_sealed = ? WHERE id = ?`, sealed, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SteamAccounts lists the saved accounts by username.
func (s *Store) SteamAccounts(ctx context.Context) ([]SteamAccount, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, username, password_sealed, created_at, created_by, last_used_at FROM steam_accounts ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []SteamAccount{}
	for rows.Next() {
		a, err := scanSteam(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SteamAccount returns one account.
func (s *Store) SteamAccount(ctx context.Context, id int64) (SteamAccount, error) {
	row := s.DB.QueryRowContext(ctx,
		`SELECT id, username, password_sealed, created_at, created_by, last_used_at FROM steam_accounts WHERE id = ?`, id)
	a, err := scanSteam(row)
	if errors.Is(err, sql.ErrNoRows) {
		return SteamAccount{}, ErrNotFound
	}
	return a, err
}

// TouchSteamAccount records that an account was used.
func (s *Store) TouchSteamAccount(ctx context.Context, id int64, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE steam_accounts SET last_used_at = ? WHERE id = ?`, at.Unix(), id)
	return err
}

// DeleteSteamAccount removes an account.
func (s *Store) DeleteSteamAccount(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM steam_accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type scanner interface{ Scan(dest ...any) error }

func scanSteam(r scanner) (SteamAccount, error) {
	var (
		a       SteamAccount
		created int64
		used    sql.NullInt64
	)
	if err := r.Scan(&a.ID, &a.Username, &a.Sealed, &created, &a.CreatedBy, &used); err != nil {
		return SteamAccount{}, err
	}
	a.CreatedAt = time.Unix(created, 0)
	if used.Valid {
		t := time.Unix(used.Int64, 0)
		a.LastUsedAt = &t
	}
	return a, nil
}
