package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// SecretUse is a receipt, never a replay body. Revision identifies the
// original immutable snapshot even after a deferred command is proposed.
type SecretUse struct {
	TaskID                  int64
	Attempt                 int
	Binding, RequestID, Ref uuid.UUID
	Revision, Decision      uuid.UUID
	Deferred                bool
	Proposal, Approval      uuid.UUID
	Expires                 time.Time
	State                   string
	ExecutionID             uuid.UUID
	Received                bool
}

// SecretUses holds at most 32 rows per attempt. The caller locks the task
// before listing or changing them. Recover runs under exclusive ownership
// before accepting any traffic.
type SecretUses interface {
	ForAttempt(ctx context.Context, taskID int64, attempt int) ([]SecretUse, error)
	Insert(ctx context.Context, r SecretUse) error
	Advance(ctx context.Context, before, after SecretUse) (bool, error)
	Recover(ctx context.Context) error
}
