-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- How long each player has played. online is 1 while the panel sees the
-- player on the server; the time since last_seen is added while it is.
ALTER TABLE players_seen ADD COLUMN play_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE players_seen ADD COLUMN online INTEGER NOT NULL DEFAULT 0;

-- The "How to join" page of a server: which address it shows, and the
-- secret part of its link while the link is on. The page only shows the
-- server's name, address and steps, so the token is kept readable to show
-- the link again.
CREATE TABLE join_pages (
    instance_id TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE,
    place       TEXT NOT NULL DEFAULT 'internet' CHECK (place IN ('home', 'internet', 'tailscale')),
    token       TEXT UNIQUE
);

-- +goose Down
DROP TABLE join_pages;
ALTER TABLE players_seen DROP COLUMN online;
ALTER TABLE players_seen DROP COLUMN play_seconds;
