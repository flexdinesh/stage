-- +goose Up
-- Schedules run by Stage or agent (ADR 0024), expand only: schedules.run_by
-- (default stage: every existing schedule keeps launching what it spawns)
-- and the run outcome ready (a fire that spawned a task for an agent to
-- pick up, launching nothing). Rebuild schedule_runs to widen its outcome
-- check, following 0062, keeping ids, its sequence and index.
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
PRAGMA legacy_alter_table=ON;
BEGIN;

ALTER TABLE schedules ADD COLUMN run_by TEXT NOT NULL DEFAULT 'stage' CHECK (run_by IN ('stage', 'agent'));

CREATE TABLE schedule_runs_new (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 schedule_id INTEGER NOT NULL REFERENCES schedules (id) ON DELETE CASCADE,
 fire_at TEXT NOT NULL,
 outcome TEXT NOT NULL CHECK (outcome IN ('started', 'ready', 'skipped', 'missed', 'manual')),
 task_id INTEGER REFERENCES tasks (id) ON DELETE SET NULL,
 detail TEXT NOT NULL DEFAULT '',
 at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')),
 attribution TEXT
);
INSERT INTO schedule_runs_new(id,schedule_id,fire_at,outcome,task_id,detail,at,attribution)
 SELECT id,schedule_id,fire_at,outcome,task_id,detail,at,attribution FROM schedule_runs;
UPDATE sqlite_sequence SET seq=(SELECT max(seq) FROM sqlite_sequence WHERE name IN ('schedule_runs','schedule_runs_new')) WHERE name='schedule_runs_new';
INSERT INTO sqlite_sequence(name,seq) SELECT 'schedule_runs_new',seq FROM sqlite_sequence WHERE name='schedule_runs'
 AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='schedule_runs_new');
DROP TABLE schedule_runs;
ALTER TABLE schedule_runs_new RENAME TO schedule_runs;
CREATE INDEX schedule_runs_schedule_idx ON schedule_runs (schedule_id, id DESC);

COMMIT;
PRAGMA legacy_alter_table=OFF;
PRAGMA foreign_keys=ON;
