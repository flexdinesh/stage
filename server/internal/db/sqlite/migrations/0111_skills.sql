-- +goose Up
-- The shared skills in each person's library (ADR 0052). pack is the skill's
-- files at commit_sha; lists never read it.
CREATE TABLE skills (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name TEXT NOT NULL,
 description TEXT NOT NULL,
 repository TEXT NOT NULL,
 folder TEXT NOT NULL,
 branch TEXT NOT NULL,
 commit_sha TEXT NOT NULL,
 hash TEXT NOT NULL,
 files INTEGER NOT NULL CHECK (files >= 1),
 size INTEGER NOT NULL CHECK (size >= 0),
 updated_at TEXT NOT NULL,
 pack BLOB NOT NULL CHECK (length(pack) <= 10485760),
 UNIQUE (user_id, name)
);

-- Which machines use which of their owner's skills. id is higher each time a
-- skill is added to a machine. Removing a machine or giving it another owner
-- deletes its rows.
CREATE TABLE machine_skills (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 machine_id INTEGER NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
 skill_id INTEGER NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
 UNIQUE (machine_id, skill_id)
);
CREATE INDEX machine_skills_skill_idx ON machine_skills (skill_id);
