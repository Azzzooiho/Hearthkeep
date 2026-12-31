-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Players can join through a tunnel provider such as playit.gg.
ALTER TABLE instances ADD COLUMN tunnel INTEGER NOT NULL DEFAULT 0;
ALTER TABLE instances ADD COLUMN tunnel_real INTEGER NOT NULL DEFAULT 0;
ALTER TABLE instances ADD COLUMN tunnel_geyser INTEGER NOT NULL DEFAULT 0;

-- What the panel made at the provider. A row outlives its server until the
-- provider has removed the tunnel, so there is no foreign key.
CREATE TABLE tunnels (
    provider    TEXT NOT NULL,
    instance_id TEXT NOT NULL,
    port_name   TEXT NOT NULL,
    remote_id   TEXT NOT NULL,
    -- What players type, and its parts, as last seen.
    address     TEXT NOT NULL DEFAULT '',
    host        TEXT NOT NULL DEFAULT '',
    port        INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (provider, instance_id, port_name)
) STRICT;

UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'tunnels')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'instance.manage')
  AND EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'settings');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(permissions) WHERE value <> 'tunnels');
DROP TABLE tunnels;
ALTER TABLE instances DROP COLUMN tunnel_geyser;
ALTER TABLE instances DROP COLUMN tunnel_real;
ALTER TABLE instances DROP COLUMN tunnel;
