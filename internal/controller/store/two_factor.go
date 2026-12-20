// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
)

func totpAAD(userID int64, what string) []byte {
	return []byte("user:" + strconv.FormatInt(userID, 10) + ":" + what)
}

// SetPendingTOTP keeps a new secret until the user confirms it with a code.
func (s *Store) SetPendingTOTP(ctx context.Context, box Sealer, userID int64, secret []byte) error {
	sealed, err := box.Seal(secret, totpAAD(userID, "totp-pending"))
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE users SET totp_pending_enc = ?, updated_at = ? WHERE id = ?`, sealed, s.now(), userID)
	return err
}

// PendingTOTP returns the secret being set up, or ErrNotFound.
func (s *Store) PendingTOTP(ctx context.Context, box Sealer, userID int64) ([]byte, error) {
	var sealed []byte
	err := s.DB.QueryRowContext(ctx, `SELECT totp_pending_enc FROM users WHERE id = ?`, userID).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && sealed == nil) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return box.Open(sealed, totpAAD(userID, "totp-pending"))
}

// EnableTOTP turns two-step login on with secret, which the user has just
// confirmed with a code from step, and replaces the recovery codes.
func (s *Store) EnableTOTP(ctx context.Context, box Sealer, userID int64, secret []byte, step int64, codeHashes [][]byte) error {
	sealed, err := box.Seal(secret, totpAAD(userID, "totp"))
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET totp_secret_enc = ?, totp_pending_enc = NULL, totp_last_step = ?, updated_at = ? WHERE id = ?`,
		sealed, step, s.now(), userID); err != nil {
		return err
	}
	if err := replaceRecoveryCodes(ctx, tx, userID, codeHashes); err != nil {
		return err
	}
	return tx.Commit()
}

// DisableTOTP turns two-step login off and deletes the recovery codes.
func (s *Store) DisableTOTP(ctx context.Context, userID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET totp_secret_enc = NULL, totp_pending_enc = NULL, totp_last_step = 0, updated_at = ? WHERE id = ?`,
		s.now(), userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// TOTPSecret returns a user's confirmed secret and the last step used, or
// ErrNotFound when two-step login is off.
func (s *Store) TOTPSecret(ctx context.Context, box Sealer, userID int64) ([]byte, int64, error) {
	var sealed []byte
	var last int64
	err := s.DB.QueryRowContext(ctx, `SELECT totp_secret_enc, totp_last_step FROM users WHERE id = ?`, userID).Scan(&sealed, &last)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && sealed == nil) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	secret, err := box.Open(sealed, totpAAD(userID, "totp"))
	return secret, last, err
}

// UseTOTPStep records that the code for step was used. It reports false
// when that step (or a later one) was already used, so two requests racing
// with the same code cannot both pass.
func (s *Store) UseTOTPStep(ctx context.Context, userID, step int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, userID, step)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// UseRecoveryCode deletes the code if the user has it, and reports whether
// they did.
func (s *Store) UseRecoveryCode(ctx context.Context, userID int64, hash []byte) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ? AND code_hash = ?`, userID, hash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// RecoveryCodesLeft counts a user's unused recovery codes.
func (s *Store) RecoveryCodesLeft(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM recovery_codes WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

// ReplaceRecoveryCodes swaps a user's recovery codes for new ones.
func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID int64, hashes [][]byte) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := replaceRecoveryCodes(ctx, tx, userID, hashes); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceRecoveryCodes(ctx context.Context, tx *sql.Tx, userID int64, hashes [][]byte) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`, userID, h); err != nil {
			return err
		}
	}
	return nil
}
