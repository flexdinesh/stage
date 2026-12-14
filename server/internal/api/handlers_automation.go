package api

import (
	"net/http"

	"github.com/flexdinesh/stage/server/internal/db"
)

// resumeAutomationReq confirms the instruction revision the caller
// reviewed (#899).
type resumeAutomationReq struct {
	ExpectedRevision *int64 `json:"expectedRevision"`
}

// resumeAutomation confirms a task's or schedule's paused automatic start
// as the caller (POST /api/{tasks|schedules}/{id}/resume-automation, Teams
// v1 servers only; 404 elsewhere).
func (s *server) resumeAutomation(kind db.WorkKind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if !s.Teams.Enabled() {
			return db.ErrNotFound
		}
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var req resumeAutomationReq
		if err := decodeStrict(r, &req); err != nil {
			return err
		}
		if req.ExpectedRevision == nil {
			return db.Invalid("expectedRevision is required")
		}
		ctx := r.Context()
		if err := s.Store.ResumeAutomation(ctx, kind, id, *req.ExpectedRevision); err != nil {
			return err
		}
		if kind == db.WorkSchedule {
			sc, err := s.Store.GetSchedule(ctx, id)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, s.scheduleJSON(sc))
			return nil
		}
		task, err := s.Store.GetTask(ctx, id)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, s.task(r.Context(), task))
		return nil
	}
}
