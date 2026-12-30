//go:build postgres

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type jobs struct{ *runner }

func (t *tx) Jobs() store.Jobs { return jobs{t.r} }

func (r jobs) Enqueue(ctx context.Context, now time.Time, j store.NewJob) (int64, bool, error) {
	// A conflicting job can end between the insert and the read; try again.
	for range 3 {
		var id int64
		err := notFound(r.QueryRow(ctx, `INSERT INTO jobs(kind,args,unique_key,state,max_attempts,run_at,expires_at,created_at,machine_id)
VALUES($1,$2,NULLIF($3,''),'available',$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING RETURNING id`,
			j.Kind, string(j.Args), j.UniqueKey, j.MaxAttempts, j.RunAt, j.ExpiresAt, now, j.MachineID).Scan(&id))
		if err == nil {
			return id, true, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return 0, false, err
		}
		err = notFound(r.QueryRow(ctx, `SELECT id FROM jobs WHERE kind=$1 AND unique_key=$2 AND state IN ('available','running')`,
			j.Kind, j.UniqueKey).Scan(&id))
		if err == nil || !errors.Is(err, store.ErrNotFound) {
			return id, false, err
		}
	}
	return 0, false, errors.New("enqueue " + j.Kind + ": its unique key keeps changing hands")
}

const jobColumns = `j.id, j.kind, j.args, j.attempt, j.max_attempts, j.run_at, j.expires_at, j.created_at, j.last_error`

func scanJob(row rowScanner) (store.Job, error) {
	var j store.Job
	err := row.Scan(&j.ID, &j.Kind, &j.Args, &j.Attempt, &j.MaxAttempts, &j.RunAt, &j.ExpiresAt, &j.CreatedAt, &j.LastError)
	return j, err
}

// Claim materializes the due rows so the locking select runs once and never
// takes more than n.
func (r jobs) Claim(ctx context.Context, now time.Time, kinds []string, machines []int64, n int, lease time.Duration) ([]store.Job, error) {
	rows, err := r.Query(ctx, `WITH due AS MATERIALIZED (
  SELECT id FROM jobs WHERE kind = ANY($1) AND (machine_id IS NULL OR machine_id = ANY($5))
    AND (state='available' AND run_at<=$2 OR state='running' AND lease_until<=$2)
  ORDER BY run_at, id LIMIT $4 FOR UPDATE SKIP LOCKED)
UPDATE jobs j SET state='running', attempt=j.attempt+1, lease_until=$3 FROM due WHERE j.id=due.id
RETURNING `+jobColumns, kinds, now, now.Add(lease), n, machines)
	if err != nil {
		return nil, err
	}
	out, err := collectRows(rows, scanJob)
	store.SortJobs(out)
	return out, err
}

func (r jobs) NextDue(ctx context.Context, kinds []string, machines []int64) (*time.Time, error) {
	return rowTo[*time.Time](r.QueryRow(ctx, `SELECT min(CASE state WHEN 'running' THEN lease_until ELSE run_at END) FROM jobs
WHERE state IN ('available','running') AND kind = ANY($1) AND (machine_id IS NULL OR machine_id = ANY($2))`, kinds, machines))
}

// end runs an update of the job only while attempt still holds it.
func (r jobs) end(ctx context.Context, set string, id int64, attempt int, args ...any) error {
	res, err := r.Exec(ctx, `UPDATE jobs SET lease_until=NULL, `+set+` WHERE id=$1 AND attempt=$2 AND state='running'`,
		append([]any{id, attempt}, args...)...)
	if err == nil && res.RowsAffected() == 0 {
		return store.ErrJobLost
	}
	return err
}

func (r jobs) Complete(ctx context.Context, now time.Time, id int64, attempt int) error {
	return r.end(ctx, `state='done', finished_at=$3`, id, attempt, now)
}

func (r jobs) Fail(ctx context.Context, now time.Time, id int64, attempt int, cause string, retryAt time.Time) error {
	if retryAt.IsZero() {
		return r.end(ctx, `state='discarded', last_error=$3, finished_at=$4`, id, attempt, cause, now)
	}
	return r.end(ctx, `state='available', last_error=$3, run_at=$4`, id, attempt, cause, retryAt)
}

func (r jobs) Release(ctx context.Context, id int64, attempt int, runAt time.Time) error {
	return r.end(ctx, `state='available', attempt=attempt-1, run_at=$3`, id, attempt, runAt)
}

func (r jobs) Prune(ctx context.Context, before time.Time) (int, error) {
	res, err := r.Exec(ctx, `DELETE FROM jobs WHERE finished_at < $1`, before)
	return int(res.RowsAffected()), err
}
