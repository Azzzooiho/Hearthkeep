-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Scheduled tasks for an instance. cron is a standard five-field
-- expression in the panel's local time zone.
CREATE TABLE schedules (
    id              INTEGER PRIMARY KEY,
    instance_id     TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    cron            TEXT NOT NULL,
    action          TEXT NOT NULL CHECK (action IN ('restart', 'stop', 'start', 'backup', 'command', 'update', 'update-check')),
    command         TEXT NOT NULL DEFAULT '',
    warn_minutes    INTEGER NOT NULL DEFAULT 0 CHECK (warn_minutes BETWEEN 0 AND 60),
    only_when_empty INTEGER NOT NULL DEFAULT 0 CHECK (only_when_empty IN (0, 1)),
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    last_run_at     INTEGER,
    last_result     TEXT NOT NULL DEFAULT '' CHECK (last_result IN ('', 'running', 'ok', 'skipped', 'failed')),
    last_message    TEXT NOT NULL DEFAULT '',
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);
CREATE INDEX schedules_instance ON schedules (instance_id);

-- +goose Down
DROP TABLE schedules;
