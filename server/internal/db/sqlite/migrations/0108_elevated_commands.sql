-- +goose Up
-- Commands a person approves to run on a machine (ADR 0048). What one
-- printed stays in memory. task_id is null for one run by hand. run_id names
-- the run on its machine. told: the task's session knows how it ended.
CREATE TABLE elevated_commands (
 id TEXT PRIMARY KEY NOT NULL,
 task_id INTEGER,
 attempt INTEGER,
 request_id TEXT NOT NULL,
 machine_id INTEGER NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
 account_id INTEGER,
 argv TEXT NOT NULL,
 root INTEGER NOT NULL CHECK (root IN (0,1)),
 dir TEXT NOT NULL,
 reason TEXT NOT NULL,
 user_name TEXT NOT NULL,
 state TEXT NOT NULL CHECK (state IN ('pending','running','succeeded','failed','denied','expired','stopped','lost')),
 run_id TEXT NOT NULL DEFAULT '',
 exit_code INTEGER,
 overtime INTEGER NOT NULL DEFAULT 0,
 told INTEGER NOT NULL DEFAULT 0,
 created_at TEXT NOT NULL,
 expires_at TEXT NOT NULL,
 started_at TEXT,
 ended_at TEXT,
 FOREIGN KEY (task_id,attempt) REFERENCES execution_attempts(task_id,attempt) ON DELETE CASCADE,
 UNIQUE (task_id,attempt,request_id),
 CHECK ((task_id IS NULL) = (attempt IS NULL)),
 CHECK ((ended_at IS NULL) = (state IN ('pending','running'))),
 CHECK (state <> 'running' OR run_id <> ''),
 CHECK (exit_code IS NULL OR state IN ('succeeded','failed'))
);
CREATE UNIQUE INDEX elevated_commands_open ON elevated_commands(task_id,attempt) WHERE state IN ('pending','running');
CREATE INDEX elevated_commands_machine ON elevated_commands(machine_id,created_at);

-- ask: each command needs the user's approval. off: none can be requested.
ALTER TABLE machines ADD COLUMN elevated TEXT NOT NULL DEFAULT 'ask' CHECK (elevated IN ('ask','off'));
