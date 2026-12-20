-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- Two-step login. users.totp_secret_enc (from the first migration) holds the
-- confirmed secret, sealed with the panel key; NULL means two-step login is
-- off. A secret being set up waits in totp_pending_enc until the user types
-- a code from it. totp_last_step stops a code being used twice.
ALTER TABLE users ADD COLUMN totp_pending_enc BLOB;
ALTER TABLE users ADD COLUMN totp_last_step INTEGER NOT NULL DEFAULT 0;

-- One-time recovery codes, as SHA-256 hashes.
CREATE TABLE recovery_codes (
    user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash BLOB    NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);

-- +goose Down
DROP TABLE recovery_codes;
ALTER TABLE users DROP COLUMN totp_last_step;
ALTER TABLE users DROP COLUMN totp_pending_enc;
