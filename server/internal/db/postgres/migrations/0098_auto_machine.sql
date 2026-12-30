-- +goose Up
-- tasks.auto_machine: Stage picks the task's machine when it starts (ADR 0040).
-- connection_id and workspace_pin stay set: where it was planned, then where it
-- was placed. machines.run_limit holds back Auto starts at that many runs (NULL:
-- no limit); it never holds back a task pinned to the machine.
ALTER TABLE tasks ADD COLUMN auto_machine boolean NOT NULL DEFAULT false;
ALTER TABLE machines ADD COLUMN run_limit integer CHECK (run_limit > 0);
