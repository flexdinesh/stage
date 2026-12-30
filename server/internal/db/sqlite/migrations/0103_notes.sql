-- +goose Up
-- Notes (ADR 0043): markdown that people and agents keep, for a project, a
-- task or neither. No harness, session or state. Team, visibility and private
-- owner are on the row. revision counts changes to the title, text, project
-- and task; updated_by made the last one. 0104 fills it from goals.
CREATE TABLE notes (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 visibility TEXT NOT NULL CHECK (visibility IN ('team', 'private')),
 owner_user_id INTEGER,
 project_id INTEGER,
 task_id INTEGER REFERENCES tasks(id) ON DELETE SET NULL,
 title TEXT NOT NULL CHECK (title <> ''),
 body TEXT NOT NULL DEFAULT '',
 pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
 archived_at TEXT,
 revision INTEGER NOT NULL DEFAULT 1,
 updated_by TEXT NOT NULL DEFAULT 'user' CHECK (updated_by IN ('user', 'agent')),
 created_by_user_id INTEGER NOT NULL DEFAULT 1 REFERENCES users(id),
 attribution TEXT,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')),
 updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000Z', 'now')),
 CHECK ((visibility = 'private') = (owner_user_id IS NOT NULL)),
 FOREIGN KEY (team_id, owner_user_id) REFERENCES team_memberships(team_id, user_id),
 FOREIGN KEY (team_id, project_id) REFERENCES project_scopes(team_id, project_id)
);
CREATE INDEX notes_team_idx ON notes (team_id, project_id);
CREATE INDEX notes_project_idx ON notes (project_id);
CREATE INDEX notes_task_idx ON notes (task_id) WHERE task_id IS NOT NULL;
