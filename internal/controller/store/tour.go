// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// newTour is what a new account starts with.
const newTour = `{"open":true}`

// Tour is how far someone is in the first-run tour. Only what cannot be
// looked up again is kept.
type Tour struct {
	Open bool `json:"open"`
	// Server is the server the tour is about; empty for the first one.
	Server  string   `json:"server,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
	// Joined is the server somebody was seen playing on.
	Joined string `json:"joined,omitempty"`
	// Connected is the server whose last connection check went well, and
	// Proven says that a website reached it from the internet.
	Connected string `json:"connected,omitempty"`
	Proven    bool   `json:"proven,omitempty"`
}

// Tour returns someone's tour.
func (s *Store) Tour(ctx context.Context, userID int64) (Tour, error) {
	return readTour(s.DB.QueryRowContext(ctx, `SELECT tour FROM users WHERE id = ?`, userID))
}

// UpdateTour changes someone's tour and returns the new state.
func (s *Store) UpdateTour(ctx context.Context, userID int64, change func(*Tour)) (Tour, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Tour{}, err
	}
	defer func() { _ = tx.Rollback() }()
	t, err := readTour(tx.QueryRowContext(ctx, `SELECT tour FROM users WHERE id = ?`, userID))
	if err != nil {
		return t, err
	}
	change(&t)
	b, err := json.Marshal(t)
	if err != nil {
		return t, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET tour = ? WHERE id = ?`, string(b), userID); err != nil {
		return t, err
	}
	return t, tx.Commit()
}

func readTour(row *sql.Row) (Tour, error) {
	var t Tour
	var raw string
	err := row.Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil || raw == "" {
		return t, err
	}
	return t, json.Unmarshal([]byte(raw), &t)
}
