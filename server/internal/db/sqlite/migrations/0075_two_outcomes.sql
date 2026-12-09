-- +goose Up
-- Two outcomes (ADR 0031): a task or tree ends completed or closed.
-- Tasks: closed_at (while set the task reads closed; not an acceptance, so a
-- closed need never releases its dependents), closed_by (user | agent |
-- system), close_reason, closed_with_tree (closed by its tree's complete or
-- close; reopening the tree reopens it).
-- Trees: status open | completed | closed replaces open | done | archived;
-- archive becomes a flag (archived_at); closed_at is renamed finished_at;
-- finished_by and finish_reason record who finished it and why.
-- Roll forward: done and archived trees read closed (archived ones keep
-- archived_at), and their members not completed are closed with the tree by
-- system. Expand and contract together: Stage has no users yet.
ALTER TABLE tasks ADD COLUMN closed_at TEXT;
ALTER TABLE tasks ADD COLUMN closed_by TEXT CHECK (closed_by IN ('user', 'agent', 'system'));
ALTER TABLE tasks ADD COLUMN close_reason TEXT;
ALTER TABLE tasks ADD COLUMN closed_with_tree INTEGER NOT NULL DEFAULT 0 CHECK (closed_with_tree IN (0, 1));
ALTER TABLE task_trees ADD COLUMN outcome TEXT NOT NULL DEFAULT 'open' CHECK (outcome IN ('open', 'completed', 'closed'));
ALTER TABLE task_trees ADD COLUMN archived_at TEXT;
ALTER TABLE task_trees ADD COLUMN finished_by TEXT CHECK (finished_by IN ('user', 'agent', 'system'));
ALTER TABLE task_trees ADD COLUMN finish_reason TEXT;
UPDATE task_trees SET archived_at = COALESCE(closed_at, stage_now()) WHERE status = 'archived';
UPDATE task_trees SET outcome = 'closed', finished_by = 'system', closed_at = COALESCE(closed_at, stage_now())
WHERE status IN ('done', 'archived');
UPDATE tasks SET closed_at = (SELECT tr.closed_at FROM task_trees tr WHERE tr.id = tasks.tree_id),
  closed_by = 'system', closed_with_tree = 1, updated_at = stage_now()
WHERE acceptance_id IS NULL AND tree_id IN (SELECT id FROM task_trees WHERE outcome = 'closed');
ALTER TABLE task_trees DROP COLUMN status;
ALTER TABLE task_trees RENAME COLUMN outcome TO status;
ALTER TABLE task_trees RENAME COLUMN closed_at TO finished_at;
