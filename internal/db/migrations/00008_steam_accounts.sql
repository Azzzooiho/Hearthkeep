-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Steam accounts the panel logs in with to download servers that need one.
-- The password is sealed with the panel's secret key (AES-GCM, the account
-- ID as additional data) and never returned by the API.
CREATE TABLE steam_accounts (
    id              INTEGER PRIMARY KEY,
    username        TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    password_sealed BLOB    NOT NULL,
    created_at      INTEGER NOT NULL,
    created_by      TEXT    NOT NULL,
    last_used_at    INTEGER
);

-- +goose Down
DROP TABLE steam_accounts;
