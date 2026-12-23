-- SPDX-License-Identifier: AGPL-3.0-or-later
-- +goose Up
-- How a server looks in the panel and on its join page. Empty values mean
-- the game's own look. The pictures are small and always re-encoded.
CREATE TABLE instance_looks (
    instance_id  TEXT PRIMARY KEY REFERENCES instances (id) ON DELETE CASCADE,
    tagline      TEXT NOT NULL DEFAULT '',
    accent       TEXT NOT NULL DEFAULT '', -- #rrggbb
    banner       TEXT NOT NULL DEFAULT '', -- a drawn scene, or 'own'
    icon         TEXT NOT NULL DEFAULT '', -- a drawn icon, or 'own'
    banner_image BLOB,
    icon_image   BLOB,
    updated_at   INTEGER NOT NULL
);

-- +goose Down
DROP TABLE instance_looks;
