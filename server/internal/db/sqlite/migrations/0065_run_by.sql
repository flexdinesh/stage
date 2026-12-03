-- +goose Up
-- One run mode (ADR 0023), expand: who runs a tree or task, Stage or an
-- agent, replaces start mode (auto, manual), per-task overrides and tree
-- agent claims. A tree member follows its tree's run_by; a task's own
-- run_by applies while it is standalone. Backfill, so nothing launches after
-- the upgrade that would not have launched before: a tree becomes agent when
-- it is manual, has an open agent claim, or is open with an unfinished
-- member (not completed, not archived) overridden to manual. A task's own
-- run_by is agent when its start_mode is manual. 0066 drops the old shape.
ALTER TABLE task_trees ADD COLUMN run_by TEXT NOT NULL DEFAULT 'stage' CHECK (run_by IN ('stage', 'agent'));
ALTER TABLE tasks ADD COLUMN run_by TEXT NOT NULL DEFAULT 'stage' CHECK (run_by IN ('stage', 'agent'));

UPDATE task_trees SET run_by = 'agent'
WHERE start_mode = 'manual'
  OR EXISTS (SELECT 1 FROM tree_agent_claims c WHERE c.tree_id = task_trees.id AND c.ended_at IS NULL)
  OR (status = 'open' AND EXISTS (SELECT 1 FROM tasks t WHERE t.tree_id = task_trees.id AND t.start_mode = 'manual'
    AND t.acceptance_id IS NULL AND t.archived_at IS NULL));

UPDATE tasks SET run_by = 'agent' WHERE start_mode = 'manual';
