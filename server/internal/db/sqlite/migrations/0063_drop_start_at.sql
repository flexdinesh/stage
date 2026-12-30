-- +goose Up
-- One-shot starts were removed (ADR 0020). A task a cron fire spawned and
-- never launched keeps launching: the scheduler finds it by its started run
-- (launch_attempt 0), not its start time. Every other backlog task with a
-- start time gets a journal event, then the start columns go. Rebuild tasks
-- following 0035 (the start pair is a table CHECK) and restore task search.
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
PRAGMA legacy_alter_table=ON;
BEGIN;

-- A task event in its journal, as Go writes one (task_event, the task's tree,
-- session and attempt; default user, no source machine).
INSERT INTO journal_entries(kind, task_id, tree_id, source_session_id, attempt, event_type, text)
SELECT 'event', id, tree_id, session_id, launch_attempt, 'task_event',
  'One-shot starts were removed: this task no longer starts at ' || replace(substr(start_at, 1, 16), 'T', ' ') || ' UTC. Start it manually.'
FROM tasks WHERE start_at IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM schedule_runs r WHERE r.task_id = tasks.id AND r.outcome = 'started')
ORDER BY id;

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
 answered_revision INTEGER
);
INSERT INTO tasks_new(id,project_id,title,prompt,state,launch_attempt,last_error,launched_at,finished_at,
 created_at,updated_at,launch_request_id,schedule_id,tree_id,start_mode,adopted,ready_at,archived_at,
 recorded_work,acceptance_revision,acceptance_id,scheduled_hold,connection_id,session_id,origin_session_id,execution_config,
 created_by_user_id,source_machine_id,binding_id,workspace_pin,state_revision,answered_revision)
 SELECT id,project_id,title,prompt,state,launch_attempt,last_error,launched_at,finished_at,
 created_at,updated_at,launch_request_id,schedule_id,tree_id,start_mode,adopted,ready_at,archived_at,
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

COMMIT;
PRAGMA legacy_alter_table=OFF;
PRAGMA foreign_keys=ON;
