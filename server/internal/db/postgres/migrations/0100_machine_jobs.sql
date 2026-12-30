-- +goose Up
-- A machine job (ADR 0041) is claimed only while its machine is online; null:
-- any server runs it. Stops still pending from before get the job that sends
-- them.
ALTER TABLE jobs ADD COLUMN machine_id bigint REFERENCES machines(id);
INSERT INTO jobs(kind, args, unique_key, state, run_at, created_at, machine_id)
SELECT 'machine.stop', jsonb_build_object('task', a.task_id, 'attempt', a.attempt), a.task_id || '/' || a.attempt,
 'available', now(), now(), c.machine_id
FROM execution_attempts a
JOIN tasks t ON t.id = a.task_id AND t.launch_attempt = a.attempt
JOIN harness_connections c ON c.id = t.connection_id
WHERE a.stop_state = 'pending' AND t.state IN ('launching', 'running', 'needs_input');
