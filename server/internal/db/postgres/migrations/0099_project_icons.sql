-- +goose Up
-- Keep the override on the project and the discovered choice on its source.
ALTER TABLE projects ADD COLUMN icon_key TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN icon_initials TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN icon_color TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN icon_image TEXT NOT NULL DEFAULT '';
ALTER TABLE external_projects ADD COLUMN icon_key TEXT NOT NULL DEFAULT '';
ALTER TABLE external_projects ADD COLUMN icon_initials TEXT NOT NULL DEFAULT '';
ALTER TABLE external_projects ADD COLUMN icon_color TEXT NOT NULL DEFAULT '';
ALTER TABLE external_projects ADD COLUMN icon_image TEXT NOT NULL DEFAULT '';
