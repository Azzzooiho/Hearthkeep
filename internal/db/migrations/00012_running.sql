-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Stop a server after this many minutes without players (0 = never).
ALTER TABLE instances ADD COLUMN stop_when_empty INTEGER NOT NULL DEFAULT 0;
-- After such a stop, answer on the game's port and start the server again
-- when a player it knows joins. asleep is 1 while the panel does so.
ALTER TABLE instances ADD COLUMN wake_on_join INTEGER NOT NULL DEFAULT 0;
ALTER TABLE instances ADD COLUMN asleep INTEGER NOT NULL DEFAULT 0;

-- The current or last run of each server: how much it used, and what went
-- wrong when it crashed (JSON, empty when nothing did).
CREATE TABLE instance_runs (
    instance_id TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE,
    started_at  INTEGER NOT NULL,
    ended_at    INTEGER,
    peak_memory INTEGER NOT NULL DEFAULT 0,
    peak_cpu    REAL NOT NULL DEFAULT 0,
    problem     TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE instance_runs;
ALTER TABLE instances DROP COLUMN asleep;
ALTER TABLE instances DROP COLUMN wake_on_join;
ALTER TABLE instances DROP COLUMN stop_when_empty;
