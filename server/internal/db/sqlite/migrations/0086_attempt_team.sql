-- +goose Up
-- The team a run attempt was authorized in (#898, docs/storage.md "Start
-- authorization"). Written at claim with initiator_user_id and
-- initiator_kind on Teams v1 servers; NULL is a legacy unknown, never
-- inferred.
ALTER TABLE execution_attempts ADD COLUMN team_id INTEGER REFERENCES teams(id);
