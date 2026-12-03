-- +goose Up
-- Claim replaces session adoption (ADR 0020): an adopted task becomes an
-- ordinary task with its session history, journal and acceptance kept
-- (its prompt stays empty). Adoption counted as recorded work, so keep the
-- marker before the column goes. No code reads tasks.adopted any more.
UPDATE tasks SET recorded_work = true WHERE adopted;
ALTER TABLE tasks DROP COLUMN adopted;
