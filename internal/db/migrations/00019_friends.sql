-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- A link can stop working by itself, and only shows how to connect before
-- the owner said yes when the owner wants that. Links from before requests
-- existed were shared to show exactly that, so they keep doing it.
ALTER TABLE join_pages ADD COLUMN expires_at INTEGER;
ALTER TABLE join_pages ADD COLUMN show_address INTEGER NOT NULL DEFAULT 0;
UPDATE join_pages SET show_address = 1 WHERE token IS NOT NULL;

-- People who asked to join. The code in the asker's browser is a secret;
-- only its hash is kept.
CREATE TABLE join_requests (
    id          INTEGER PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    edition     TEXT NOT NULL CHECK (edition IN ('java', 'bedrock', '')),
    name        TEXT NOT NULL,
    account_id  TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'approved', 'declined')),
    code_hash   TEXT NOT NULL UNIQUE,
    created_at  INTEGER NOT NULL,
    decided_at  INTEGER,
    decided_by  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX join_requests_waiting ON join_requests (instance_id, state);

-- A server's life is told in seasons. Everything so far is season 1.
CREATE TABLE seasons (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    number      INTEGER NOT NULL,
    name        TEXT NOT NULL DEFAULT '',
    started_at  INTEGER NOT NULL,
    ended_at    INTEGER,
    -- The world the season is played in, as last seen.
    world       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (instance_id, number)
);
INSERT INTO seasons (instance_id, number, started_at) SELECT id, 1, created_at FROM instances;

-- What the game counted for each player. "counts" and "firsts" are JSON
-- objects: counts of things, and when something was first done.
CREATE TABLE player_stats (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    season      INTEGER NOT NULL,
    world       TEXT NOT NULL,
    account_id  TEXT NOT NULL,
    name        TEXT NOT NULL,
    counts      TEXT NOT NULL DEFAULT '{}',
    firsts      TEXT NOT NULL DEFAULT '{}',
    -- When the files read last were written, to skip unchanged ones.
    stats_time  INTEGER NOT NULL DEFAULT 0,
    firsts_time INTEGER NOT NULL DEFAULT 0,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (instance_id, season, world, account_id)
);

-- Deaths whose cause only the console tells. The time makes reading the
-- same lines again harmless.
CREATE TABLE player_deaths (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    season      INTEGER NOT NULL,
    name        TEXT NOT NULL,
    cause       TEXT NOT NULL,
    at_ms       INTEGER NOT NULL,
    PRIMARY KEY (instance_id, name, at_ms)
);

-- Players who do not want to be on the leaderboards.
CREATE TABLE hidden_players (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    account_id  TEXT NOT NULL,
    PRIMARY KEY (instance_id, account_id)
);

-- Whoever could already put players on the whitelist can answer requests.
UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'friends')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value IN ('settings', 'console.write'));

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(permissions) WHERE value <> 'friends');
DROP TABLE hidden_players;
DROP TABLE player_deaths;
DROP TABLE player_stats;
DROP TABLE seasons;
DROP TABLE join_requests;
ALTER TABLE join_pages DROP COLUMN show_address;
ALTER TABLE join_pages DROP COLUMN expires_at;
