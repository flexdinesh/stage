package coordinator

import (
	"context"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Stop asks the task's session to stop and records it. A harness declaring
// stop unavailable is 409 operation_unavailable; a catalog outage does not
// prevent the owning adapter from stopping a running session.
func (s *Service) Stop(ctx context.Context, task db.Task) error {
	if task.Session == nil {
		return db.Conflict("task has no execution session")
	}
	adapter, err := s.conns.Adapter(task.ConnectionID)
	if err != nil {
		return err
	}
	caps, catalogErr := adapter.Features(ctx)
	if op, declared := caps.Operations[execution.OpStop]; !op.Available && (catalogErr == nil || declared) {
		reason := strings.TrimSpace(op.Reason)
		if reason == "" {
			reason = "This connection does not support stopping tasks."
		}
		return &db.ConflictError{Code: "operation_unavailable", Msg: reason}
	}
	if err := adapter.Stop(ctx, *task.Session); err != nil {
		return &db.HarnessError{Err: err}
	}
	record, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.store.RecordTaskOperation(record, task.ID, *task.Session, "task_stopped", "Stop requested from Stage")
}
