-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- How long the last starts of each server took until players could join.
-- Estimates ("about 40 seconds") come only from here.
CREATE TABLE instance_starts (
    instance_id TEXT    NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    started_at  INTEGER NOT NULL,
    seconds     INTEGER NOT NULL,
    PRIMARY KEY (instance_id, started_at)
);

-- +goose Down
DROP TABLE instance_starts;
