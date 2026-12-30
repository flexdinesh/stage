-- +goose Up
-- A task or schedule may name no harness connection (ADR 0019): backlog
-- for whichever agent picks it up. Expand only: connection_id becomes
-- nullable with no default.
ALTER TABLE tasks ALTER COLUMN connection_id DROP NOT NULL, ALTER COLUMN connection_id DROP DEFAULT;
ALTER TABLE schedules ALTER COLUMN connection_id DROP NOT NULL, ALTER COLUMN connection_id DROP DEFAULT;
