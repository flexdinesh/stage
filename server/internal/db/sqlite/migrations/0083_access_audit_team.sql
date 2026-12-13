-- +goose Up
-- The team a Teams v1 access action concerns (docs/storage.md "Teams").
-- Instance and legacy actions leave it null.
ALTER TABLE access_audit ADD COLUMN team_id INTEGER REFERENCES teams(id);
