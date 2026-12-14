-- +goose Up
-- Run stop requests and opaque run handles (#900, docs/storage.md "Run
-- stop"). run_handle is a random opaque handle a machine owner stops a run
-- by without learning its task. stop_state follows a persisted stop
-- request (stop_disposition 'stop'): pending until an adapter acknowledged
-- it, unsupported or failed when it could not, stopped once a terminal
-- observation of the same attempt arrived. stop_error_code is a closed
-- code, never harness text. NULL on every existing row.
ALTER TABLE execution_attempts ADD COLUMN run_handle text;
CREATE UNIQUE INDEX execution_attempts_run_handle ON execution_attempts(run_handle) WHERE run_handle IS NOT NULL;
ALTER TABLE execution_attempts ADD COLUMN stop_state text CHECK (stop_state IN ('pending', 'acknowledged', 'unsupported', 'failed', 'stopped'));
ALTER TABLE execution_attempts ADD COLUMN stop_error_code text;
ALTER TABLE execution_attempts ADD COLUMN stop_updated_at timestamptz;
