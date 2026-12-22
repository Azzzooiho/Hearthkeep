-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- While on, only administrators can start the server.
ALTER TABLE instances ADD COLUMN maintenance INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE instances DROP COLUMN maintenance;
