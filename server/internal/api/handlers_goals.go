package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
)

// Goals (ADR 0037, docs/api.md "Goals"). Every write but a delete returns the
// full goal.

func (s *server) listGoals(w http.ResponseWriter, r *http.Request) error {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = string(db.GoalsOpen)
	}
	if !slices.Contains(contract.GoalStatuses, status) {
		return db.Invalid("invalid status %q (want %s)", status, strings.Join(contract.GoalStatuses, "|"))
	}
	project, err := s.projectFilter(r, "project")
	if err != nil {
		return err
	}
	goals, err := s.Store.ListGoals(r.Context(), db.GoalFilter{Status: db.GoalStatus(status), ProjectID: project})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"goals": goals})
	return nil
}

func (s *server) createGoal(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Title      string          `json:"title"`
		Note       string          `json:"note"`
		ProjectID  *int64          `json:"projectId"`
		Items      []string        `json:"items"`
		Visibility json.RawMessage `json:"visibility"`
	}
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	visibility, err := s.visibilityField(req.Visibility)
	if err != nil {
		return err
	}
	g, err := s.Store.CreateGoal(r.Context(), db.NewGoal{Title: req.Title, Note: req.Note, ProjectID: req.ProjectID, Items: req.Items, Visibility: visibility})
	return s.writeGoal(w, r, http.StatusCreated, g, err)
}

func (s *server) getGoal(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	g, err := s.Store.GetGoal(r.Context(), id)
	return s.writeGoal(w, r, http.StatusOK, g, err)
}

func (s *server) updateGoal(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var p db.GoalPatch
	if err := decodeStrict(r, &p); err != nil {
		return err
	}
	g, err := s.Store.UpdateGoal(r.Context(), id, p)
	return s.writeGoal(w, r, http.StatusOK, g, err)
}

func (s *server) deleteGoal(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteGoal(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) addGoalItems(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req struct {
		Items []string `json:"items"`
	}
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	g, err := s.Store.AddGoalItems(r.Context(), id, req.Items)
	return s.writeGoal(w, r, http.StatusOK, g, err)
}

func (s *server) updateGoalItem(w http.ResponseWriter, r *http.Request) error {
	id, item, err := goalItemPath(r)
	if err != nil {
		return err
	}
	var p db.GoalItemPatch
	if err := decodeStrict(r, &p); err != nil {
		return err
	}
	g, err := s.Store.UpdateGoalItem(r.Context(), id, item, p)
	return s.writeGoal(w, r, http.StatusOK, g, err)
}

func (s *server) deleteGoalItem(w http.ResponseWriter, r *http.Request) error {
	id, item, err := goalItemPath(r)
	if err != nil {
		return err
	}
	g, err := s.Store.DeleteGoalItem(r.Context(), id, item)
	return s.writeGoal(w, r, http.StatusOK, g, err)
}

func goalItemPath(r *http.Request) (goal, item int64, err error) {
	if goal, err = pathID(r); err != nil {
		return 0, 0, err
	}
	item, err = strconv.ParseInt(r.PathValue("itemId"), 10, 64)
	if err != nil || item <= 0 {
		return 0, 0, fmt.Errorf("item %q: %w", r.PathValue("itemId"), db.ErrNotFound)
	}
	return goal, item, nil
}

func (s *server) writeGoal(w http.ResponseWriter, r *http.Request, status int, g db.Goal, err error) error {
	if err != nil {
		return err
	}
	g.StageLink = s.stageLink(r.Context(), "/goals/", g.ID)
	writeJSON(w, status, g)
	return nil
}
