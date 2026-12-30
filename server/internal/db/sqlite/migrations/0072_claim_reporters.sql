-- +goose Up
-- Reporters and claim sessions (ADR 0016 "Reporters, sessions and
-- evidence"): a claim records a free-form reporter (label, harness name,
-- session URL) beside its caller session, so Stage shows who works a task
-- even when the agent's harness has no Stage connection. Stage verifies
-- none of it. agent_claim_sessions lists the other sessions working an open
-- claim (attached, e.g. subagents, or a claim or report from someone not yet
-- listed): one row per caller session, or per reporter when none is named.
-- Expand only: new columns with defaults and a new table, no backfill.
ALTER TABLE agent_claims ADD COLUMN reporter_label TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_claims ADD COLUMN reporter_harness TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_claims ADD COLUMN reporter_url TEXT NOT NULL DEFAULT '';
CREATE TABLE agent_claim_sessions (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 claim_id INTEGER NOT NULL REFERENCES agent_claims(id) ON DELETE CASCADE,
 session_id INTEGER REFERENCES session_identities(id),
 label TEXT NOT NULL DEFAULT '',
 harness TEXT NOT NULL DEFAULT '',
 url TEXT NOT NULL DEFAULT '',
 actor TEXT NOT NULL CHECK (actor IN ('agent', 'user')),
 attached_at TEXT NOT NULL DEFAULT (stage_now())
);
CREATE UNIQUE INDEX agent_claim_sessions_session_idx ON agent_claim_sessions(claim_id, session_id) WHERE session_id IS NOT NULL;
CREATE INDEX agent_claim_sessions_claim_idx ON agent_claim_sessions(claim_id, id);
CREATE INDEX agent_claim_sessions_by_session_idx ON agent_claim_sessions(session_id) WHERE session_id IS NOT NULL;
