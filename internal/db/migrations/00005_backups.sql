-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Backups of an instance's data folder. The archive lives on the node
-- (<backups>/<instance_id>/<id>.tar.zst); this table is the index.
CREATE TABLE backups (
    id          TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('manual', 'scheduled', 'pre-update', 'pre-restore')),
    status      TEXT NOT NULL CHECK (status IN ('running', 'ok', 'failed')),
    note        TEXT NOT NULL DEFAULT '',
    files       INTEGER NOT NULL DEFAULT 0,
    bytes       INTEGER NOT NULL DEFAULT 0,
    size        INTEGER NOT NULL DEFAULT 0,
    sha256      TEXT NOT NULL DEFAULT '',
    pinned      INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
    error       TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    finished_at INTEGER
);
CREATE INDEX backups_instance ON backups (instance_id, created_at);

-- Retention: keep the newest keep_last backups, plus the newest backup of
-- each of the last keep_daily days. Pinned backups are always kept.
ALTER TABLE instances ADD COLUMN backup_keep_last INTEGER NOT NULL DEFAULT 7 CHECK (backup_keep_last >= 1);
ALTER TABLE instances ADD COLUMN backup_keep_daily INTEGER NOT NULL DEFAULT 7 CHECK (backup_keep_daily >= 0);

-- +goose Down
ALTER TABLE instances DROP COLUMN backup_keep_daily;
ALTER TABLE instances DROP COLUMN backup_keep_last;
DROP TABLE backups;
