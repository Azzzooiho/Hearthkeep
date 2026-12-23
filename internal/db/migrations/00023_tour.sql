-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- How far someone is in the first-run tour, as JSON. Empty means it is not
-- shown, which is what everyone who already has an account gets.
ALTER TABLE users ADD COLUMN tour TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN tour;
