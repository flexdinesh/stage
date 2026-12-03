-- +goose Up
-- Handoff is always on (ADR 0017), contract: every launch and claim brief
-- carries each need's accepted result, so the per-task toggle goes. Nothing
-- replaces the column. A task saved with handoff off that can still start
-- and has needs gets a task event in its journal, as Go writes one
-- (task_event, the task's tree, session and attempt; default user, no
-- source machine), saying its next launch now carries them.
INSERT INTO journal_entries (kind, task_id, tree_id, source_session_id, attempt, event_type, text)
SELECT 'event', id, tree_id, session_id, launch_attempt, 'task_event',
  'Handoff is now always on: this task was saved with handoff off, and its next launch or claim brief carries each need''s accepted result.'
FROM tasks WHERE NOT handoff
  AND EXISTS (SELECT 1 FROM task_needs n WHERE n.task_id = tasks.id)
  -- only work that can still start: finished or archived history keeps its record
  AND state IN ('backlog', 'failed', 'interrupted', 'cancelled') AND archived_at IS NULL
ORDER BY id;

ALTER TABLE tasks DROP COLUMN handoff;
