-- +goose Up
-- Widen the machine color presets from four to twelve. Saved colors stay.
-- SQLite cannot change a CHECK in place, but dropping a column drops its own,
-- so each column is copied and renamed. No table rebuild: many tables
-- reference machines.
ALTER TABLE machines ADD COLUMN auto_color_new TEXT NOT NULL DEFAULT 'violet'
    CHECK (auto_color_new IN ('violet', 'copper', 'berry', 'denim', 'coral', 'amber',
        'lime', 'fern', 'mint', 'lagoon', 'sky', 'orchid'));
ALTER TABLE machines ADD COLUMN color_override_new TEXT NOT NULL DEFAULT ''
    CHECK (color_override_new IN ('', 'violet', 'copper', 'berry', 'denim', 'coral', 'amber',
        'lime', 'fern', 'mint', 'lagoon', 'sky', 'orchid'));
UPDATE machines SET auto_color_new = auto_color, color_override_new = color_override;
ALTER TABLE machines DROP COLUMN auto_color;
ALTER TABLE machines DROP COLUMN color_override;
ALTER TABLE machines RENAME COLUMN auto_color_new TO auto_color;
ALTER TABLE machines RENAME COLUMN color_override_new TO color_override;
