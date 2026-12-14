package coordinator

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db"
)

// DiscardRun moves task id's run back to backlog (ADR 0029). With in.Stop
// and an active run it asks the harness to stop the session first; a stop
// that fails changes nothing and returns its error. Stage then stops
// following the session either way and holds the task until a person (or an
// explicit start or claim) runs it again.
func (s *Service) DiscardRun(ctx context.Context, id int64, in db.DiscardRunInput) (db.DiscardRunResult, error) {
	if err := in.Validate(); err != nil {
		return db.DiscardRunResult{}, err
	}
	unlock := s.lock(id)
	defer unlock()
	t, err := s.store.GetTask(ctx, id)
	if err != nil {
		return db.DiscardRunResult{}, err
	}
	if err := s.authorizeDiscard(ctx, t, in); err != nil {
		return db.DiscardRunResult{}, err
	}
	stopped := false
	if in.Stop {
		if t.State.Active() && t.State != db.StateLaunching && t.Session != nil && t.LaunchAttempt == in.Attempt && t.AcceptanceID == nil && (t.AgentRun == nil || !t.AgentRun.Active) {
			if err := s.Stop(ctx, t); err != nil {
				return db.DiscardRunResult{}, err
			}
			stopped = true
		}
	}
	r, err := s.store.DiscardRun(ctx, id, in, stopped)
	if err == nil {
		s.publish(ctx, id, db.StateBacklog, r.Change)
	}
	return r, err
}

// authorizeDiscard: discarding a live run interrupts its live session
// (#900). A running or needs_input run of a person's session needs ctx's
// LiveInteract on it (its initiator); a stop also needs LiveStop. A run
// with no live session (launching, an agent claim, a terminal run) keeps
// the visible-work rules.
func (s *Service) authorizeDiscard(ctx context.Context, t db.Task, in db.DiscardRunInput) error {
	if t.State != db.StateRunning && t.State != db.StateNeedsInput || t.Session == nil || t.AgentRun != nil && t.AgentRun.Active {
		return nil
	}
	if _, _, err := s.store.AuthorizeLiveSession(ctx, *t.Session, db.LiveInteract); err != nil {
		return err
	}
	if in.Stop {
		return s.store.AuthorizeLiveAttempt(ctx, t.ID, t.LaunchAttempt, t.Session.ConnectionID, db.LiveStop)
	}
	return nil
}
