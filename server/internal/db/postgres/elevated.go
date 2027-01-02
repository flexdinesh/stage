//go:build postgres

package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type elevatedCommands struct{ *runner }

func (t *tx) ElevatedCommands() store.ElevatedCommands { return elevatedCommands{t.r} }

const elevatedSelect = `SELECT id,task_id,COALESCE(attempt,0),request_id,machine_id,
 (SELECT label FROM machines m WHERE m.id=machine_id),account_id,argv,root,dir,reason,user_name,state,
 run_id,exit_code,overtime,told,created_at,expires_at,started_at,ended_at FROM elevated_commands `

func (s elevatedCommands) list(ctx context.Context, where string, args ...any) ([]store.Elevated, error) {
	rows, err := s.Query(ctx, elevatedSelect+where, args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.Elevated, error) {
		var e store.Elevated
		var argv string
		err := row.Scan(&e.ID, &e.TaskID, &e.Attempt, &e.RequestID, &e.MachineID, &e.MachineLabel, &e.AccountID, &argv, &e.Root, &e.Dir, &e.Reason, &e.User, &e.State,
			&e.RunID, &e.ExitCode, &e.Overtime, &e.Told, &e.Created, &e.Expires, &e.Started, &e.Ended)
		if err == nil {
			err = json.Unmarshal([]byte(argv), &e.Argv)
		}
		return e, err
	})
}

func (s elevatedCommands) Get(ctx context.Context, id string) (store.Elevated, error) {
	es, err := s.list(ctx, `WHERE id=$1`, id)
	if err == nil && len(es) == 0 {
		err = store.ErrNotFound
	}
	if err != nil {
		return store.Elevated{}, err
	}
	return es[0], nil
}

func (s elevatedCommands) Open(ctx context.Context) ([]store.Elevated, error) {
	return s.list(ctx, `WHERE state IN ('pending','running') OR (task_id IS NOT NULL AND NOT told) ORDER BY created_at`)
}

func (s elevatedCommands) ForAttempt(ctx context.Context, taskID int64, attempt int) ([]store.Elevated, error) {
	return s.list(ctx, `WHERE task_id=$1 AND attempt=$2 ORDER BY created_at DESC`, taskID, attempt)
}

func (s elevatedCommands) ForMachine(ctx context.Context, machineID int64, account *int64, limit int) ([]store.Elevated, error) {
	return s.list(ctx, `WHERE machine_id=$1 AND ($2::bigint IS NULL OR account_id=$2 OR EXISTS (SELECT 1 FROM execution_attempts a
 WHERE a.task_id=elevated_commands.task_id AND a.attempt=elevated_commands.attempt AND a.initiator_user_id=$2)) ORDER BY created_at DESC LIMIT $3`, machineID, account, limit)
}

func (s elevatedCommands) Insert(ctx context.Context, e store.Elevated) error {
	argv, err := json.Marshal(e.Argv)
	if err != nil {
		return err
	}
	var attempt *int
	if e.TaskID != nil {
		attempt = &e.Attempt
	}
	_, err = s.Exec(ctx, `INSERT INTO elevated_commands(id,task_id,attempt,request_id,machine_id,account_id,argv,root,dir,reason,user_name,state,created_at,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, e.ID, e.TaskID, attempt, e.RequestID, e.MachineID, e.AccountID, string(argv), e.Root, e.Dir, e.Reason, e.User, e.State, e.Created, e.Expires)
	return err
}

func (s elevatedCommands) Advance(ctx context.Context, before, after store.Elevated) (bool, error) {
	tag, err := s.Exec(ctx, `UPDATE elevated_commands SET state=$1,run_id=$2,account_id=$3,exit_code=$4,overtime=$5,told=$6,started_at=$7,ended_at=$8
 WHERE id=$9 AND state=$10 AND run_id=$11`, after.State, after.RunID, after.AccountID, after.ExitCode, after.Overtime, after.Told, after.Started, after.Ended,
		before.ID, before.State, before.RunID)
	return err == nil && tag.RowsAffected() == 1, err
}

func (s elevatedCommands) Prune(ctx context.Context, at time.Time) error {
	_, err := s.Exec(ctx, `DELETE FROM elevated_commands WHERE ended_at<$1`, at)
	return err
}
