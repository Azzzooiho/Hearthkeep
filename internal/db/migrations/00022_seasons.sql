-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- The old world of a finished season, in one file inside the server's
-- folder. The size is 0 when there is none, or not any more.
ALTER TABLE seasons ADD COLUMN archive TEXT NOT NULL DEFAULT '';
ALTER TABLE seasons ADD COLUMN archive_size INTEGER NOT NULL DEFAULT 0;

-- A season change that is under way. It is read again after a power cut, to
-- undo what was done or, once the season is over, to finish the tidying up.
CREATE TABLE season_changes (
    instance_id TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE,
    step        TEXT NOT NULL,
    plan        TEXT NOT NULL -- JSON
);

-- What a player's numbers were when a year began, to know what the year
-- added.
CREATE TABLE year_starts (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    season      INTEGER NOT NULL,
    world       TEXT NOT NULL,
    account_id  TEXT NOT NULL,
    year        INTEGER NOT NULL,
    counts      TEXT NOT NULL DEFAULT '{}',
    PRIMARY KEY (instance_id, season, world, account_id, year)
);
INSERT INTO year_starts (instance_id, season, world, account_id, year)
SELECT instance_id, season, world, account_id, CAST(strftime('%Y', updated_at, 'unixepoch') AS INTEGER) FROM player_stats;

-- Shared moments: made by the panel (with a key, so each is told once) or
-- written by people.
CREATE TABLE memories (
    id          INTEGER PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    season      INTEGER NOT NULL,
    kind        TEXT NOT NULL,
    key         TEXT,
    title       TEXT NOT NULL DEFAULT '',
    body        TEXT NOT NULL DEFAULT '',
    data        TEXT NOT NULL DEFAULT '{}', -- JSON: who and what
    at          INTEGER NOT NULL,
    user_id     INTEGER REFERENCES users (id) ON DELETE SET NULL,
    author      TEXT NOT NULL DEFAULT '',
    photo       TEXT NOT NULL DEFAULT '',
    photo_size  INTEGER NOT NULL DEFAULT 0,
    -- 1: only shown to those who can change it. 2: gone; the row stays so
    -- that the panel does not tell it again.
    hidden      INTEGER NOT NULL DEFAULT 0,
    UNIQUE (instance_id, key)
);
CREATE INDEX memories_at ON memories (at DESC, id DESC);

-- Servers whose past was looked at once.
CREATE TABLE memory_starts (
    instance_id TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE
);

UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'seasons')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'instance.manage')
  AND EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'settings');
UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'memories')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'instance.view');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(permissions) WHERE value NOT IN ('seasons', 'memories'));
DROP TABLE memory_starts;
DROP TABLE memories;
DROP TABLE year_starts;
DROP TABLE season_changes;
ALTER TABLE seasons DROP COLUMN archive_size;
ALTER TABLE seasons DROP COLUMN archive;
