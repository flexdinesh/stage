-- +goose Up
-- Agent questions (ADR 0016 "Agent questions"): an agent working a claimed
-- task asks the user through Stage (a report with state needs_input). One
-- pending question per task (answered_at and closed_at NULL). claim_id is
-- the claim it was asked under; a report or release of that claim closes a
-- pending question (close_reason). note_id and answer_note_id are the task
-- notes that record the question and the answer. request_id and digest
-- make an ask replayable. Expand only: a new table, no backfill.
CREATE TABLE agent_questions (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
 claim_id INTEGER NOT NULL REFERENCES agent_claims(id) ON DELETE CASCADE,
 request_id TEXT NOT NULL,
 digest TEXT NOT NULL,
 question TEXT NOT NULL,
 options TEXT NOT NULL DEFAULT '[]',
 asked_by TEXT NOT NULL CHECK (asked_by IN ('agent', 'user')),
 asked_at TEXT NOT NULL DEFAULT (stage_now()),
 note_id INTEGER REFERENCES journal_entries(id) ON DELETE SET NULL,
 answer TEXT,
 answered_by TEXT CHECK (answered_by IN ('agent', 'user')),
 answered_at TEXT,
 answer_note_id INTEGER REFERENCES journal_entries(id) ON DELETE SET NULL,
 closed_at TEXT,
 close_reason TEXT CHECK (close_reason IN ('reported', 'released'))
);
CREATE UNIQUE INDEX agent_questions_request_idx ON agent_questions(task_id, request_id);
CREATE UNIQUE INDEX agent_questions_pending_idx ON agent_questions(task_id) WHERE answered_at IS NULL AND closed_at IS NULL;
CREATE INDEX agent_questions_claim_idx ON agent_questions(claim_id, id);
