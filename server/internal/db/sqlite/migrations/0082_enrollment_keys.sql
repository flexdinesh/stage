-- +goose Up
-- Enrollment keys (ADR 0034): reusable credentials that join unattended
-- workers (an init script, a container's start command). Only the secret's
-- SHA-256 is stored. expires_at NULL never expires; max_uses NULL is
-- unlimited, and uses counts the machines a key added (a re-join of a known
-- machine is free). update_policy '' keeps the default for the machines it
-- adds. A revoked key's row is deleted.
CREATE TABLE enrollment_keys (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 secret_hash BLOB NOT NULL CHECK(length(secret_hash)=32),
 label TEXT NOT NULL DEFAULT '',
 created_by_user_id INTEGER NOT NULL REFERENCES users(id),
 created_at TEXT NOT NULL DEFAULT(stage_now()),
 expires_at TEXT,
 max_uses INTEGER CHECK(max_uses IS NULL OR max_uses>0),
 uses INTEGER NOT NULL DEFAULT 0 CHECK(uses>=0),
 update_policy TEXT NOT NULL DEFAULT '' CHECK(update_policy IN ('', 'off', 'notify', 'auto')),
 last_used_at TEXT
);
