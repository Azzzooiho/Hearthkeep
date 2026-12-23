-- +goose Up
-- Results of race servers, as read from their files. The rows are never
-- changed: corrections are kept apart, and standings are counted anew.
CREATE TABLE race_results (
    id          INTEGER PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    file        TEXT NOT NULL,
    hash        TEXT NOT NULL, -- of the file, against importing it twice
    track       TEXT NOT NULL,
    layout      TEXT NOT NULL,
    kind        TEXT NOT NULL, -- practice, qualify or race
    at          INTEGER NOT NULL,
    uploaded_by TEXT NOT NULL DEFAULT '', -- empty: found on the server
    names       TEXT NOT NULL, -- JSON: how the track and the cars are called
    data        TEXT NOT NULL, -- JSON: racing.Session
    UNIQUE (instance_id, hash)
);
CREATE INDEX race_results_at ON race_results (instance_id, at);

-- Files that were looked at, so that they are read only once.
CREATE TABLE race_files (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    file        TEXT NOT NULL,
    stamp       TEXT NOT NULL,            -- size and time; another one means read again
    problem     TEXT NOT NULL DEFAULT '', -- why it could not be read
    PRIMARY KEY (instance_id, file)
);

CREATE TABLE race_bests (
    result_id INTEGER NOT NULL REFERENCES race_results (id) ON DELETE CASCADE,
    driver    TEXT NOT NULL,
    name      TEXT NOT NULL,
    model     TEXT NOT NULL,
    ms        INTEGER NOT NULL,
    PRIMARY KEY (result_id, driver, model)
);

CREATE TABLE race_corrections (
    id        INTEGER PRIMARY KEY,
    result_id INTEGER NOT NULL REFERENCES race_results (id) ON DELETE CASCADE,
    driver    TEXT NOT NULL,
    kind      TEXT NOT NULL, -- disqualify or time
    millis    INTEGER NOT NULL DEFAULT 0,
    reason    TEXT NOT NULL,
    by_name   TEXT NOT NULL,
    at        INTEGER NOT NULL
);
CREATE INDEX race_corrections_result ON race_corrections (result_id);

-- Which panel account a driver is.
CREATE TABLE race_drivers (
    driver  TEXT PRIMARY KEY, -- Steam ID, or the name when a file had none
    user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE
);

CREATE TABLE championships (
    id          INTEGER PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    points      TEXT NOT NULL, -- JSON: racing.Points
    drop_rounds INTEGER NOT NULL DEFAULT 0,
    teams       TEXT NOT NULL DEFAULT '[]', -- JSON: list of racing.Team
    created_at  INTEGER NOT NULL,
    finished_at INTEGER
);
CREATE INDEX championships_instance ON championships (instance_id);

CREATE TABLE championship_rounds (
    championship_id INTEGER NOT NULL REFERENCES championships (id) ON DELETE CASCADE,
    number          INTEGER NOT NULL,
    name            TEXT NOT NULL,
    race_id         INTEGER REFERENCES race_results (id) ON DELETE SET NULL,
    qualify_id      INTEGER REFERENCES race_results (id) ON DELETE SET NULL,
    PRIMARY KEY (championship_id, number)
);

-- Weekends saved for later, and people's own presets.
CREATE TABLE race_weekends (
    id          INTEGER PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    preset      INTEGER NOT NULL DEFAULT 0, -- only length, weather and rules
    plan        TEXT NOT NULL,              -- JSON: racing.Weekend
    updated_at  INTEGER NOT NULL
);
CREATE INDEX race_weekends_instance ON race_weekends (instance_id);

UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'racing')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'settings');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(permissions) WHERE value <> 'racing');
DROP TABLE race_weekends;
DROP TABLE championship_rounds;
DROP TABLE championships;
DROP TABLE race_drivers;
DROP TABLE race_corrections;
DROP TABLE race_bests;
DROP TABLE race_files;
DROP TABLE race_results;
