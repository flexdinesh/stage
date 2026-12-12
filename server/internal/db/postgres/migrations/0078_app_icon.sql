-- +goose Up
-- The installation's app icon (one row, preferences id 1; docs/storage.md
-- "Migrations"): how it is drawn, its tile color (a palette id, checked in
-- Go so the palette can grow) and the badge initials ('' derives them from
-- the local machine's label). 'default' is the stock icon.
ALTER TABLE preferences ADD COLUMN icon_style text NOT NULL DEFAULT 'default'
    CHECK (icon_style IN ('default', 'tile', 'badge', 'tile_badge'));
ALTER TABLE preferences ADD COLUMN icon_color text NOT NULL DEFAULT 'ink';
ALTER TABLE preferences ADD COLUMN icon_initials text NOT NULL DEFAULT '';
