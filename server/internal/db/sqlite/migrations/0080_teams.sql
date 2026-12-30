-- +goose Up
-- Teams v1 expansion (docs/adr/0033-teams-v1.md, docs/storage.md "Teams").
-- users.role stays the instance role. Migration 0081 (a Go backfill) seeds
-- the default team and its memberships.
CREATE TABLE teams (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL CHECK (name <> ''),
 created_at TEXT NOT NULL
);

-- The installation's default team: the durable key every pre-Teams record
-- migrates into. reconciled_at marks the one-time Teams reconciliation.
CREATE TABLE installation_teams (
 id INTEGER PRIMARY KEY CHECK (id = 1) REFERENCES installation_access(id),
 default_team_id INTEGER NOT NULL UNIQUE REFERENCES teams(id),
 reconciled_at TEXT
);

CREATE TABLE team_memberships (
 team_id INTEGER NOT NULL REFERENCES teams(id),
 user_id INTEGER NOT NULL REFERENCES users(id),
 role TEXT NOT NULL CHECK (role IN ('admin', 'member')),
 status TEXT NOT NULL CHECK (status IN ('active', 'removed')),
 generation INTEGER NOT NULL DEFAULT 1 CHECK (generation > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 PRIMARY KEY (team_id, user_id)
);
CREATE INDEX team_memberships_user ON team_memberships(user_id);

-- Invitation scope: a team and team role, set together, only on invitations.
-- invitee_user_id names a known account; target_user_id stays reset-only.
ALTER TABLE auth_grants ADD COLUMN team_id INTEGER REFERENCES teams(id);
ALTER TABLE auth_grants ADD COLUMN team_role TEXT CHECK (team_role IN ('admin', 'member'));
ALTER TABLE auth_grants ADD COLUMN invitee_user_id INTEGER REFERENCES users(id) CHECK (
 (team_id IS NULL) = (team_role IS NULL) AND
 (team_id IS NULL OR purpose = 'invite') AND
 (invitee_user_id IS NULL OR team_id IS NOT NULL)
);
DROP INDEX auth_grants_open_invite;
CREATE UNIQUE INDEX auth_grants_open_team_invite ON auth_grants(team_id, email_key)
 WHERE purpose = 'invite' AND team_id IS NOT NULL AND consumed_at IS NULL AND revoked_at IS NULL;
CREATE UNIQUE INDEX auth_grants_open_unscoped_invite ON auth_grants(email_key)
 WHERE purpose = 'invite' AND team_id IS NULL AND consumed_at IS NULL AND revoked_at IS NULL;

-- Agent credentials bound to one team membership generation (#892).
ALTER TABLE auth_sessions ADD COLUMN team_id INTEGER REFERENCES teams(id);
ALTER TABLE auth_sessions ADD COLUMN membership_generation INTEGER CHECK (
 (team_id IS NULL) = (membership_generation IS NULL) AND
 (team_id IS NULL OR audience = 'agent') AND
 (membership_generation IS NULL OR membership_generation > 0)
);
CREATE INDEX auth_sessions_team_user ON auth_sessions(team_id, user_id) WHERE team_id IS NOT NULL;
