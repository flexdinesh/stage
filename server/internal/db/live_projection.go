package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Live session projections (#900): read responses show a launched
// attempt's live session content only to a viewer LiveRead allows. A
// LiveProjection is a LiveView that also knows which session refs a run
// attempt owns, so a projection tells a launched attempt's session (gated
// by its initiator) from a session no attempt owns, such as an agent's own
// claim session (Stage claim bookkeeping, shown to whoever sees the work).

// LiveProjection decides the live session fields of one response.
type LiveProjection struct {
	*LiveView
	owned map[SessionRef]bool
}

// HidesLaunched reports whether ref is a run attempt's session the viewer
// may not read. A session no attempt owns is not hidden by it.
func (p *LiveProjection) HidesLaunched(ref *SessionRef) bool {
	return p.Restricted() && ref != nil && p.owned[*ref] && !p.Ref(ref)
}

// ClosedLiveProjection reads nothing: a projection that fails closed when
// its decision could not be made.
func ClosedLiveProjection() *LiveProjection {
	return &LiveProjection{LiveView: &LiveView{restricted: true}, owned: map[SessionRef]bool{}}
}

// LiveProjectionFor decides refs and attempts for ctx's viewer in one read
// (none without a work viewer).
func (s *Store) LiveProjectionFor(ctx context.Context, refs []SessionRef, attempts []store.TaskSessionOwner) (*LiveProjection, error) {
	out := &LiveProjection{LiveView: &LiveView{readable: map[SessionRef]bool{}, attempts: map[store.TaskSessionOwner]bool{}}, owned: map[SessionRef]bool{}}
	if v, ok := WorkViewerFrom(ctx); !ok || v.System {
		return out, nil
	}
	err := s.e.Read(ctx, func(tx store.Tx) error {
		v, scoped, err := liveScoped(ctx, tx)
		if err != nil || !scoped {
			return err
		}
		out.restricted = true
		c := newLiveChecker(tx, v)
		decided := map[store.TaskSessionOwner]bool{}
		for _, ref := range refs {
			if _, seen := out.readable[ref]; seen {
				continue
			}
			owner, err := tx.Tasks().SessionOwner(ctx, ref)
			if errors.Is(err, store.ErrNotFound) {
				out.readable[ref] = false
				continue
			}
			if err != nil {
				return err
			}
			out.owned[ref] = true
			if out.readable[ref], err = c.readable(ctx, owner, ref.ConnectionID, decided); err != nil {
				return err
			}
		}
		for _, o := range attempts {
			ok, err := c.readable(ctx, o, 0, decided)
			if err != nil {
				return err
			}
			out.attempts[o] = ok
		}
		return nil
	})
	return out, err
}

// LiveNeedsInputCount is the needs-input badge for ctx: NeedsInputCount
// without a restricted viewer; on a Teams v1 request, the visible tasks in
// needs_input whose launched attempt the viewer may read (or that have no
// launched attempt, such as an agent's claim). Sessions no task owns are
// closed there and never count.
func (s *Store) LiveNeedsInputCount(ctx context.Context) (int, error) {
	return read(ctx, s, func(tx store.Tx) (int, error) {
		v, scoped, err := liveScoped(ctx, tx)
		if err != nil {
			return 0, err
		}
		if !scoped {
			return tx.Observations().NeedsInputCount(ctx)
		}
		tasks, err := tx.Tasks().List(ctx, TaskFilter{Viewer: viewerFilter(ctx), States: []string{string(StateNeedsInput)}, Finished: "all"})
		if err != nil {
			return 0, err
		}
		c := newLiveChecker(tx, v)
		decided := map[store.TaskSessionOwner]bool{}
		n := 0
		for _, t := range tasks {
			launched := t.Session != nil
			if !launched && t.LaunchAttempt > 0 {
				_, err := tx.Attempts().Get(ctx, t.ID, t.LaunchAttempt)
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					return 0, err
				}
				launched = err == nil
			}
			if launched {
				ok, err := c.readable(ctx, store.TaskSessionOwner{TaskID: t.ID, Attempt: t.LaunchAttempt}, 0, decided)
				if err != nil {
					return 0, err
				}
				if !ok {
					continue
				}
			}
			n++
		}
		return n, nil
	})
}
