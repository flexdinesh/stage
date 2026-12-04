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
	stopped := false
	if in.Stop {
		t, err := s.store.GetTask(ctx, id)
		if err != nil {
			return db.DiscardRunResult{}, err
		}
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
