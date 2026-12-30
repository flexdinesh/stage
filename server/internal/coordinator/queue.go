package coordinator

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// queueManager is the task's session and its adapter's QueueManager when
// ctx holds right on the session (#900) and the harness offers queue
// management.
func (s *Service) queueManager(ctx context.Context, id int64, right db.LiveRight) (db.Task, execution.QueueManager, error) {
	t, a, err := s.sessionOperation(ctx, id, execution.OpQueueManage, right)
	if err != nil {
		return t, nil, err
	}
	manager, ok := execution.As[execution.QueueManager](a)
	if !ok {
		return t, nil, unavailable(execution.OpQueueManage, "this connection does not provide queue management")
	}
	return t, manager, nil
}

// Queued reads the current session's native queue.
func (s *Service) Queued(ctx context.Context, id int64) ([]execution.QueuedMessage, error) {
	t, manager, err := s.queueManager(ctx, id, db.LiveRead)
	if err != nil {
		return nil, err
	}
	messages, err := manager.Queued(ctx, *t.Session)
	if errors.Is(err, execution.ErrNotFound) {
		return nil, fmt.Errorf("%w: execution session is gone", db.ErrNotFound)
	}
	if err != nil {
		return nil, harnessErr(err)
	}
	return execution.BoundQueuedMessages(messages), nil
}

// CancelQueued removes a pending message from the current session's queue.
func (s *Service) CancelQueued(ctx context.Context, id int64, queueID string) error {
	return s.changeQueue(ctx, id, queueID, false)
}

// PromoteQueued changes a pending message into a steer.
func (s *Service) PromoteQueued(ctx context.Context, id int64, queueID string) error {
	return s.changeQueue(ctx, id, queueID, true)
}

func (s *Service) changeQueue(ctx context.Context, id int64, queueID string, steer bool) error {
	if strings.TrimSpace(queueID) == "" {
		return db.Invalid("queued message id is required")
	}
	defer s.lock(id)()
	t, manager, err := s.queueManager(ctx, id, db.LiveInteract)
	if err != nil {
		return err
	}
	detail := "Queued message cancelled from Stage"
	if steer {
		detail = "Queued message steered from Stage"
		err = manager.PromoteQueued(ctx, *t.Session, queueID)
	} else {
		err = manager.CancelQueued(ctx, *t.Session, queueID)
	}
	return s.recordQueueChange(ctx, id, detail, err)
}

// recordQueueChange maps a queue write's harness error and records a
// text-free timeline event after a successful write.
func (s *Service) recordQueueChange(ctx context.Context, id int64, detail string, err error) error {
	var invalid *execution.Invalid
	switch {
	case errors.Is(err, execution.ErrNotFound):
		return fmt.Errorf("%w: queued message is no longer pending", db.ErrNotFound)
	case errors.As(err, &invalid):
		return db.Invalid("%s", invalid.Reason)
	case err != nil:
		return harnessErr(err)
	}
	record, cancel := recordContext(ctx, db.Cause{Kind: "session_queue", TaskID: id})
	defer cancel()
	if err := s.store.AddTaskEvent(record, id, detail); err != nil {
		s.log.Warn("record queue action", "task", id, "err", err)
	}
	return nil
}

// EditQueued replaces a pending message's text in the current session's
// queue. The harness keeps no revision, so the last edit wins.
func (s *Service) EditQueued(ctx context.Context, id int64, queueID, text string) error {
	if strings.TrimSpace(text) == "" {
		return db.Invalid("message text is required")
	}
	if len(text) > MaxMessage {
		return db.Invalid("message text is longer than %d KiB", MaxMessage>>10)
	}
	return s.reviseQueue(ctx, id, queueID, execution.OpQueueEdit, "Queued message edited from Stage",
		func(a execution.Catalog, ref execution.SessionRef) (bool, error) {
			editor, ok := execution.As[execution.QueueEditor](a)
			if !ok {
				return false, nil
			}
			return true, editor.EditQueued(ctx, ref, queueID, text)
		})
}

// MoveQueued moves a pending message before another pending message, or to
// the end of the current session's queue when before is empty.
func (s *Service) MoveQueued(ctx context.Context, id int64, queueID, before string) error {
	if before != "" && before == queueID {
		return db.Invalid("a queued message cannot move before itself")
	}
	return s.reviseQueue(ctx, id, queueID, execution.OpQueueReorder, "Queued message moved from Stage",
		func(a execution.Catalog, ref execution.SessionRef) (bool, error) {
			reorderer, ok := execution.As[execution.QueueReorderer](a)
			if !ok {
				return false, nil
			}
			return true, reorderer.MoveQueued(ctx, ref, queueID, before)
		})
}

// reviseQueue runs an edit or a move. apply reports false when the adapter
// lacks the optional interface for op.
func (s *Service) reviseQueue(ctx context.Context, id int64, queueID string, op execution.Op, detail string,
	apply func(execution.Catalog, execution.SessionRef) (bool, error)) error {
	if strings.TrimSpace(queueID) == "" {
		return db.Invalid("queued message id is required")
	}
	defer s.lock(id)()
	t, a, err := s.sessionOperation(ctx, id, op, db.LiveInteract)
	if err != nil {
		return err
	}
	implemented, err := apply(a, *t.Session)
	if !implemented {
		return unavailable(op, "this connection does not provide "+string(op))
	}
	return s.recordQueueChange(ctx, id, detail, err)
}
