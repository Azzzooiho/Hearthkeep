-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- What each server really needs, in pieces of span seconds: ten minutes, and
-- a day once they are older than a month. NULL means the machine or the
-- game does not tell.
CREATE TABLE memory_use (
    instance_id  TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
    ts           INTEGER NOT NULL,
    span         INTEGER NOT NULL,
    seconds      INTEGER NOT NULL, -- time measured
    ready_s      INTEGER NOT NULL, -- of which players could join
    played_s     INTEGER NOT NULL, -- of which someone was online
    players_max  INTEGER,
    limit_bytes  INTEGER NOT NULL,
    own_avg      INTEGER NOT NULL,
    own_max      INTEGER NOT NULL,
    cache_avg    INTEGER NOT NULL,
    swap_max     INTEGER,
    stalled_ms   INTEGER,
    heap_size    INTEGER, -- the heap Java held
    heap_low     INTEGER, -- the least in use after a clean-up
    heap_high    INTEGER,
    heap_need    INTEGER, -- the most in use after a thorough one
    gc_count     INTEGER,
    gc_paused_ms INTEGER,
    gc_longest_ms INTEGER,
    out_of_memory INTEGER NOT NULL DEFAULT 0,
    setup        TEXT NOT NULL, -- changes when learning has to start again
    PRIMARY KEY (instance_id, ts, setup)
) WITHOUT ROWID;

-- The exact copy of the image a server last ran on, to fetch the same one
-- again. The digest is empty for images Hearthkeep builds itself.
ALTER TABLE instance_runs ADD COLUMN image TEXT NOT NULL DEFAULT '';
ALTER TABLE instance_runs ADD COLUMN image_digest TEXT NOT NULL DEFAULT '';

-- When a person last used a permission on a server, to find access that
-- nobody needs.
CREATE TABLE permission_use (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    instance_id TEXT NOT NULL,
    permission  TEXT NOT NULL,
    last_day    INTEGER NOT NULL, -- days since 1970
    PRIMARY KEY (user_id, instance_id, permission)
) WITHOUT ROWID;

-- +goose Down
ALTER TABLE instance_runs DROP COLUMN image_digest;
ALTER TABLE instance_runs DROP COLUMN image;
DROP TABLE permission_use;
DROP TABLE memory_use;
