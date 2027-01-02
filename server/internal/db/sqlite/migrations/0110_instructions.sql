-- +goose Up
-- The shared instructions text of each person's agents (ADR 0052).
CREATE TABLE instructions (
 user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 text TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
 updated_at TEXT NOT NULL
);

-- Which machines use their owner's text, and what each adds at its end. No
-- row: off. Removing a machine or giving it another owner deletes its row.
CREATE TABLE machine_instructions (
 machine_id INTEGER PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
 enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0,1)),
 extra TEXT NOT NULL DEFAULT ''
);
