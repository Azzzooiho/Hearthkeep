-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Why a server did not get its game's standard port, in plain words.
ALTER TABLE instance_ports ADD COLUMN note TEXT NOT NULL DEFAULT '';

-- Ask the home router to forward this server's public ports.
ALTER TABLE instances ADD COLUMN auto_forward INTEGER NOT NULL DEFAULT 0;

-- Ports the panel opened on the router or in this machine's firewall, so
-- they can be closed again. Not tied to instances: a port must still be
-- closed after its server was deleted.
CREATE TABLE opened_ports (
    place       TEXT    NOT NULL CHECK (place IN ('router', 'firewall')),
    protocol    TEXT    NOT NULL CHECK (protocol IN ('tcp', 'udp')),
    port        INTEGER NOT NULL,
    instance_id TEXT    NOT NULL,
    expires_at  INTEGER, -- when the router forgets it by itself; NULL: never
    PRIMARY KEY (place, protocol, port)
);

-- +goose Down
DROP TABLE opened_ports;
ALTER TABLE instances DROP COLUMN auto_forward;
ALTER TABLE instance_ports DROP COLUMN note;
