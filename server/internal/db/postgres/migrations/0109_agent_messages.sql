-- +goose Up
-- Agent messages (docs/reference/notify.md). Notifications gain the
-- agent_message event, on by default: saved filters gain it, but one that lets
-- nothing of the user's work through (0106 added update_blocked to those too)
-- stays as it is. text is the message, request_id makes the agent's retry the
-- same entry.
ALTER TABLE notifications DROP CONSTRAINT notifications_event_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_event_check
 CHECK (event IN ('needs_input','ready','done','failed','completed','tree_completed','schedule_started','schedule_skipped','update_blocked','agent_message'));
ALTER TABLE notifications ADD COLUMN text text, ADD COLUMN request_id text;
CREATE UNIQUE INDEX notifications_request_idx ON notifications (task_id, request_id) WHERE request_id IS NOT NULL;

UPDATE notification_preferences SET notify_events=notify_events || '["agent_message"]'::jsonb WHERE notify_events - 'update_blocked' <> '[]'::jsonb;
UPDATE team_notification_preferences SET notify_events=notify_events || '["agent_message"]'::jsonb WHERE notify_events - 'update_blocked' <> '[]'::jsonb;
