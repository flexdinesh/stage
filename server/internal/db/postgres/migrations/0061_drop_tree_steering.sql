-- +goose Up
-- Remove tree steering (ADR 0018, contract of 0052-0055): no code reads or
-- writes the steerer bindings, steering events, steering briefs or held
-- notifications any more. Needs-input notifications go straight to the
-- user, so notifications.note (why a held one came late) and the tree's
-- hold go too. The lazily created steering playbook snippet is removed.
DROP TABLE notification_holds;
DROP TABLE steering_events;
DROP TABLE steering_launch_context;
DROP TABLE tree_steerers;
ALTER TABLE task_trees DROP COLUMN steering_hold_seconds;
ALTER TABLE notifications DROP COLUMN note;
DELETE FROM snippets WHERE name = 'steering-playbook';
