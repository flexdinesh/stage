-- +goose Up
-- Self-reports (ADR 0016 "Self-report"): a report from the task's own
-- current session records the outcome without taking the session over.
-- Its claim row ends at once (reported) and is flagged self_report, so it
-- never reads as the task's agentRun. execution_id is the session's
-- execution when it reported: observations of that execution change
-- nothing; a later execution moves the task as usual. Expand only: new
-- columns with defaults, no backfill (existing claims are takeovers).
ALTER TABLE agent_claims ADD COLUMN self_report boolean NOT NULL DEFAULT false;
ALTER TABLE agent_claims ADD COLUMN execution_id text;
