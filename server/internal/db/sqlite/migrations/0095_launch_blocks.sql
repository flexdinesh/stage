-- +goose Up
-- Why Stage could not start a task on its own, before its launch claim (a
-- released tree member or a scheduled run). One row per blocked task; no row:
-- not blocked. retry_at NULL: held until a person starts it. failures counts
-- the tries behind the backoff.
CREATE TABLE task_launch_blocks (
 task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 code TEXT NOT NULL CHECK (code <> ''),
 reason TEXT NOT NULL,
 since TEXT NOT NULL,
 retry_at TEXT,
 failures INTEGER NOT NULL CHECK (failures > 0)
);
