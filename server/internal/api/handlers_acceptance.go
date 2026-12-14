package api

import (
	"net/http"

	"github.com/flexdinesh/stage/server/internal/db"
)

func (s *server) completionPreview(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	// Cached evidence makes the review usable without the harness. Normal
	// task polling refreshes it; confirmation checks the exact version shown.
	p, err := s.Store.CompletionPreview(r.Context(), id)
	if err != nil {
		return err
	}
	// The evidence of a run whose live session the viewer may not read is
	// projected like a published result (#900).
	if ref := p.Evidence.Session; ref != nil {
		view, err := s.Store.LiveProjectionFor(r.Context(), []db.SessionRef{*ref}, nil)
		if err != nil {
			view = db.ClosedLiveProjection()
		}
		if view.HidesLaunched(ref) || err != nil {
			p.Evidence = redactEvidence(db.Acceptance{Evidence: p.Evidence}).Evidence
		}
	}
	writeJSON(w, http.StatusOK, p)
	return nil
}
func (s *server) completeTask(w http.ResponseWriter, r *http.Request) error {
	return s.changeAcceptance(w, r, false)
}
func (s *server) reopenTask(w http.ResponseWriter, r *http.Request) error {
	return s.changeAcceptance(w, r, true)
}

// changeAcceptance completes (people only: the route is human) or reopens
// task id. Any caller may reopen, its own task included (ADR 0016); agents
// finish work with a report.
func (s *server) changeAcceptance(w http.ResponseWriter, r *http.Request, reopen bool) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	caller, _, err := s.callerOwns(r, id)
	if err != nil {
		return err
	}
	var in db.AcceptanceRequest
	if err = decodeStrict(r, &in); err != nil {
		return err
	}
	in.CallerSession = caller
	var result db.AcceptanceResult
	if reopen {
		result, err = s.Store.ReopenTask(r.Context(), id, in)
	} else {
		result, err = s.Store.ChangeAcceptance(r.Context(), id, in, false)
	}
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, result)
	return nil
}
