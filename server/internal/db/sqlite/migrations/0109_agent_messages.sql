-- +goose Up
-- Agent messages (docs/reference/notify.md). Notifications gain the
-- agent_message event, on by default: saved filters gain it, but one that lets
-- nothing of the user's work through (0106 added update_blocked to those too)
-- stays as it is. text is the message, request_id makes the agent's retry the
-- same entry.
-- The rebuild widens the event check; legacy_alter_table keeps the recipients'
-- and scopes' references to notifications.
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
PRAGMA legacy_alter_table=ON;
BEGIN;

CREATE TABLE notifications_new (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 event TEXT NOT NULL CONSTRAINT notifications_event_check CHECK (event IN (
  'needs_input','ready','done','failed','completed','tree_completed','schedule_started','schedule_skipped','update_blocked','agent_message'
 )),
 task_id INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
 title TEXT NOT NULL,
 project_title TEXT,
 url TEXT NOT NULL,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now')),
 read_at TEXT,
 session_id INTEGER REFERENCES session_identities(id),
 tree_id INTEGER REFERENCES task_trees (id) ON DELETE SET NULL,
 schedule_id INTEGER REFERENCES schedules (id) ON DELETE SET NULL,
 text TEXT,
 request_id TEXT
);
INSERT INTO notifications_new(id,event,task_id,title,project_title,url,created_at,read_at,session_id,tree_id,schedule_id)
 SELECT id,event,task_id,title,project_title,url,created_at,read_at,session_id,tree_id,schedule_id FROM notifications;
UPDATE sqlite_sequence SET seq=(SELECT max(seq) FROM sqlite_sequence WHERE name IN ('notifications','notifications_new')) WHERE name='notifications_new';
DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;
CREATE INDEX notifications_created_idx ON notifications (created_at DESC);
CREATE INDEX notifications_unread_idx ON notifications (id) WHERE read_at IS NULL;
CREATE UNIQUE INDEX notifications_request_idx ON notifications (task_id, request_id) WHERE request_id IS NOT NULL;

UPDATE notification_preferences SET notify_events=json_insert(notify_events,'$[#]','agent_message')
 WHERE EXISTS (SELECT 1 FROM json_each(notify_events) WHERE value<>'update_blocked');
UPDATE team_notification_preferences SET notify_events=json_insert(notify_events,'$[#]','agent_message')
 WHERE EXISTS (SELECT 1 FROM json_each(notify_events) WHERE value<>'update_blocked');

COMMIT;
PRAGMA legacy_alter_table=OFF;
PRAGMA foreign_keys=ON;
