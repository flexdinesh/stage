-- +goose Up
-- Work details (ADR 0039): where a task's work lives (pull requests, branch,
-- commit, worktree, links), as an agent or a person recorded it. Optional and
-- latest wins. worktree_user_id is the account the worktree path is shown to
-- on a shared server.
CREATE TABLE task_work_details (
 task_id bigint PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 pull_requests jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(pull_requests) = 'array'),
 branch text,
 commit_sha text,
 worktree text,
 worktree_user_id bigint REFERENCES users(id),
 links jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(links) = 'array'),
 updated_at timestamptz NOT NULL,
 updated_by text NOT NULL CHECK (updated_by IN ('user', 'agent'))
);
