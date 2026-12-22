// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"time"
)

// CommunityTemplate is a template from a GitHub repository, as an admin
// reviewed it.
type CommunityTemplate struct {
	ID, Repo, Commit, Path, Content string
	// HostNetwork means the admin agreed to sharing the machine's network.
	HostNetwork bool
	InstalledBy string
	InstalledAt time.Time
}

// CommunityTemplates lists the installed ones by ID.
func (s *Store) CommunityTemplates(ctx context.Context) ([]CommunityTemplate, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, repo, commit_id, path, content, host_network, installed_by, installed_at FROM community_templates ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []CommunityTemplate{}
	for rows.Next() {
		var c CommunityTemplate
		var at int64
		if err := rows.Scan(&c.ID, &c.Repo, &c.Commit, &c.Path, &c.Content, &c.HostNetwork, &c.InstalledBy, &at); err != nil {
			return nil, err
		}
		c.InstalledAt = time.Unix(at, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}

// PutCommunityTemplate adds or replaces one.
func (s *Store) PutCommunityTemplate(ctx context.Context, c CommunityTemplate) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO community_templates
		(id, repo, commit_id, path, content, host_network, installed_by, installed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Repo, c.Commit, c.Path, c.Content, c.HostNetwork, c.InstalledBy, c.InstalledAt.Unix())
	return err
}

// DeleteCommunityTemplate removes one.
func (s *Store) DeleteCommunityTemplate(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM community_templates WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}
