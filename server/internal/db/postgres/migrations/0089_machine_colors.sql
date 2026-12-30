-- +goose Up
-- Migration 0090 assigns existing machines their original automatic colors.
ALTER TABLE machines ADD COLUMN auto_color TEXT NOT NULL DEFAULT 'violet'
    CHECK (auto_color IN ('violet', 'copper', 'berry', 'denim'));
ALTER TABLE machines ADD COLUMN color_override TEXT NOT NULL DEFAULT ''
    CHECK (color_override IN ('', 'violet', 'copper', 'berry', 'denim'));
