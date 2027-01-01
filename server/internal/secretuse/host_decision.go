package secretuse

import (
	"bytes"
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/google/uuid"
)

// CheckDecision rejects a stale review before the owner body is read. If the
// session is gone, do not let a later reconnect revive this decision. Decide
// repeats the check after reading the body.
func (a Session) CheckDecision(ctx context.Context, ref uuid.UUID) error {
	if !a.owner {
		return ErrUnavailable
	}
	rs := a.lock(false)
	if rs == nil {
		return ErrConflict
	}
	defer rs.Unlock()
	e := rs.entries[ref]
	if e == nil || e.run != a.run || e.row.Decision == uuid.Nil {
		return ErrConflict
	}
	if _, ok := e.current(ctx, a); !ok {
		e.invalidate(ctx, a)
		return ErrUnavailable
	}
	return nil
}

// Decide takes ownership of value. live passively checks the browser
// session that authorized this step, including while holding deferred input.
func (a Session) Decide(ctx context.Context, ref, revision, decision uuid.UUID, allow bool, in DecisionInput, live func(context.Context) bool) (Status, error) {
	value := in.Value
	defer clear(value)
	if !a.owner || live == nil || !live(ctx) {
		return Status{}, ErrUnavailable
	}
	rs := a.lock(false)
	if rs == nil {
		return Status{}, ErrConflict
	}
	e := rs.entries[ref]
	if e == nil || e.run != a.run || e.row.Revision != revision || e.row.Decision != decision || decision == uuid.Nil {
		rs.Unlock()
		return Status{}, ErrConflict
	}
	supply := allow && e.row.State == string(Pending)
	saved := in.Save != nil || in.Saved != nil
	if saved && a.run.MachineID != db.LocalMachine {
		rs.Unlock()
		return Status{}, ErrUnavailable
	}
	if saved && (!supply || e.request.Command == nil) ||
		in.Saved != nil && (value != nil || in.Save != nil) ||
		supply && in.Saved == nil && !validInput(value) || !supply && value != nil {
		rs.Unlock()
		return Status{}, ErrInvalid
	}
	if _, ok := e.current(ctx, a); !ok || allow && !supply && len(e.line) == 0 {
		e.invalidate(ctx, a)
		rs.Unlock()
		return Status{}, ErrUnavailable
	}
	var selected selection
	if saved {
		var err error
		selected, err = a.prepareSaved(ctx, e, in, live)
		if err != nil {
			rs.Unlock()
			return Status{}, err
		}
	}
	row, err := a.receipts.Decide(ctx, ref, revision, decision, allow)
	if err != nil {
		// The commit could have succeeded. No input or permit may be reused.
		e.invalidate(ctx, a)
		rs.Unlock()
		return Status{}, err
	}
	a.s.dismiss(e)
	e.row = row
	if supply && !saved {
		e.line = make([]byte, len(value)+1)
		copy(e.line, value)
		e.line[len(value)] = '\n'
		clear(value)
	}
	if supply {
		e.live = live
	}
	if row.State != string(Running) {
		if row.State != string(Ready) {
			e.forget()
		}
		rs.Unlock()
		return status(row, nil)
	}
	line, first := e.line, e.live
	e.line, e.live = nil, nil
	pin := *e
	rs.Unlock()
	defer clear(line)

	state := a.dispatch(ctx, pin, line, selected, func(ctx context.Context) bool { return first != nil && first(ctx) && live(ctx) })
	// A disconnected client cannot turn a spent permit into a retry.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	result, err := a.receipts.Finish(finish, ref, row.ExecutionID, string(state))
	if err != nil {
		return Status{ref, Unknown, row.Expires}, nil
	}
	return status(result, nil)
}

func earlierDeadline(expires time.Time) time.Time {
	limit := time.Now().Add(time.Minute)
	if expires.Before(limit) {
		return expires
	}
	return limit
}

func (a Session) dispatch(parent context.Context, e hostEntry, line []byte, selected selection, live func(context.Context) bool) (out State) {
	// A provider panic must not expose its diagnostics through net/http.
	defer func() {
		if recover() != nil {
			out = Unknown
		}
	}()
	ctx, cancel := context.WithDeadline(parent, earlierDeadline(e.row.Expires))
	defer cancel()
	stop := context.AfterFunc(a.s.ctx, cancel)
	defer stop()
	target, ok := e.current(ctx, a)
	if !ok || !live(ctx) {
		return Unknown
	}
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !live(ctx) || !a.stillCurrent(ctx, e) {
					cancel()
					return
				}
			}
		}
	}()
	if a.run.MachineID != db.LocalMachine {
		return a.dispatchWorker(ctx, e, line, live)
	}
	// Resolve the exact consumer and reauthenticate the approving session(s)
	// first. The final transaction rechecks the complete run and spends the
	// receiver permit before any bytes cross the provider boundary.
	line, ok = a.receive(ctx, e, selected, line, live)
	defer clear(line)
	if !ok || ctx.Err() != nil || a.s.ctx.Err() != nil {
		return Unknown
	}
	result := target.Run(ctx, bytes.NewReader(line))
	if ctx.Err() != nil || result != Succeeded && result != Failed {
		return Unknown
	}
	return result
}

func (a Session) stillCurrent(ctx context.Context, e hostEntry) bool {
	run, _, err := a.s.store.HostSecrets(ctx, e.run.TaskID, e.run.Attempt, a.s.access, db.LiveInteract)
	if err != nil || run != e.run {
		return false
	}
	_, ok := e.current(ctx, a)
	return ok
}

// Drop held input on expiry, sign-out, lost access, stop or replacement.
// This watcher has no request body or caller context. The database also
// enforces its own deadline and rechecks scope at each transition.
func (s *Service) watch(rs *reviews, e *hostEntry) {
	run := e.run
	ctx := db.WithWorkViewer(s.ctx, db.WorkViewer{TeamID: run.Owner.TeamID, AccountID: run.Owner.InitiatorUserID})
	rs.Lock()
	expiry, ref := e.row.Expires, e.row.Ref
	rs.Unlock()
	timer := time.NewTimer(time.Until(expiry))
	defer timer.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-timer.C:
		case <-tick.C:
			rs.Lock()
			switch State(e.row.State) {
			case Pending, Ready, Approval:
				a, err := s.Open(ctx, run.TaskID, run.Attempt, nil)
				if err != nil || a.run != run {
					s.dismiss(e)
					e.forget()
					e.row.Decision = uuid.Nil
					tick.Stop()
				} else if _, ok := e.current(ctx, a); !ok || e.row.State != string(Pending) && len(e.line) == 0 {
					e.invalidate(ctx, a)
					tick.Stop()
				}
			default:
				tick.Stop()
			}
			rs.Unlock()
			continue
		}
		rs.Lock()
		e.forget()
		s.dismiss(e)
		delete(rs.entries, ref)
		s.unlock(run.Binding, rs)
		return
	}
}
