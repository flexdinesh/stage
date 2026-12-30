-- +goose Up
-- Discard a run (ADR 0029): a person moves a task that ran back to backlog
-- and Stage stops following its session. run_discarded_at records when; while
-- set the task is held: Stage launches none of it on its own and it never
-- reads ready, until a transition out of backlog (Start, a claim) clears it.
-- Expand only: a nullable column, no backfill.
ALTER TABLE tasks ADD COLUMN run_discarded_at timestamptz;
