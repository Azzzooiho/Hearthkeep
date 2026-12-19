-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up

-- A role is a named set of permissions (JSON array of permission names).
-- Built-in roles are created here and cannot be edited or deleted.
CREATE TABLE roles (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    description TEXT    NOT NULL DEFAULT '',
    permissions TEXT    NOT NULL DEFAULT '[]',
    builtin     INTEGER NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

-- A grant gives a user a role on one server, or on every server when
-- instance_id is NULL.
CREATE TABLE grants (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id     INTEGER NOT NULL REFERENCES roles(id) ON DELETE RESTRICT,
    instance_id TEXT    REFERENCES instances(id) ON DELETE CASCADE,
    created_at  INTEGER NOT NULL
);
-- NULLs are distinct in UNIQUE constraints, so index the coalesced value.
CREATE UNIQUE INDEX grants_unique ON grants(user_id, role_id, COALESCE(instance_id, ''));
CREATE INDEX grants_instance ON grants(instance_id);

-- One-time invitation links. Only the SHA-256 of the token is stored.
CREATE TABLE invites (
    id          INTEGER PRIMARY KEY,
    token_hash  BLOB    NOT NULL UNIQUE,
    note        TEXT    NOT NULL DEFAULT '',
    -- Optional grant given to the new account.
    role_id     INTEGER REFERENCES roles(id) ON DELETE SET NULL,
    instance_id TEXT    REFERENCES instances(id) ON DELETE CASCADE,
    created_by  INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL,
    used_at     INTEGER,
    used_by     INTEGER REFERENCES users(id) ON DELETE SET NULL
);

INSERT INTO roles (name, description, permissions, builtin, created_at, updated_at) VALUES
    ('Viewer', 'Sees the server, its console and graphs.',
     '["instance.view","console.read"]', 1, unixepoch(), unixepoch()),
    ('Operator', 'Runs the server day to day: console commands, start and stop, backups.',
     '["instance.view","console.read","console.write","power","files.read","backups"]', 1, unixepoch(), unixepoch()),
    ('Manager', 'Everything on the server: files, settings, schedule, updates, delete.',
     '["instance.view","console.read","console.write","power","files.read","files.write","backups","schedule","settings","instance.manage"]', 1, unixepoch(), unixepoch()),
    ('Server creator', 'Can create new servers, and becomes their Manager. Grant on all servers.',
     '["instances.create"]', 1, unixepoch(), unixepoch());

-- +goose Down
DROP TABLE invites;
DROP TABLE grants;
DROP TABLE roles;
