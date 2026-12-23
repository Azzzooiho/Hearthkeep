-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Game rules changed in the panel that the world's files may not have yet:
-- waiting for the next start (applied_at is NULL), or told to the running
-- game, which saves its world only every few minutes.
CREATE TABLE gamerule_changes (
    instance_id TEXT NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    world       TEXT NOT NULL,
    dimension   TEXT NOT NULL, -- '' when the whole world shares its rules
    rule        TEXT NOT NULL,
    value       TEXT NOT NULL,
    applied_at  INTEGER,
    PRIMARY KEY (instance_id, world, dimension, rule)
);

-- Whoever could change settings can change game rules.
UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'gamerules')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'settings');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(permissions) WHERE value <> 'gamerules');
DROP TABLE gamerule_changes;
