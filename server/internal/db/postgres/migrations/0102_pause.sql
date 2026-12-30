-- +goose Up
-- Pause (ADR 0042). tasks.pause_when (turn: once the agent's turn ends | now:
-- interrupt it) is a requested pause, by pause_by at pause_requested_at;
-- paused_at is set once the run stopped for it. pause_with_tree: its tree's
-- pause asked for it, so resuming the tree resumes it.
-- task_trees.paused_at: nothing new of the tree starts while set.
ALTER TABLE tasks ADD COLUMN pause_when text CHECK (pause_when IN ('turn', 'now'));
ALTER TABLE tasks ADD COLUMN pause_by text CHECK (pause_by IN ('user', 'agent', 'system'));
ALTER TABLE tasks ADD COLUMN pause_requested_at timestamptz;
ALTER TABLE tasks ADD COLUMN paused_at timestamptz;
ALTER TABLE tasks ADD COLUMN pause_with_tree boolean NOT NULL DEFAULT false;
ALTER TABLE task_trees ADD COLUMN paused_at timestamptz;
ALTER TABLE task_trees ADD COLUMN paused_by text CHECK (paused_by IN ('user', 'agent', 'system'));
