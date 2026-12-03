package api

import (
	"net/http"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Agent-run tasks and trees (ADR 0016, docs/api.md "Agent-run tasks").

// claimJSON is a claim's response: the task and the brief to work from.
type claimJSON struct {
	Task    taskJSON `json:"task"`
	Brief   string   `json:"brief"`
	Created bool     `json:"created"`
}

// claimTask: POST /api/tasks/{id}/claim. 201 when this call claimed it, 200
// for an existing claim.
func (s *server) claimTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	task, brief, created, err := s.Engine.Coordinator.ClaimTask(r.Context(), id)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		s.treeChanged()
	}
	writeJSON(w, status, claimJSON{Task: s.task(task), Brief: brief, Created: created})
	return nil
}

// reportJSON is a report's response.
type reportJSON struct {
	Task         taskJSON `json:"task"`
	AcceptanceID *int64   `json:"acceptanceId"`
	Replayed     bool     `json:"replayed"`
}

// reportTask: POST /api/tasks/{id}/report {state, summary|reason, branch?,
// worktree?, prUrl?, complete?, requestId}.
func (s *server) reportTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in db.ReportInput
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	result, err := s.Engine.Coordinator.ReportTask(r.Context(), id, in)
	if err != nil {
		return err
	}
	if !result.Replayed {
		s.treeChanged()
		// An agent's completion notifies; a person's own never does.
		if result.AcceptanceID != nil && s.Push != nil && db.WorkAttribution(r.Context()).Actor.Kind == "agent" {
			s.Push.OnCompleted(r.Context(), id, *result.AcceptanceID)
		}
	}
	writeJSON(w, http.StatusOK, reportJSON{Task: s.task(result.Task), AcceptanceID: result.AcceptanceID, Replayed: result.Replayed})
	return nil
}

// releaseTask: POST /api/tasks/{id}/release.
func (s *server) releaseTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	task, err := s.Engine.Coordinator.ReleaseTask(r.Context(), id)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, s.task(task))
	return nil
}

// claimTree: POST /api/trees/{id}/claim. 201 when this call claimed it.
// The response carries the tree brief.
func (s *server) claimTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	tree, created, err := s.Store.ClaimTree(r.Context(), id)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		s.treeChanged()
	}
	return s.writeTreeBrief(w, r, status, tree, true)
}

// releaseTree: POST /api/trees/{id}/release. Automatic starts resume.
func (s *server) releaseTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	tree, err := s.Store.ReleaseTree(r.Context(), id)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, s.treeDetail(tree))
	return nil
}

// treeBriefJSON is a tree detail with the agent brief.
type treeBriefJSON struct {
	treeDetailJSON
	Brief string `json:"brief"`
}

func (s *server) writeTreeBrief(w http.ResponseWriter, r *http.Request, status int, tree db.TreeDetail, brief bool) error {
	if !brief {
		writeJSON(w, status, s.treeDetail(tree))
		return nil
	}
	text, err := s.Engine.Coordinator.TreeBrief(r.Context(), tree)
	if err != nil {
		return err
	}
	writeJSON(w, status, treeBriefJSON{treeDetailJSON: s.treeDetail(tree), Brief: text})
	return nil
}
