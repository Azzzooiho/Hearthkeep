-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Players a server has seen join, with their account ID where the game
-- logs one (Minecraft Bedrock's XUID). Lets the panel offer names when
-- editing per-player permissions.
CREATE TABLE players_seen (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    account_id  TEXT NOT NULL DEFAULT '',
    first_seen  INTEGER NOT NULL,
    last_seen   INTEGER NOT NULL,
    PRIMARY KEY (instance_id, name)
);

-- +goose Down
DROP TABLE players_seen;
