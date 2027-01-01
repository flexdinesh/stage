-- +goose Up
-- Opaque identifiers only. A spent dispatch and its receiver receipt share
-- the request row so neither can outlive its replay fence.
CREATE TABLE secret_uses (
 task_id bigint NOT NULL,
 attempt integer NOT NULL,
 binding text NOT NULL,
 request_id text NOT NULL,
 ref text PRIMARY KEY NOT NULL,
 revision text NOT NULL,
 deferred boolean NOT NULL,
 decision text NOT NULL,
 proposal text,
 approval text,
 expires_at timestamptz NOT NULL,
 state text NOT NULL CHECK (state IN ('pending_input','ready','pending_approval','denied','expired','running','succeeded','failed','unknown')),
 execution_id text UNIQUE,
 received boolean NOT NULL DEFAULT FALSE,
 FOREIGN KEY (task_id,attempt) REFERENCES execution_attempts(task_id,attempt) ON DELETE CASCADE,
 UNIQUE(task_id,attempt,binding,request_id),
 CHECK ((proposal IS NULL) = (approval IS NULL)),
 CHECK (proposal IS NULL OR (deferred AND proposal <> revision)),
 CHECK (state <> 'ready' OR (deferred AND proposal IS NULL)),
 CHECK (state <> 'pending_approval' OR proposal IS NOT NULL),
 CHECK ((execution_id IS NOT NULL) = (state IN ('running','succeeded','failed','unknown'))),
 CHECK (execution_id IS NULL OR NOT deferred OR proposal IS NOT NULL),
 CHECK (NOT received OR execution_id IS NOT NULL),
 CHECK (received OR state NOT IN ('succeeded','failed'))
);
CREATE UNIQUE INDEX secret_uses_open ON secret_uses(task_id,attempt)
 WHERE state IN ('pending_input','ready','pending_approval','running');
