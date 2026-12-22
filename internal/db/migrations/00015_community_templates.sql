-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Game templates an admin reviewed and installed from a GitHub repository,
-- kept as they were reviewed.
CREATE TABLE community_templates (
    id           TEXT PRIMARY KEY,
    repo         TEXT NOT NULL,
    commit_id    TEXT NOT NULL,
    path         TEXT NOT NULL,
    content      TEXT NOT NULL,
    host_network INTEGER NOT NULL DEFAULT 0,
    installed_by TEXT NOT NULL,
    installed_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE community_templates;
