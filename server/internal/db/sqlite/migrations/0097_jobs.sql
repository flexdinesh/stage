-- +goose Up
-- Queue (ADR 0004): one-shot background jobs, enqueued in the transaction of
-- the change they follow. args holds ids only. attempt counts claims, and
-- max_attempts 0 leaves the limit to the job's handler. A job past expires_at
-- is dropped instead of run.
CREATE TABLE jobs (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 kind TEXT NOT NULL,
 args TEXT NOT NULL CHECK (json_valid(args)),
 unique_key TEXT,
 state TEXT NOT NULL CHECK (state IN ('available', 'running', 'done', 'discarded')),
 attempt INTEGER NOT NULL DEFAULT 0,
 max_attempts INTEGER NOT NULL DEFAULT 0,
 run_at TEXT NOT NULL,
 expires_at TEXT,
 lease_until TEXT,
 last_error TEXT,
 created_at TEXT NOT NULL,
 finished_at TEXT,
 CHECK ((state = 'running') = (lease_until IS NOT NULL)),
 CHECK ((state IN ('done', 'discarded')) = (finished_at IS NOT NULL))
);
CREATE INDEX jobs_due ON jobs(state, run_at, id);
CREATE INDEX jobs_finished ON jobs(finished_at) WHERE finished_at IS NOT NULL;
CREATE UNIQUE INDEX jobs_live_key ON jobs(kind, unique_key) WHERE unique_key IS NOT NULL AND state IN ('available', 'running');
