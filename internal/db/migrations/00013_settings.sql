-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Earlier versions of each server's text files, so a change can be seen and
-- undone. The content is encrypted: config files hold passwords.
CREATE TABLE file_versions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    path        TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    created_by  TEXT NOT NULL DEFAULT '',
    source      TEXT NOT NULL,
    sha256      TEXT NOT NULL,
    content_enc BLOB NOT NULL
);
CREATE INDEX file_versions_path ON file_versions (instance_id, path, id);

-- Settings saved under a name, to start new servers with.
CREATE TABLE presets (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    template_id TEXT NOT NULL,
    name        TEXT NOT NULL COLLATE NOCASE,
    settings    TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    created_by  TEXT NOT NULL DEFAULT '',
    UNIQUE (template_id, name)
);

-- +goose Down
DROP TABLE presets;
DROP TABLE file_versions;
