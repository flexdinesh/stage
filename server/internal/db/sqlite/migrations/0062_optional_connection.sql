-- +goose Up
-- A task or schedule may name no harness connection (ADR 0019): backlog
-- for whichever agent picks it up. Expand only: connection_id becomes
-- nullable with no default. Rebuild both tables following 0035, keeping
-- ids, sequences, indexes and the task search triggers (0029).
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
PRAGMA legacy_alter_table=ON;
BEGIN;

CREATE TABLE tasks_new (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 project_id INTEGER NOT NULL REFERENCES projects (id),
 title TEXT NOT NULL,
 prompt TEXT NOT NULL,
 state TEXT NOT NULL DEFAULT 'backlog' CHECK (state IN (
  'backlog', 'launching', 'running', 'needs_input', 'done',
  'failed', 'interrupted', 'cancelled'
 )),
 launch_attempt INTEGER NOT NULL DEFAULT 0,
 last_error TEXT,
 launched_at TEXT,
 finished_at TEXT,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')),
 updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')),
 launch_request_id TEXT,
 start_at TEXT,
 start_tz TEXT,
 schedule_id INTEGER REFERENCES schedules (id) ON DELETE SET NULL,
 tree_id INTEGER REFERENCES task_trees (id) ON DELETE SET NULL,
 start_mode TEXT CHECK (start_mode IN ('auto', 'manual')),
 adopted INTEGER NOT NULL DEFAULT 0 CHECK (adopted IN (0, 1)),
 ready_at TEXT,
 archived_at TEXT,
 recorded_work INTEGER NOT NULL DEFAULT 0 CHECK (recorded_work IN (0,1)),
 acceptance_revision INTEGER NOT NULL DEFAULT 0,
 acceptance_id INTEGER,
 scheduled_hold INTEGER NOT NULL DEFAULT 0 CHECK(scheduled_hold IN (0,1)),
 connection_id INTEGER REFERENCES harness_connections(id),
 session_id INTEGER REFERENCES session_identities(id),
 origin_session_id INTEGER REFERENCES session_identities(id),
 execution_config TEXT,
 created_by_user_id INTEGER NOT NULL DEFAULT 1 REFERENCES users(id),
 source_machine_id INTEGER REFERENCES machines(id),
 binding_id INTEGER REFERENCES project_bindings(id) ON DELETE SET NULL,
 workspace_pin TEXT CHECK (json_type(workspace_pin) = 'object'),
 state_revision INTEGER NOT NULL DEFAULT 0,
 answered_revision INTEGER,
 CONSTRAINT tasks_start_pair CHECK ((start_at IS NULL) = (start_tz IS NULL))
);
INSERT INTO tasks_new(id,project_id,title,prompt,state,launch_attempt,last_error,launched_at,finished_at,
 created_at,updated_at,launch_request_id,start_at,start_tz,schedule_id,tree_id,start_mode,adopted,ready_at,archived_at,
 recorded_work,acceptance_revision,acceptance_id,scheduled_hold,connection_id,session_id,origin_session_id,execution_config,
 created_by_user_id,source_machine_id,binding_id,workspace_pin,state_revision,answered_revision)
 SELECT id,project_id,title,prompt,state,launch_attempt,last_error,launched_at,finished_at,
 created_at,updated_at,launch_request_id,start_at,start_tz,schedule_id,tree_id,start_mode,adopted,ready_at,archived_at,
 recorded_work,acceptance_revision,acceptance_id,scheduled_hold,connection_id,session_id,origin_session_id,execution_config,
 created_by_user_id,source_machine_id,binding_id,workspace_pin,state_revision,answered_revision FROM tasks;
UPDATE sqlite_sequence SET seq=(SELECT max(seq) FROM sqlite_sequence WHERE name IN ('tasks','tasks_new')) WHERE name='tasks_new';
INSERT INTO sqlite_sequence(name,seq) SELECT 'tasks_new',seq FROM sqlite_sequence WHERE name='tasks'
 AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='tasks_new');
DROP TABLE tasks;
ALTER TABLE tasks_new RENAME TO tasks;
CREATE INDEX tasks_state_idx ON tasks (state);
CREATE INDEX tasks_project_id_idx ON tasks (project_id);
CREATE INDEX tasks_created_at_idx ON tasks (created_at);
CREATE INDEX tasks_due_start_idx ON tasks (start_at) WHERE state = 'backlog' AND start_at IS NOT NULL;
CREATE INDEX tasks_schedule_idx ON tasks (schedule_id) WHERE schedule_id IS NOT NULL;
CREATE INDEX tasks_tree_idx ON tasks (tree_id) WHERE tree_id IS NOT NULL;
CREATE INDEX tasks_archived_idx ON tasks (archived_at) WHERE archived_at IS NOT NULL;
CREATE UNIQUE INDEX task_session_identity ON tasks(session_id);

-- +goose StatementBegin
CREATE TRIGGER tasks_fts_insert AFTER INSERT ON tasks BEGIN
 INSERT INTO tasks_fts(rowid, title, prompt) VALUES (NEW.id, NEW.title, NEW.prompt);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER tasks_fts_delete AFTER DELETE ON tasks BEGIN
 INSERT INTO tasks_fts(tasks_fts, rowid, title, prompt) VALUES ('delete', OLD.id, OLD.title, OLD.prompt);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER tasks_fts_update AFTER UPDATE OF title, prompt ON tasks BEGIN
 INSERT INTO tasks_fts(tasks_fts, rowid, title, prompt) VALUES ('delete', OLD.id, OLD.title, OLD.prompt);
 INSERT INTO tasks_fts(rowid, title, prompt) VALUES (NEW.id, NEW.title, NEW.prompt);
END;
-- +goose StatementEnd

INSERT INTO tasks_fts(tasks_fts) VALUES ('rebuild');

CREATE TABLE schedules_new (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 project_id INTEGER NOT NULL REFERENCES projects (id),
 title TEXT NOT NULL,
 prompt TEXT NOT NULL,
 notes TEXT NOT NULL DEFAULT '',
 cron TEXT NOT NULL,
 tz TEXT NOT NULL,
 paused INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
 next_run_at TEXT,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')),
 updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')),
 connection_id INTEGER REFERENCES harness_connections(id),
 origin_session_id INTEGER REFERENCES session_identities(id),
 execution_config TEXT,
 created_by_user_id INTEGER NOT NULL DEFAULT 1 REFERENCES users(id),
 source_machine_id INTEGER REFERENCES machines(id),
 binding_id INTEGER REFERENCES project_bindings(id) ON DELETE SET NULL,
 workspace_pin TEXT CHECK (json_type(workspace_pin) = 'object')
);
INSERT INTO schedules_new(id,project_id,title,prompt,notes,cron,tz,paused,next_run_at,created_at,updated_at,
 connection_id,origin_session_id,execution_config,created_by_user_id,source_machine_id,binding_id,workspace_pin)
 SELECT id,project_id,title,prompt,notes,cron,tz,paused,next_run_at,created_at,updated_at,
 connection_id,origin_session_id,execution_config,created_by_user_id,source_machine_id,binding_id,workspace_pin FROM schedules;
UPDATE sqlite_sequence SET seq=(SELECT max(seq) FROM sqlite_sequence WHERE name IN ('schedules','schedules_new')) WHERE name='schedules_new';
INSERT INTO sqlite_sequence(name,seq) SELECT 'schedules_new',seq FROM sqlite_sequence WHERE name='schedules'
 AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='schedules_new');
DROP TABLE schedules;
ALTER TABLE schedules_new RENAME TO schedules;
CREATE INDEX schedules_due_idx ON schedules (next_run_at) WHERE NOT paused;
CREATE INDEX schedules_project_idx ON schedules (project_id);

COMMIT;
PRAGMA legacy_alter_table=OFF;
PRAGMA foreign_keys=ON;
