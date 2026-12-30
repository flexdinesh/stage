package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/jobs"
)

// Stop asks the task's session to stop and records it. A harness declaring
// stop unavailable is 409 operation_unavailable; a catalog outage does not
// prevent the owning adapter from stopping a running session.
func (s *Service) Stop(ctx context.Context, task db.Task) error {
	if task.Session == nil {
		return db.Conflict("task has no execution session")
	}
	adapter, err := s.conns.Adapter(task.Connection())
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
	// An earlier stop still waiting for the machine is answered too.
	if _, err := s.store.SetStopState(record, task.ID, task.LaunchAttempt, []string{db.StopPending}, db.StopAcknowledged, ""); err != nil {
		s.log.Warn("record stop", "task", task.ID, "err", err)
	}
	return s.store.RecordTaskOperation(record, task.ID, *task.Session, "task_stopped", "Stop requested from Stage")
}

// RunStop is a run's persisted stop as its requester sees it.
type RunStop struct {
	Run    db.RunOwner
	Handle string
	Stop   db.AttemptStop
}

// RequestStop persists a stop of attempt n of task id by account by (ADR
// 0033, #900), authorized as ctx's LiveStop (the initiator, or the
// registration's owner without reading anything), then dispatches it to
// that attempt's own session. Offline, a lost acknowledgement or a launch
// not yet confirmed keep it pending: its job (stopJob) sends it again. It
// never targets a replacement attempt. The run is reported
// stopped only after a terminal observation.
func (s *Service) RequestStop(ctx context.Context, id int64, n int, by *int64) (RunStop, error) {
	req, err := s.store.RequestStop(ctx, id, n, by)
	out := RunStop{Run: req.Run, Handle: req.Handle, Stop: req.Stop}
	if err != nil {
		return out, err
	}
	if req.Dispatch {
		st, err := s.DispatchStop(ctx, id, n)
		out.Stop = st
		if err != nil {
			return out, err
		}
	}
	if st, err := s.store.SettleStop(db.WithoutWorkViewer(ctx), id, n); err == nil {
		out.Stop = st
	}
	return out, nil
}

// ErrStopFailed: the harness refused or failed a persisted stop (502
// stop_failed). Harness text is withheld: the requester may be a machine
// owner who cannot see the run.
var ErrStopFailed = &db.HarnessError{Err: errors.New("The harness could not stop this run. Try again.")}

// DispatchStop sends attempt n of task id's pending stop to that attempt's
// own current session. A launch not confirmed yet, a replaced attempt, an
// offline worker or an unknown outcome leave it pending; a declared stop
// unavailable is unsupported (409 operation_unavailable); a harness
// refusal is failed (ErrStopFailed).
func (s *Service) DispatchStop(ctx context.Context, id int64, n int) (db.AttemptStop, error) {
	ictx := db.WithoutWorkViewer(ctx)
	a, err := s.store.Attempt(ictx, id, n)
	if err != nil {
		return db.AttemptStop{}, err
	}
	if a.Stop.State != db.StopPending {
		return a.Stop, nil
	}
	t, err := s.store.GetTask(ictx, id)
	if err != nil {
		return a.Stop, err
	}
	if t.LaunchAttempt != n || t.Session == nil {
		return a.Stop, nil
	}
	owner, err := s.store.TaskSessionOwner(ictx, *t.Session)
	if err != nil || owner.TaskID != id || owner.Attempt != n {
		return a.Stop, nil
	}
	adapter, err := s.conns.Adapter(t.Connection())
	if err != nil {
		return a.Stop, nil
	}
	settle := func(to, code string) db.AttemptStop {
		if _, err := s.store.SetStopState(ictx, id, n, []string{db.StopPending}, to, code); err != nil {
			s.log.Warn("record stop", "task", id, "attempt", n, "err", err)
		}
		if a, err := s.store.Attempt(ictx, id, n); err == nil {
			return a.Stop
		}
		return a.Stop
	}
	caps, catalogErr := adapter.Features(ctx)
	if op, declared := caps.Operations[execution.OpStop]; !op.Available && (catalogErr == nil || declared) {
		reason := strings.TrimSpace(op.Reason)
		if reason == "" {
			reason = "This connection does not support stopping tasks."
		}
		return settle(db.StopUnsupported, ""), &db.ConflictError{Code: "operation_unavailable", Msg: reason}
	}
	call, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err = adapter.Stop(call, *t.Session)
	switch {
	case err == nil:
		st := settle(db.StopAcknowledged, "")
		record, done := context.WithTimeout(context.WithoutCancel(ictx), 5*time.Second)
		defer done()
		if err := s.store.RecordTaskOperation(record, id, *t.Session, "task_stopped", "Stop requested from Stage"); err != nil {
			s.log.Warn("record stop event", "task", id, "err", err)
		}
		return st, nil
	case errors.Is(err, execution.ErrUnavailable), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		// Not sent, or sent with no answer: stays pending and is retried
		// on the same session after reconciliation.
		return a.Stop, nil
	default:
		return settle(db.StopFailed, db.StopErrorHarness), ErrStopFailed
	}
}

// StopLater persists a stop of the task's current attempt that Stop could not
// deliver, because its machine or harness cannot be reached (personal mode;
// shared servers persist every stop first). Its job sends it once they are
// back.
func (s *Service) StopLater(ctx context.Context, t db.Task) (db.AttemptStop, error) {
	req, err := s.store.KeepStop(ctx, t.ID, t.LaunchAttempt)
	return req.Stop, err
}

// stopJob sends pending stops (ADR 0041). It retries until the harness
// answers or the run ends; while the machine is offline it waits unclaimed.
func (s *Service) stopJob() jobs.Handler {
	return jobs.Handler{Kind: db.StopJobKind, Timeout: 30 * time.Second,
		Backoff: jobs.Backoff{Base: 5 * time.Second, Max: time.Minute},
		Run: func(ctx context.Context, job db.Job) (jobs.Done, error) {
			var a db.StopJobArgs
			if err := json.Unmarshal(job.Args, &a); err != nil {
				return nil, jobs.Discard(fmt.Errorf("decode args: %w", err))
			}
			if err := s.sendStop(db.WithoutWorkViewer(ctx), a.Task, a.Attempt); err != nil {
				return nil, err
			}
			return func(ctx context.Context, tx *db.Store) error {
				pending, err := tx.StopPending(ctx, a.Task, a.Attempt)
				if err == nil && pending {
					err = errStopPending
				}
				return err
			}, nil
		}}
}

// Handlers run the coordinator's machine jobs.
func (s *Service) Handlers() []jobs.Handler { return []jobs.Handler{s.stopJob()} }

var errStopPending = errors.New("the stop is not confirmed yet")

// sendStop sends attempt n of task id's pending stop. It observes the
// session first, so a run that ended meanwhile settles instead of being
// stopped. nil: nothing is left to send.
func (s *Service) sendStop(ctx context.Context, id int64, n int) error {
	t, err := s.store.GetTask(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	a, err := s.store.Attempt(ctx, id, n)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || a.Stop.State != db.StopPending {
		return err
	}
	if active, err := s.store.ConnectionActive(t.Connection()); err != nil {
		return err
	} else if !active {
		return jobs.Discard(errors.New("the run's connection was replaced"))
	}
	if t.LaunchAttempt == n {
		// Any other failure, such as a session that is gone, is the stop's to
		// report.
		if err := s.PollTask(ctx, t); errors.Is(err, execution.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return errors.Join(errStopPending, err)
		}
	}
	st, err := s.store.SettleStop(ctx, id, n)
	if err != nil {
		return err
	}
	if st.State == db.StopPending {
		// A failed or unsupported answer is recorded on the attempt.
		if st, err = s.DispatchStop(ctx, id, n); err != nil && st.State == db.StopPending {
			return err
		}
	}
	if st.State != db.StopPending {
		return nil
	}
	if t.LaunchAttempt != n {
		return jobs.Discard(errors.New("another attempt replaced the run"))
	}
	return errStopPending
}

// settleStop settles task id's current attempt's stop after its run left
// an active state.
func (s *Service) settleStop(ctx context.Context, id int64) {
	ictx := db.WithoutWorkViewer(ctx)
	t, err := s.store.GetTask(ictx, id)
	if err != nil || t.LaunchAttempt <= 0 {
		return
	}
	if _, err := s.store.SettleStop(ictx, id, t.LaunchAttempt); err != nil && !errors.Is(err, db.ErrNotFound) {
		s.log.Warn("settle stop", "task", id, "err", err)
	}
}
