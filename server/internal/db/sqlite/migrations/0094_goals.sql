-- +goose Up
-- Goals (ADR 0037): what a person wants done, ticked by hand, with one level
-- of checklist items. No harness, session or state. A new table, so the team,
-- visibility and private owner are on the row. done_by is who ticked it.
CREATE TABLE goals (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 visibility TEXT NOT NULL CHECK (visibility IN ('team', 'private')),
 owner_user_id INTEGER,
 project_id INTEGER,
 title TEXT NOT NULL CHECK (title <> ''),
 note TEXT NOT NULL DEFAULT '',
 done_at TEXT,
 done_by TEXT CHECK (done_by IN ('user', 'agent')),
 created_by_user_id INTEGER NOT NULL DEFAULT 1 REFERENCES users(id),
 attribution TEXT,
 created_at TEXT NOT NULL DEFAULT (stage_now()),
 updated_at TEXT NOT NULL DEFAULT (stage_now()),
 CHECK ((visibility = 'private') = (owner_user_id IS NOT NULL)),
 CHECK ((done_at IS NULL) = (done_by IS NULL)),
 FOREIGN KEY (team_id, owner_user_id) REFERENCES team_memberships(team_id, user_id),
 FOREIGN KEY (team_id, project_id) REFERENCES project_scopes(team_id, project_id)
);
CREATE INDEX goals_team_idx ON goals (team_id, project_id);
CREATE INDEX goals_project_idx ON goals (project_id);

CREATE TABLE goal_items (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 goal_id INTEGER NOT NULL REFERENCES goals(id) ON DELETE CASCADE,
 title TEXT NOT NULL CHECK (title <> ''),
 done_at TEXT,
 done_by TEXT CHECK (done_by IN ('user', 'agent')),
 CHECK ((done_at IS NULL) = (done_by IS NULL))
);
CREATE INDEX goal_items_goal_idx ON goal_items (goal_id);
