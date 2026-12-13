-- +goose Up
-- The installation's optional app name suffix (one row, preferences id 1;
-- docs/storage.md "Migrations"): '' names the app "Stage", 'work' names it
-- "Stage · work". Checked in Go.
ALTER TABLE preferences ADD COLUMN app_name_suffix TEXT NOT NULL DEFAULT '';
