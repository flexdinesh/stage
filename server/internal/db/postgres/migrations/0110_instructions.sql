-- +goose Up
-- The shared instructions text of each person's agents (ADR 0052).
CREATE TABLE instructions (
 user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 text text NOT NULL,
 revision bigint NOT NULL DEFAULT 1 CHECK (revision >= 1),
 updated_at timestamptz NOT NULL
);

-- Which machines use their owner's text, and what each adds at its end. No
-- row: off. Removing a machine or giving it another owner deletes its row.
CREATE TABLE machine_instructions (
 machine_id bigint PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
 enabled boolean NOT NULL DEFAULT FALSE,
 extra text NOT NULL DEFAULT ''
);
