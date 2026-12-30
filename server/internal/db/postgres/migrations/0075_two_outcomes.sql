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
ALTER TABLE tasks ADD COLUMN closed_at timestamptz;
ALTER TABLE tasks ADD COLUMN closed_by text CHECK (closed_by IN ('user', 'agent', 'system'));
ALTER TABLE tasks ADD COLUMN close_reason text;
ALTER TABLE tasks ADD COLUMN closed_with_tree boolean NOT NULL DEFAULT false;
ALTER TABLE task_trees ADD COLUMN archived_at timestamptz;
ALTER TABLE task_trees ADD COLUMN finished_by text CHECK (finished_by IN ('user', 'agent', 'system'));
ALTER TABLE task_trees ADD COLUMN finish_reason text;
UPDATE task_trees SET archived_at = COALESCE(closed_at, now()) WHERE status = 'archived';
ALTER TABLE task_trees DROP CONSTRAINT task_trees_status_check;
UPDATE task_trees SET status = 'closed', finished_by = 'system', closed_at = COALESCE(closed_at, now())
WHERE status IN ('done', 'archived');
ALTER TABLE task_trees ADD CONSTRAINT task_trees_status_check CHECK (status IN ('open', 'completed', 'closed'));
UPDATE tasks SET closed_at = tr.closed_at, closed_by = 'system', closed_with_tree = true, updated_at = now()
FROM task_trees tr
WHERE tr.id = tasks.tree_id AND tr.status = 'closed' AND tasks.acceptance_id IS NULL;
ALTER TABLE task_trees RENAME COLUMN closed_at TO finished_at;
