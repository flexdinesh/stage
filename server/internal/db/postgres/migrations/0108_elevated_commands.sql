-- +goose Up
-- Commands a person approves to run on a machine (ADR 0048). What one
-- printed stays in memory. task_id is null for one run by hand. run_id names
-- the run on its machine. told: the task's session knows how it ended.
CREATE TABLE elevated_commands (
 id text PRIMARY KEY NOT NULL,
 task_id bigint,
 attempt integer,
 request_id text NOT NULL,
 machine_id bigint NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
 account_id bigint,
 argv text NOT NULL,
 root boolean NOT NULL,
 dir text NOT NULL,
 reason text NOT NULL,
 user_name text NOT NULL,
 state text NOT NULL CHECK (state IN ('pending','running','succeeded','failed','denied','expired','stopped','lost')),
 run_id text NOT NULL DEFAULT '',
 exit_code integer,
 overtime boolean NOT NULL DEFAULT FALSE,
 told boolean NOT NULL DEFAULT FALSE,
 created_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL,
 started_at timestamptz,
 ended_at timestamptz,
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
ALTER TABLE machines ADD COLUMN elevated text NOT NULL DEFAULT 'ask' CHECK (elevated IN ('ask','off'));
