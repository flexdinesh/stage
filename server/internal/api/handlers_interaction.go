package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Interaction with a task's running session (docs/api.md "Session
// interaction"). A harness without the operation answers 409
// operation_unavailable.

func (s *server) taskRequests(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	rs, err := s.Engine.Coordinator.Requests(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": rs})
	return nil
}

func (s *server) taskQueue(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	messages, err := s.Engine.Coordinator.Queued(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": messages})
	return nil
}

func (s *server) changeTaskQueue(steer bool) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if _, refused, err := s.selfAction(w, r, id, "An agent cannot change its own session's queue."); err != nil || refused {
			return err
		}
		change := s.Engine.Coordinator.CancelQueued
		if steer {
			change = s.Engine.Coordinator.PromoteQueued
		}
		if err := change(r.Context(), id, r.PathValue("qid")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// EditQueuedRequest is PATCH /api/tasks/{id}/queue/{qid}.
type EditQueuedRequest struct {
	Text string `json:"text"`
}

// MoveQueuedRequest is POST /api/tasks/{id}/queue/{qid}/move. An empty or
// missing before moves the message to the end of the queue.
type MoveQueuedRequest struct {
	Before string `json:"before"`
}

func (s *server) editTaskQueue(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, refused, err := s.selfAction(w, r, id, "An agent cannot change its own session's queue."); err != nil || refused {
		return err
	}
	var in EditQueuedRequest
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := s.Engine.Coordinator.EditQueued(r.Context(), id, r.PathValue("qid"), in.Text); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) moveTaskQueue(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, refused, err := s.selfAction(w, r, id, "An agent cannot change its own session's queue."); err != nil || refused {
		return err
	}
	var in MoveQueuedRequest
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := s.Engine.Coordinator.MoveQueued(r.Context(), id, r.PathValue("qid"), in.Before); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) taskActivity(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var q execution.ActivityQuery
	params := r.URL.Query()
	if params.Has("limit") {
		q.Limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || q.Limit < 0 {
			return db.Invalid("limit must be a nonnegative integer")
		}
	}
	var attempt *int
	if params.Has("attempt") {
		n, err := parseTaskAttempt(params.Get("attempt"))
		if err != nil {
			return err
		}
		attempt = &n
	}
	out, err := s.Engine.Coordinator.Activity(r.Context(), id, attempt, q)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": out})
	return nil
}

// selfAction refuses (403 self_action_forbidden, true) a request whose
// caller session (agentctx.CallerHeader, which the CLI and MCP tools send)
// belongs to task id: an agent may complete, reopen, answer or message other
// work, never its own task or session. It applies to any principal naming a
// caller. Best effort: a request naming no caller session passes. It returns
// the named caller session for attribution.
func (s *server) selfAction(w http.ResponseWriter, r *http.Request, id int64, msg string) (*db.SessionRef, bool, error) {
	ref, own, err := s.callerOwns(r, id)
	if err != nil || !own {
		return ref, false, err
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": msg, "code": "self_action_forbidden"})
	return ref, true, nil
}

// callerOwns reports whether the request's caller session belongs to task
// id, returning the named caller session (nil when none is named).
func (s *server) callerOwns(r *http.Request, id int64) (*db.SessionRef, bool, error) {
	c, named, err := callerSession(r.Context())
	if err != nil || !named {
		return nil, false, err
	}
	ref := c.Ref
	return &ref, c.TaskID != 0 && c.TaskID == id, nil
}

type callerErrKey struct{}

// withCaller resolves the request's caller session (agentctx.CallerHeader)
// once, into db.WithCallerSession. Agent routes run it; a request naming
// none is unchanged. A malformed header or failed lookup is kept for
// callerSession, so only the routes that need the caller (the self-action
// guard) refuse it, as before.
func (s *server) withCaller(r *http.Request) *http.Request {
	v := r.Header.Get(agentctx.CallerHeader)
	if v == "" {
		return r
	}
	ctx := r.Context()
	ref, err := agentctx.ParseSession(v)
	if err != nil {
		return r.WithContext(context.WithValue(ctx, callerErrKey{}, db.Invalid("%s: %v", agentctx.CallerHeader, err)))
	}
	c := db.CallerSession{Ref: ref}
	owner, err := s.Store.TaskBySession(ctx, ref)
	switch {
	case err == nil:
		c.TaskID = owner.ID
	case errors.Is(err, db.ErrNotFound):
		historical, err := s.Store.TaskSessionOwner(ctx, ref)
		if err == nil {
			c.TaskID = historical.TaskID
		} else if !errors.Is(err, db.ErrNotFound) {
			return r.WithContext(context.WithValue(ctx, callerErrKey{}, err))
		}
	default:
		return r.WithContext(context.WithValue(ctx, callerErrKey{}, err))
	}
	return r.WithContext(db.WithCallerSession(ctx, c))
}

// callerSession is the caller session withCaller resolved (false: none
// named), or why it could not be resolved.
func callerSession(ctx context.Context) (db.CallerSession, bool, error) {
	if err, ok := ctx.Value(callerErrKey{}).(error); ok {
		return db.CallerSession{}, false, err
	}
	c, ok := db.CallerSessionFrom(ctx)
	return c, ok, nil
}

// selfForbidden is 403 self_action_forbidden (selfAction) as an error.
type selfForbidden struct{ msg string }

func (e selfForbidden) Error() string { return e.msg }

// forbidSelfSessionAction refuses a session action from task id's own
// session: closing it can infer completion, which an agent never does for
// its own work (ADR 0011).
func (s *server) forbidSelfSessionAction(r *http.Request, id int64) error {
	_, own, err := s.callerOwns(r, id)
	if err != nil {
		return err
	}
	if own {
		return selfForbidden{"An agent cannot run actions on its own session. The user or another agent runs them."}
	}
	return nil
}

// respondRequest answers a pending request of task id's session; never
// from that session itself (selfAction).
func (s *server) respondRequest(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, refused, err := s.selfAction(w, r, id, "An agent cannot answer its own session's request. The user answers it in Stage or in the harness."); err != nil || refused {
		return err
	}
	var in struct {
		execution.Response
		ExpectedStateRevision *int64 `json:"expectedStateRevision"`
	}
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	t, err := s.Engine.Coordinator.Respond(r.Context(), id, r.PathValue("rid"), in.Response, in.ExpectedStateRevision)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.task(t))
	return nil
}

// sendMessage sends task id's session a message; never from that session
// itself (selfAction).
func (s *server) sendMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, refused, err := s.selfAction(w, r, id, "An agent cannot message its own session."); err != nil || refused {
		return err
	}
	// The coordinator gives each call its request ID.
	var in struct {
		Text                  string             `json:"text"`
		Delivery              execution.Delivery `json:"delivery"`
		ExpectedStateRevision *int64             `json:"expectedStateRevision"`
	}
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	t, err := s.Engine.Coordinator.Send(r.Context(), id, execution.Message{Text: in.Text, Delivery: in.Delivery}, in.ExpectedStateRevision)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.task(t))
	return nil
}
