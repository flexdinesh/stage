//go:build postgres

package postgres

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/google/uuid"
)

type secretUses struct{ *runner }

func (t *tx) SecretUses() store.SecretUses { return secretUses{t.r} }

func (s secretUses) ForAttempt(ctx context.Context, taskID int64, attempt int) ([]store.SecretUse, error) {
	rows, err := s.Query(ctx, `SELECT binding, request_id, ref, revision, decision, deferred, proposal, approval,
 expires_at, state, execution_id, received FROM secret_uses WHERE task_id=$1 AND attempt=$2`, taskID, attempt)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.SecretUse, error) {
		r := store.SecretUse{TaskID: taskID, Attempt: attempt}
		err := row.Scan(&r.Binding, &r.RequestID, &r.Ref, &r.Revision, &r.Decision, &r.Deferred, &r.Proposal, &r.Approval,
			&r.Expires, &r.State, &r.ExecutionID, &r.Received)
		return r, err
	})
}

func (s secretUses) Insert(ctx context.Context, r store.SecretUse) error {
	_, err := s.Exec(ctx, `INSERT INTO secret_uses(task_id,attempt,binding,request_id,ref,revision,decision,deferred,expires_at,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, r.TaskID, r.Attempt, r.Binding, r.RequestID, r.Ref, r.Revision, r.Decision, r.Deferred, r.Expires, r.State)
	return err
}

func optionalID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func (s secretUses) Advance(ctx context.Context, before, after store.SecretUse) (bool, error) {
	tag, err := s.Exec(ctx, `UPDATE secret_uses SET state=$1,proposal=$2,approval=$3,execution_id=$4,received=$5
 WHERE ref=$6 AND state=$7 AND received=$8 AND binding=$9 AND revision=$10`,
		after.State, optionalID(after.Proposal), optionalID(after.Approval), optionalID(after.ExecutionID), after.Received,
		before.Ref, before.State, before.Received, before.Binding, before.Revision)
	return err == nil && tag.RowsAffected() == 1, err
}

func (s secretUses) Recover(ctx context.Context) error {
	_, err := s.Exec(ctx, `UPDATE secret_uses SET state=CASE WHEN state='running' THEN 'unknown' ELSE 'expired' END
 WHERE state IN ('pending_input','ready','pending_approval','running')`)
	return err
}
