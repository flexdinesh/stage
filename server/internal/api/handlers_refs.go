package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/refs"
)

// refJSON is GET /api/refs/resolve: what a pasted reference names. A task's
// session is null before launch; a session's taskId is the task that owns it
// (null for sessions started outside stage). A tree carries only treeId, a
// schedule scheduleId, a note noteId, a project its canonical projectId (an alias resolves
// to the project it was merged into), and a journal entry entryId with its
// owner's taskId or treeId.
type refJSON struct {
	State        *db.TaskState   `json:"state,omitempty"`
	Links        execution.Links `json:"links"`
	SessionTitle string          `json:"sessionTitle,omitempty"`
	Session      *db.SessionRef  `json:"session"`
	Kind         refs.Kind       `json:"kind"`
	TaskID       *int64          `json:"taskId"`
	Attempt      *int            `json:"attempt,omitempty"`
	TreeID       *int64          `json:"treeId,omitempty"`
	ScheduleID   *int64          `json:"scheduleId,omitempty"`
	NoteID       *int64          `json:"noteId,omitempty"`
	ProjectID    *int64          `json:"projectId,omitempty"`
	EntryID      *int64          `json:"entryId,omitempty"`
	// Readable: on Teams v1, whether the caller may read a resolved
	// session's live session (#908); clients route others to the task.
	Readable *bool `json:"readable,omitempty"`
}

func (s *server) resolveRef(w http.ResponseWriter, r *http.Request) error {
	raw := strings.TrimSpace(r.URL.Query().Get("ref"))
	ref, err := refs.Parse(raw)
	if errors.Is(err, refs.ErrQualifier) {
		// Final: never reread by a harness's native link resolver.
		return db.Invalid("%s", err.Error())
	}
	if id := s.installation(); err == nil && ref.Server != "" && id != "" && ref.Server != id {
		// The same number here is another record.
		return db.Invalid("this link opens a record on another Stage server, not this one")
	}
	_, scoped := db.WorkViewerFrom(r.Context())
	if err == nil && scoped && ref.TeamID != 0 {
		// A link qualified for another team (or a stale one) fails before
		// any lookup, like an absent reference (docs/api.md "References").
		if t, ok := teamFrom(r.Context()); !ok || t.ID != ref.TeamID {
			return fmt.Errorf("reference not found: %w", db.ErrNotFound)
		}
	}
	selection := r.URL.Query().Get("connectionId")
	if selection != "" {
		id, parseErr := strconv.ParseInt(selection, 10, 64)
		if parseErr != nil || id <= 0 {
			return db.Invalid("choose a valid connectionId")
		}
		if ref.ConnectionID != 0 && ref.ConnectionID != id {
			return db.Invalid("session link belongs to a different connection")
		}
		if (err != nil || ref.Kind == refs.KindSession) && ref.ConnectionID == 0 {
			if err == nil && !strings.ContainsAny(raw, "/<>[]") {
				ref.ConnectionID = id
			} else {
				a, e := s.Engine.Connections.Adapter(id)
				if e != nil {
					return e
				}
				resolver, ok := execution.As[execution.LinkResolver](a)
				if !ok {
					return db.Invalid("this connection cannot resolve native session links")
				}
				native, e := resolver.ResolveLink(r.Context(), raw)
				if e != nil {
					return db.Invalid("%s", e)
				}
				ref, err = refs.Ref{Kind: refs.KindSession, ConnectionID: native.ConnectionID, SessionID: native.ExternalSessionID}, nil
			}
		}
	} else if err != nil {
		s.connectors().Each(func(_ int64, _ harness.Descriptor, c harness.Connector) {
			if err == nil {
				return
			}
			a, e := s.Engine.Connections.Adapter(c.Summary(r.Context()).ConnectionID)
			if e != nil {
				return
			}
			if resolver, ok := execution.As[execution.LinkResolver](a); ok {
				if native, e := resolver.ResolveLink(r.Context(), raw); e == nil {
					ref, err = refs.Ref{Kind: refs.KindSession, ConnectionID: native.ConnectionID, SessionID: native.ExternalSessionID}, nil
				}
			}
		})
	}
	if err != nil {
		return db.Invalid("%s", err.Error())
	}
	ctx := r.Context()
	out := refJSON{Kind: ref.Kind}
	switch ref.Kind {
	case refs.KindTask:
		t, err := s.Store.GetTask(ctx, ref.TaskID)
		if err != nil {
			return notFoundAs(err, fmt.Sprintf("task %d not found", ref.TaskID))
		}
		out.TaskID = &t.ID
		out.Session = t.Session
		if t.Session != nil {
			// The session is its attempt initiator's on Teams v1 (#900).
			var c liveRefs
			c.ref(t.Session)
			c.attempt(t.ID, t.LaunchAttempt)
			if view := s.liveView(ctx, c); !view.Attempt(t.ID, t.LaunchAttempt) || !view.Ref(t.Session) {
				out.Session = nil
			}
		}
	case refs.KindTree:
		t, err := s.Store.GetTree(ctx, ref.TreeID)
		if err != nil {
			return notFoundAs(err, fmt.Sprintf("tree %d not found", ref.TreeID))
		}
		out.TreeID = &t.ID
	case refs.KindSchedule:
		sc, err := s.Store.GetSchedule(ctx, ref.ScheduleID)
		if err != nil {
			return notFoundAs(err, fmt.Sprintf("schedule %d not found", ref.ScheduleID))
		}
		out.ScheduleID = &sc.ID
	case refs.KindNote:
		n, err := s.Store.GetNote(ctx, ref.NoteID)
		if err != nil {
			return notFoundAs(err, fmt.Sprintf("note %d not found", ref.NoteID))
		}
		out.NoteID = &n.ID
	case refs.KindProject:
		id, err := s.projectID(ctx, ref.ProjectID)
		if err != nil {
			return notFoundAs(err, fmt.Sprintf("project %d not found", ref.ProjectID))
		}
		out.ProjectID = &id
	case refs.KindJournal:
		e, err := s.Store.GetJournalEntry(ctx, ref.EntryID)
		if err != nil {
			return notFoundAs(err, fmt.Sprintf("journal entry %d not found", ref.EntryID))
		}
		// The entry must belong to the task or tree the link names.
		owner, want, name := e.TaskID, ref.TaskID, "task"
		if ref.TreeID != 0 {
			owner, want, name = e.TreeID, ref.TreeID, "tree"
			out.TreeID = &ref.TreeID
		} else {
			out.TaskID = &ref.TaskID
		}
		if owner == nil || *owner != want {
			return notFoundAs(db.ErrNotFound, fmt.Sprintf("journal entry %d not found on %s %d", ref.EntryID, name, want))
		}
		out.EntryID = &e.ID
	case refs.KindSession:
		id := ref.ConnectionID
		if id == 0 {
			return db.Invalid("connectionId is required for a session id without a connection")
		}
		target := db.SessionRef{ConnectionID: id, ExternalSessionID: ref.SessionID}
		out.Session = &target
		if scoped {
			// Teams v1: only a visible owning task resolves, with no
			// session content; live session reads are #900's.
			found, err := s.scopedSessionRef(ctx, target, &out)
			if err != nil {
				return err
			}
			if !found {
				return notFoundAs(db.ErrNotFound, fmt.Sprintf("session %s not found", ref.SessionID))
			}
			break
		}
		owner, err := s.Store.TaskBySession(ctx, target)
		if err == nil {
			out.TaskID = &owner.ID
			out.State = &owner.State
			out.SessionTitle = owner.Title
			break
		}
		if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		history, err := s.Store.TaskSessionOwner(ctx, target)
		if err == nil {
			session, err := s.Store.TaskSession(ctx, history.TaskID, history.Attempt)
			if err != nil {
				return err
			}
			out.TaskID, out.Attempt = &history.TaskID, &history.Attempt
			out.SessionTitle, out.Links = session.Observation.Title, session.Observation.Links
			if state := session.Observation.State; state != "" && state != "idle" {
				shaped := db.TaskState(state)
				out.State = &shaped
			}
			break
		}
		if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		obs, err := s.Store.Observation(ctx, target)
		if errors.Is(err, db.ErrNotFound) && r.URL.Query().Get("cached") != "true" {
			if humanCaller(r) {
				obs, err = s.Engine.Coordinator.ReadScopedSession(execution.WithSessionReadMode(ctx, execution.SessionReadPreview), target)
			} else if err = s.Engine.Coordinator.RefreshScopedSession(ctx, target); err == nil {
				obs, err = s.Store.Observation(ctx, target)
			}
		}
		if err != nil {
			return notFoundAs(err, fmt.Sprintf("session %s not found", ref.SessionID))
		}
		out.SessionTitle, out.Links = obs.Title, obs.Links
		if obs.State != "" && obs.State != "idle" {
			state := db.TaskState(obs.State)
			out.State = &state
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// scopedSessionRef resolves session target to its owning task (current
// session, then past attempts) under the request's work viewer: taskId,
// attempt and the task's state. A hidden owner reads as absent and never
// falls back to the session's observation; an unowned session is absent.
func (s *server) scopedSessionRef(ctx context.Context, target db.SessionRef, out *refJSON) (bool, error) {
	owner, err := s.Store.TaskBySession(ctx, target)
	if err == nil {
		t, err := s.Store.GetTask(ctx, owner.ID)
		if err != nil {
			return false, ignoreNotFound(err)
		}
		out.TaskID, out.State, out.Session = &t.ID, &t.State, &target
		out.Readable = s.sessionReadable(ctx, target, t.ID, t.LaunchAttempt)
		return true, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return false, err
	}
	history, err := s.Store.TaskSessionOwner(ctx, target)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	t, err := s.Store.GetTask(ctx, history.TaskID)
	if err != nil {
		return false, ignoreNotFound(err)
	}
	out.TaskID, out.Attempt = &t.ID, &history.Attempt
	out.Readable = s.sessionReadable(ctx, target, t.ID, history.Attempt)
	return true, nil
}

// sessionReadable is whether ctx's viewer may read target, the session of
// task's attempt n (#900); false when the decision fails.
func (s *server) sessionReadable(ctx context.Context, target db.SessionRef, task int64, n int) *bool {
	var c liveRefs
	c.ref(&target)
	c.attempt(task, n)
	view := s.liveView(ctx, c)
	readable := view.Attempt(task, n) && view.Ref(&target)
	return &readable
}

// ignoreNotFound is err unless it is db.ErrNotFound.
func ignoreNotFound(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	return err
}

// notFoundAs gives db.ErrNotFound a message naming the reference.
func notFoundAs(err error, msg string) error {
	if errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("%s: %w", msg, db.ErrNotFound)
	}
	return err
}
