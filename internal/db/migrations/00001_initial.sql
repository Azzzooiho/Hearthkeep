-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up

-- Panel accounts. Usernames are case-insensitive.
CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT    NOT NULL,
    is_admin      INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
    disabled      INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    -- TOTP secret, encrypted with the panel secret key (milestone 7).
    totp_secret_enc BLOB,
    created_at    INTEGER NOT NULL, -- unix seconds
    updated_at    INTEGER NOT NULL
);

-- Browser sessions. Only the SHA-256 of the session ID is stored, so a
-- leaked database does not leak live sessions.
CREATE TABLE sessions (
    id_hash      BLOB    PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token   TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    ip           TEXT    NOT NULL DEFAULT '',
    user_agent   TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX sessions_user_id ON sessions(user_id);
CREATE INDEX sessions_expires_at ON sessions(expires_at);

-- Who did what to which object.
CREATE TABLE audit_log (
    id         INTEGER PRIMARY KEY,
    ts         INTEGER NOT NULL,
    user_id    INTEGER REFERENCES users(id) ON DELETE SET NULL,
    username   TEXT    NOT NULL DEFAULT '', -- kept if the user is deleted
    ip         TEXT    NOT NULL DEFAULT '',
    action     TEXT    NOT NULL,            -- e.g. auth.login, instance.start
    target     TEXT    NOT NULL DEFAULT '', -- e.g. instance:abc123
    details    TEXT    NOT NULL DEFAULT '{}' -- JSON
);
CREATE INDEX audit_log_ts ON audit_log(ts);
CREATE INDEX audit_log_target ON audit_log(target);

-- Small key/value store for panel-wide settings.
CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE settings;
DROP TABLE audit_log;
DROP TABLE sessions;
DROP TABLE users;
