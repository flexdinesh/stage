-- +goose Up
-- Worker updates that need the user (ADR 0045). Notifications gain the
-- update_blocked event on a machine, on by default: saved filters gain it.
-- machines.update_alert is the update target the machine's owner was last told
-- about ('': none). New machines update on their own from here (InsertMachine),
-- so existing enrollment keys keep the notify default they were made with.
-- The rebuild widens the event check; legacy_alter_table keeps the recipients'
-- and scopes' references to notifications.
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
PRAGMA legacy_alter_table=ON;
BEGIN;

CREATE TABLE notifications_new (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 event TEXT NOT NULL CONSTRAINT notifications_event_check CHECK (event IN (
  'needs_input','ready','done','failed','completed','tree_completed','schedule_started','schedule_skipped','update_blocked'
 )),
 task_id INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
 title TEXT NOT NULL,
 project_title TEXT,
 url TEXT NOT NULL,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z','now')),
 read_at TEXT,
 session_id INTEGER REFERENCES session_identities(id),
 tree_id INTEGER REFERENCES task_trees (id) ON DELETE SET NULL,
 schedule_id INTEGER REFERENCES schedules (id) ON DELETE SET NULL
);
INSERT INTO notifications_new(id,event,task_id,title,project_title,url,created_at,read_at,session_id,tree_id,schedule_id)
 SELECT id,event,task_id,title,project_title,url,created_at,read_at,session_id,tree_id,schedule_id FROM notifications;
UPDATE sqlite_sequence SET seq=(SELECT max(seq) FROM sqlite_sequence WHERE name IN ('notifications','notifications_new')) WHERE name='notifications_new';
DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;
CREATE INDEX notifications_created_idx ON notifications (created_at DESC);
CREATE INDEX notifications_unread_idx ON notifications (id) WHERE read_at IS NULL;

ALTER TABLE machines ADD COLUMN update_alert TEXT NOT NULL DEFAULT '';
UPDATE enrollment_keys SET update_policy='notify' WHERE update_policy='';

UPDATE notification_preferences SET notify_events=json_insert(notify_events,'$[#]','update_blocked')
 WHERE NOT EXISTS (SELECT 1 FROM json_each(notify_events) WHERE value='update_blocked');
UPDATE team_notification_preferences SET notify_events=json_insert(notify_events,'$[#]','update_blocked')
 WHERE NOT EXISTS (SELECT 1 FROM json_each(notify_events) WHERE value='update_blocked');

COMMIT;
PRAGMA legacy_alter_table=OFF;
PRAGMA foreign_keys=ON;
