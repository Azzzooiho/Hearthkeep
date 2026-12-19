-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Crash handling: restart a crashed server automatically unless it keeps
-- crashing. crash_loop_at is set when it crashed too often and stays set
-- until someone starts it again.
ALTER TABLE instances ADD COLUMN restart_on_crash INTEGER NOT NULL DEFAULT 1 CHECK (restart_on_crash IN (0, 1));
ALTER TABLE instances ADD COLUMN crash_loop_at INTEGER;

-- +goose Down
ALTER TABLE instances DROP COLUMN crash_loop_at;
ALTER TABLE instances DROP COLUMN restart_on_crash;
