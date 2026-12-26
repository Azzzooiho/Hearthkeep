-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Let Linux compress the parts of a server's memory it does not use.
ALTER TABLE instances ADD COLUMN compressed_memory INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE instances DROP COLUMN compressed_memory;
