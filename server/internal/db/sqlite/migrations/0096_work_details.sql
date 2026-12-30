-- +goose Up
-- Work details (ADR 0039): where a task's work lives (pull requests, branch,
-- commit, worktree, links), as an agent or a person recorded it. Optional and
-- latest wins. worktree_user_id is the account the worktree path is shown to
-- on a shared server.
CREATE TABLE task_work_details (
 task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 pull_requests TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(pull_requests) AND json_type(pull_requests) = 'array'),
 branch TEXT,
 commit_sha TEXT,
 worktree TEXT,
 worktree_user_id INTEGER REFERENCES users(id),
 links TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(links) AND json_type(links) = 'array'),
 updated_at TEXT NOT NULL,
 updated_by TEXT NOT NULL CHECK (updated_by IN ('user', 'agent'))
);
