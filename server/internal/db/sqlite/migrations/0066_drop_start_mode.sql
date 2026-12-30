-- +goose Up
-- One run mode (ADR 0023), contract: run_by (0065) replaces start mode and
-- tree agent claims. Drop the start_mode columns and tree_agent_claims.
-- agent_claims.via_tree stays: a task claimed while its tree was run by
-- agent.
ALTER TABLE tasks DROP COLUMN start_mode;
ALTER TABLE task_trees DROP COLUMN start_mode;
DROP TABLE tree_agent_claims;
