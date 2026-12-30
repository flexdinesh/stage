-- +goose Up
-- Why Stage could not start a task on its own, before its launch claim (a
-- released tree member or a scheduled run). One row per blocked task; no row:
-- not blocked. retry_at NULL: held until a person starts it. failures counts
-- the tries behind the backoff.
CREATE TABLE task_launch_blocks (
 task_id bigint PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 code text NOT NULL CHECK (code <> ''),
 reason text NOT NULL,
 since timestamptz NOT NULL,
 retry_at timestamptz,
 failures integer NOT NULL CHECK (failures > 0)
);
