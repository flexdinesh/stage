-- +goose Up
-- Worker updates that need the user (ADR 0045). Notifications gain the
-- update_blocked event on a machine, on by default: saved filters gain it.
-- machines.update_alert is the update target the machine's owner was last told
-- about ('': none). New machines update on their own from here (InsertMachine),
-- so existing enrollment keys keep the notify default they were made with.
ALTER TABLE notifications DROP CONSTRAINT notifications_event_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_event_check
 CHECK (event IN ('needs_input','ready','done','failed','completed','tree_completed','schedule_started','schedule_skipped','update_blocked'));

ALTER TABLE machines ADD COLUMN update_alert text NOT NULL DEFAULT '';
UPDATE enrollment_keys SET update_policy='notify' WHERE update_policy='';

UPDATE notification_preferences SET notify_events=notify_events || '["update_blocked"]'::jsonb WHERE NOT notify_events ? 'update_blocked';
UPDATE team_notification_preferences SET notify_events=notify_events || '["update_blocked"]'::jsonb WHERE NOT notify_events ? 'update_blocked';
