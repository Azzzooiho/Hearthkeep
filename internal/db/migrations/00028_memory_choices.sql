-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- What people did with the panel's suggestions for a server's memory.
CREATE TABLE memory_choices (
    id          INTEGER PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('applied', 'undone', 'kept')),
    -- The memory setting before, and the one chosen or refused.
    from_mib    INTEGER NOT NULL,
    to_mib      INTEGER NOT NULL,
    setup       TEXT NOT NULL,
    created_by  TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX memory_choices_instance ON memory_choices (instance_id, at);

UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'memory')
WHERE EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'settings');

-- +goose Down
UPDATE roles SET permissions = (SELECT json_group_array(value) FROM json_each(permissions) WHERE value <> 'memory');
DROP TABLE memory_choices;
