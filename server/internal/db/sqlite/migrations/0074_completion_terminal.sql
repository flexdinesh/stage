-- +goose Up
-- Completion is terminal (ADR 0030): an accepted task never reads active.
-- Before it, a completed task's follow-up turn moved its state back to
-- launching, running or needs_input, and a self-report could leave it there.
-- Roll forward: those tasks end at done, with the event recorded first.
INSERT INTO task_events (task_id, from_state, to_state, detail, at, attribution)
SELECT id, state, 'done', 'completed; follow-up execution no longer moves state', stage_now(), '{"actor":{"kind":"system"}}'
FROM tasks WHERE acceptance_id IS NOT NULL AND state IN ('launching', 'running', 'needs_input');
UPDATE tasks SET state = 'done', state_revision = state_revision + 1,
  finished_at = COALESCE(finished_at, stage_now()), updated_at = stage_now()
WHERE acceptance_id IS NOT NULL AND state IN ('launching', 'running', 'needs_input');
