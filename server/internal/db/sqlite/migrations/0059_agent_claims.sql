-- +goose Up
-- Agent-run tasks and trees (ADR 0016): an agent (or a person, for
-- "Finished elsewhere") claims a task and reports its outcome instead of
-- Stage launching and observing a session. One open claim per task and
-- per tree (ended_at NULL). launch_attempt is the task's attempt when
-- claimed: a later launch ends the claim's effect. A claim taken over from
-- a Stage-launched session (took_over) stops that session's observations
-- from changing the task for that attempt. report_request_id and
-- report_digest make a report replayable.
CREATE TABLE agent_claims (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
 launch_attempt INTEGER NOT NULL,
 session_id INTEGER REFERENCES session_identities(id),
 actor TEXT NOT NULL CHECK (actor IN ('agent', 'user')),
 via_tree INTEGER NOT NULL DEFAULT 0,
 took_over INTEGER NOT NULL DEFAULT 0,
 claimed_at TEXT NOT NULL DEFAULT (stage_now()),
 reported_at TEXT NOT NULL DEFAULT (stage_now()),
 ended_at TEXT,
 end_reason TEXT CHECK (end_reason IN ('reported', 'released')),
 report_request_id TEXT,
 report_digest TEXT
);
CREATE UNIQUE INDEX agent_claims_open_task_idx ON agent_claims(task_id) WHERE ended_at IS NULL;
CREATE INDEX agent_claims_task_idx ON agent_claims(task_id, id);

CREATE TABLE tree_agent_claims (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 tree_id INTEGER NOT NULL REFERENCES task_trees(id) ON DELETE CASCADE,
 session_id INTEGER REFERENCES session_identities(id),
 actor TEXT NOT NULL CHECK (actor IN ('agent', 'user')),
 claimed_at TEXT NOT NULL DEFAULT (stage_now()),
 ended_at TEXT,
 end_reason TEXT CHECK (end_reason IN ('released'))
);
CREATE UNIQUE INDEX tree_agent_claims_open_tree_idx ON tree_agent_claims(tree_id) WHERE ended_at IS NULL;
CREATE INDEX tree_agent_claims_tree_idx ON tree_agent_claims(tree_id, id);
