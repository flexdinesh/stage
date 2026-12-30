package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
)

// Notes (ADR 0043, docs/api.md "Notes"). Every write but a delete returns the
// full note; the list leaves out the text.

func (s *server) listNotes(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	status := q.Get("status")
	if status == "" {
		status = string(db.NotesOpen)
	}
	if !slices.Contains(contract.NoteStatuses, status) {
		return db.Invalid("invalid status %q (want %s)", status, strings.Join(contract.NoteStatuses, "|"))
	}
	f := db.NoteFilter{Status: db.NoteStatus(status), Query: q.Get("q")}
	var err error
	if f.ProjectID, err = s.projectFilter(r, "project"); err != nil {
		return err
	}
	if v := q.Get("task"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return db.Invalid("task must be a task id")
		}
		f.TaskID = &id
	}
	if v := q.Get("unticked"); v != "" {
		if f.Unticked, err = strconv.ParseBool(v); err != nil {
			return db.Invalid("unticked must be true or false")
		}
	}
	notes, err := s.Store.ListNotes(r.Context(), f)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": notes})
	return nil
}

func (s *server) createNote(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Title      string          `json:"title"`
		Body       string          `json:"body"`
		ProjectID  *int64          `json:"projectId"`
		TaskID     *int64          `json:"taskId"`
		Pinned     bool            `json:"pinned"`
		Visibility json.RawMessage `json:"visibility"`
	}
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	visibility, err := s.visibilityField(req.Visibility)
	if err != nil {
		return err
	}
	n, err := s.Store.CreateNote(r.Context(), db.NewNote{Title: req.Title, Body: req.Body, ProjectID: req.ProjectID,
		TaskID: req.TaskID, Pinned: req.Pinned, Visibility: visibility})
	return s.writeNote(w, r, http.StatusCreated, n, err)
}

func (s *server) getNote(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	n, err := s.Store.GetNote(r.Context(), id)
	return s.writeNote(w, r, http.StatusOK, n, err)
}

func (s *server) updateNote(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var p db.NotePatch
	if err := decodeStrict(r, &p); err != nil {
		return err
	}
	n, err := s.Store.UpdateNote(r.Context(), id, p)
	return s.writeNote(w, r, http.StatusOK, n, err)
}

func (s *server) tickNote(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var t db.NoteTick
	if err := decodeStrict(r, &t); err != nil {
		return err
	}
	n, err := s.Store.TickNote(r.Context(), id, t)
	return s.writeNote(w, r, http.StatusOK, n, err)
}

func (s *server) deleteNote(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteNote(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) writeNote(w http.ResponseWriter, r *http.Request, status int, n db.Note, err error) error {
	if err != nil {
		return err
	}
	n.StageLink = s.stageLink(r.Context(), "/notes/", n.ID)
	writeJSON(w, status, n)
	return nil
}
