-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up

-- Game server instances.
CREATE TABLE instances (
    id            TEXT    PRIMARY KEY,           -- short random ID; also the container and folder name
    name          TEXT    NOT NULL,
    template_id   TEXT    NOT NULL,
    node_id       TEXT    NOT NULL DEFAULT 'local',
    settings      TEXT    NOT NULL DEFAULT '{}', -- JSON: setting key -> value
    install       TEXT    NOT NULL DEFAULT '{}', -- JSON: what the installer installed
    secrets_enc   BLOB,                          -- JSON map, encrypted with the panel key
    -- new, installing, install_failed, installed
    install_state TEXT    NOT NULL DEFAULT 'new',
    install_error TEXT    NOT NULL DEFAULT '',
    -- Whether the admin wants it running. A container that exits while
    -- this is 1 has crashed.
    want_running  INTEGER NOT NULL DEFAULT 0 CHECK (want_running IN (0, 1)),
    autostart     INTEGER NOT NULL DEFAULT 0 CHECK (autostart IN (0, 1)),
    eula_accepted_at INTEGER,
    eula_accepted_by TEXT  NOT NULL DEFAULT '',
    installed_at  INTEGER,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

-- Ports. The game listens on the same number inside its container.
CREATE TABLE instance_ports (
    instance_id TEXT    NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    protocol    TEXT    NOT NULL CHECK (protocol IN ('tcp', 'udp')),
    port        INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    public      INTEGER NOT NULL CHECK (public IN (0, 1)),
    PRIMARY KEY (instance_id, name)
);
-- Published ports must be unique on the node.
CREATE UNIQUE INDEX instance_ports_public ON instance_ports(protocol, port) WHERE public = 1;

-- Resource usage per minute (kept 7 days) and per hour (kept 90 days).
CREATE TABLE metrics_1m (
    instance_id TEXT    NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
    ts          INTEGER NOT NULL, -- start of the minute, unix seconds
    cpu_avg     REAL    NOT NULL,
    cpu_max     REAL    NOT NULL,
    mem_avg     INTEGER NOT NULL,
    mem_max     INTEGER NOT NULL,
    players_max INTEGER,
    PRIMARY KEY (instance_id, ts)
) WITHOUT ROWID;

CREATE TABLE metrics_1h (
    instance_id TEXT    NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
    ts          INTEGER NOT NULL,
    cpu_avg     REAL    NOT NULL,
    cpu_max     REAL    NOT NULL,
    mem_avg     INTEGER NOT NULL,
    mem_max     INTEGER NOT NULL,
    players_max INTEGER,
    PRIMARY KEY (instance_id, ts)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE metrics_1h;
DROP TABLE metrics_1m;
DROP TABLE instance_ports;
DROP TABLE instances;
