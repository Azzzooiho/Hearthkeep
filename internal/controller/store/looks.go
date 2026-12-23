// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Look is how a server looks. Empty values mean the game's own look.
type Look struct {
	InstanceID string
	Tagline    string
	Accent     string
	Banner     string
	Icon       string
	UpdatedAt  time.Time
}

// LookImage names one of a look's pictures.
type LookImage string

// The pictures of a look.
const (
	BannerImage LookImage = "banner"
	IconImage   LookImage = "icon"
)

// LookOf returns a server's look; one that was never changed is empty.
func (s *Store) LookOf(ctx context.Context, id string) (Look, error) {
	l := Look{InstanceID: id}
	var at int64
	err := s.DB.QueryRowContext(ctx, `SELECT tagline, accent, banner, icon, updated_at FROM instance_looks WHERE instance_id = ?`, id).
		Scan(&l.Tagline, &l.Accent, &l.Banner, &l.Icon, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	l.UpdatedAt = time.UnixMilli(at)
	return l, err
}

// LookImage returns a picture, or ErrNotFound.
func (s *Store) LookImage(ctx context.Context, id string, which LookImage) ([]byte, error) {
	q := `SELECT banner_image FROM instance_looks WHERE instance_id = ? AND banner_image IS NOT NULL`
	if which == IconImage {
		q = `SELECT icon_image FROM instance_looks WHERE instance_id = ? AND icon_image IS NOT NULL`
	}
	var b []byte
	err := s.DB.QueryRowContext(ctx, q, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// PutLook saves a look. A nil picture leaves the saved one as it is.
func (s *Store) PutLook(ctx context.Context, l Look, banner, icon []byte) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO instance_looks (instance_id, tagline, accent, banner, icon, banner_image, icon_image, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (instance_id) DO UPDATE SET tagline = excluded.tagline, accent = excluded.accent, banner = excluded.banner, icon = excluded.icon,
			banner_image = coalesce(excluded.banner_image, banner_image), icon_image = coalesce(excluded.icon_image, icon_image),
			updated_at = excluded.updated_at`,
		l.InstanceID, l.Tagline, l.Accent, l.Banner, l.Icon, banner, icon, time.Now().UnixMilli())
	return err
}

// CopyLook gives a server the look of another.
func (s *Store) CopyLook(ctx context.Context, from, to string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO instance_looks (instance_id, tagline, accent, banner, icon, banner_image, icon_image, updated_at)
		SELECT ?, tagline, accent, banner, icon, banner_image, icon_image, updated_at FROM instance_looks WHERE instance_id = ?`, to, from)
	return err
}
