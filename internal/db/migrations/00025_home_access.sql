-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Let a game server reach the home network, past the fence.
ALTER TABLE instances ADD COLUMN home_access INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE instances DROP COLUMN home_access;
