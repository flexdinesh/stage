-- +goose Up
-- One-shot starts were removed (ADR 0020). A task a cron fire spawned and
-- never launched keeps launching: the scheduler finds it by its started run
-- (launch_attempt 0), not its start time. Every other backlog task with a
-- start time gets a journal event, then the start columns go.

-- A task event in its journal, as Go writes one (task_event, the task's tree,
-- session and attempt; default user, no source machine).
INSERT INTO journal_entries (kind, task_id, tree_id, source_session_id, attempt, event_type, text)
SELECT 'event', id, tree_id, session_id, launch_attempt, 'task_event',
  'One-shot starts were removed: this task no longer starts at ' || to_char(start_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') || ' UTC. Start it manually.'
FROM tasks WHERE start_at IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM schedule_runs r WHERE r.task_id = tasks.id AND r.outcome = 'started')
ORDER BY id;

DROP INDEX tasks_due_start_idx;
ALTER TABLE tasks DROP CONSTRAINT tasks_start_pair;
ALTER TABLE tasks DROP COLUMN start_at, DROP COLUMN start_tz;
