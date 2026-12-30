-- +goose Up
-- Exclusive claims (ADR 0025): a claim holds its task for its session;
-- another session's claim is refused (409 claim_held) until it is
-- reported or released. Claims opened before this migration were shared.
ALTER TABLE agent_claims ADD COLUMN exclusive boolean NOT NULL DEFAULT false;
