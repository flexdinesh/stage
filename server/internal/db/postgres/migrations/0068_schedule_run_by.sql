-- +goose Up
-- Schedules run by Stage or agent (ADR 0024), expand only: schedules.run_by
-- (default stage: every existing schedule keeps launching what it spawns)
-- and the run outcome ready (a fire that spawned a task for an agent to
-- pick up, launching nothing).
ALTER TABLE schedules ADD COLUMN run_by text NOT NULL DEFAULT 'stage' CHECK (run_by IN ('stage', 'agent'));
ALTER TABLE schedule_runs DROP CONSTRAINT schedule_runs_outcome_check;
ALTER TABLE schedule_runs ADD CONSTRAINT schedule_runs_outcome_check
  CHECK (outcome IN ('started', 'ready', 'skipped', 'missed', 'manual'));
