-- +goose Up
-- Pause (ADR 0042). tasks.pause_when (turn: once the agent's turn ends | now:
-- interrupt it) is a requested pause, by pause_by at pause_requested_at;
-- paused_at is set once the run stopped for it. pause_with_tree: its tree's
-- pause asked for it, so resuming the tree resumes it.
-- task_trees.paused_at: nothing new of the tree starts while set.
ALTER TABLE tasks ADD COLUMN pause_when TEXT CHECK (pause_when IN ('turn', 'now'));
ALTER TABLE tasks ADD COLUMN pause_by TEXT CHECK (pause_by IN ('user', 'agent', 'system'));
ALTER TABLE tasks ADD COLUMN pause_requested_at TEXT;
ALTER TABLE tasks ADD COLUMN paused_at TEXT;
ALTER TABLE tasks ADD COLUMN pause_with_tree INTEGER NOT NULL DEFAULT 0 CHECK (pause_with_tree IN (0, 1));
ALTER TABLE task_trees ADD COLUMN paused_at TEXT;
ALTER TABLE task_trees ADD COLUMN paused_by TEXT CHECK (paused_by IN ('user', 'agent', 'system'));
