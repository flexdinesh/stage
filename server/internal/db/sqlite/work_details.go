package sqlite

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type workDetails struct{ *runner }

func (t *tx) WorkDetails() store.WorkDetailsRows { return workDetails{t.r} }

// workDetailsRow is a task's work details with its task.
type workDetailsRow struct {
	task int64
	d    store.WorkDetails
}

func (r workDetails) For(ctx context.Context, ids []int64) (map[int64]store.WorkDetails, error) {
	out := map[int64]store.WorkDetails{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.Query(ctx, `SELECT task_id,pull_requests,branch,commit_sha,worktree,worktree_user_id,links,updated_at,updated_by
 FROM task_work_details WHERE task_id IN (SELECT value FROM json_each($1))`, jsonArray(ids))
	if err != nil {
		return nil, err
	}
	list, err := collectRows(rows, func(row rowScanner) (workDetailsRow, error) {
		var v workDetailsRow
		return v, row.Scan(&v.task, &v.d.PullRequests, &v.d.Branch, &v.d.Commit, &v.d.Worktree, &v.d.WorktreeUserID, &v.d.Links, &v.d.UpdatedAt, &v.d.UpdatedBy)
	})
	for _, v := range list {
		out[v.task] = v.d
	}
	return out, err
}

func (r workDetails) Put(ctx context.Context, id int64, d store.WorkDetails) error {
	_, err := r.Exec(ctx, `INSERT INTO task_work_details(task_id,pull_requests,branch,commit_sha,worktree,worktree_user_id,links,updated_at,updated_by)
 VALUES($1,$2,$3,$4,$5,$6,$7,`+nowSQL+`,$8)
 ON CONFLICT (task_id) DO UPDATE SET pull_requests=excluded.pull_requests,branch=excluded.branch,commit_sha=excluded.commit_sha,
 worktree=excluded.worktree,worktree_user_id=excluded.worktree_user_id,links=excluded.links,updated_at=excluded.updated_at,updated_by=excluded.updated_by`,
		id, jsonArray(d.PullRequests), d.Branch, d.Commit, d.Worktree, d.WorktreeUserID, jsonArray(d.Links), d.UpdatedBy)
	return err
}
