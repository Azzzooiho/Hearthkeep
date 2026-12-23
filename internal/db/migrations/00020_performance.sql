-- +goose Up
-- The last answer to "why is it lagging?" of each server.
CREATE TABLE lag_reports (
    instance_id TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    report      TEXT NOT NULL, -- JSON
    file        TEXT NOT NULL  -- the raw profile in the server's folder
);

-- Making the world in advance. The numbers are the last ones Chunky told.
CREATE TABLE pregen_jobs (
    instance_id     TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE,
    world           TEXT NOT NULL, -- folder of the world it belongs to
    dimension       TEXT NOT NULL,
    x               INTEGER NOT NULL,
    z               INTEGER NOT NULL,
    radius          INTEGER NOT NULL,
    shape           TEXT NOT NULL,
    state           TEXT NOT NULL,
    problem         TEXT NOT NULL DEFAULT '',
    chunks          INTEGER NOT NULL DEFAULT 0,
    total           INTEGER NOT NULL,
    rate            REAL NOT NULL DEFAULT 0, -- chunks per second
    bytes_per_chunk INTEGER NOT NULL DEFAULT 0,
    measured        INTEGER NOT NULL DEFAULT 0,
    updated_at      INTEGER NOT NULL
);

CREATE TABLE world_maps (
    instance_id  TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE,
    enabled      INTEGER NOT NULL DEFAULT 0,
    idle_only    INTEGER NOT NULL DEFAULT 1, -- draw only while nobody plays
    show_players INTEGER NOT NULL DEFAULT 1,
    hidden       TEXT NOT NULL DEFAULT '[]', -- accounts that are not shown
    token        TEXT UNIQUE,                -- the public link, NULL while off
    frozen       TEXT NOT NULL DEFAULT '[]'  -- maps the panel paused
);

UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'performance')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'settings');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(permissions) WHERE value <> 'performance');
DROP TABLE world_maps;
DROP TABLE pregen_jobs;
DROP TABLE lag_reports;
