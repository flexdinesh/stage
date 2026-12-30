-- +goose Up
-- Goals became notes (0103, 0104; ADR 0043).
DROP TABLE goal_items;
DROP TABLE goals;
