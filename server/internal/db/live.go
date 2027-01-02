package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Live session access (ADR 0033 "Live session", docs/execution.md "Live
// session access", #900). On a Teams v1 server a run attempt's live
// session (activity, conversation, requests, queue, links, messages and
// approvals) belongs to the attempt's verified initiator (Attempt.Identity,
// or a verified unattended authorizer) while the initiator stays an active
// member who sees the work. Agents the initiator delegated read it, never
// interact. The registration's owner may stop the run without reading it.
// Nobody else gets implicit access: not teammates, team or instance admins,
// unrelated agents, worker-gateway agents or a newer attempt's initiator.
// An attempt without trustworthy attribution (legacy, personal or
// unverified rows) and a session no attempt owns are closed. Without a
// work viewer (legacy servers, background work, internal observation
// ingestion) and in personal mode nothing is restricted.

// LiveRight is one kind of live session access.
type LiveRight int

const (
	// LiveRead reads activity, conversation, requests, queue and links.
	LiveRead LiveRight = iota + 1
	// LiveInteract answers requests, sends messages and edits the queue.
	LiveInteract
	// LiveStop stops the run.
	LiveStop
)

// UnavailableError is a 404 with a machine-readable code: something the
// caller may not see reads as absent.
type UnavailableError struct {
	Msg  string
	Code string
}

func (e *UnavailableError) Error() string { return e.Msg }
func (e *UnavailableError) Unwrap() error { return ErrNotFound }

// ErrSessionUnavailable answers every live session request the caller may
// not make on a Teams v1 server, and a task without a session there: one
// indistinguishable 404, so a hidden session reveals nothing.
var ErrSessionUnavailable = &UnavailableError{Code: "session_unavailable", Msg: "This session is not available."}

// liveScoped reports whether ctx's live session access is restricted: a
// Teams request viewer on a shared installation. personal and no viewer
// are unrestricted.
func liveScoped(ctx context.Context, tx store.Tx) (WorkViewer, bool, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.System {
		return v, false, nil
	}
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil {
		return v, false, err
	}
	return v, !f.personal, nil
}

// liveChecker decides live rights for one viewer in one transaction,
// verifying the viewer's current scope once.
type liveChecker struct {
	tx     store.Tx
	viewer WorkViewer
	scope  *viewerScope
	regs   map[int64]*principal.Registration
}

func (c *liveChecker) currentScope(ctx context.Context) (viewerScope, error) {
	if c.scope == nil {
		s, err := currentScope(ctx, c.tx, c.viewer)
		if err != nil {
			return s, err
		}
		c.scope = &s
	}
	return *c.scope, nil
}

// registration is the policy fact of the registration connection runs on;
// nil when unknown (an unscoped or removed connection).
func (c *liveChecker) registration(ctx context.Context, installation principal.InstallationID, connection int64) (*principal.Registration, error) {
	if r, ok := c.regs[connection]; ok {
		return r, nil
	}
	machine, err := c.tx.Connections().MachineOf(ctx, connection)
	if errors.Is(err, store.ErrNotFound) {
		c.regs[connection] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g, err := c.tx.Scopes().Registration(ctx, machine)
	if errors.Is(err, store.ErrNotFound) || err == nil && g.OwnerUserID <= 0 {
		c.regs[connection] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r := policyRegistration(installation, g)
	c.regs[connection] = &r
	return &r, nil
}

// policyRegistration is g as a policy fact.
func policyRegistration(installation principal.InstallationID, g store.Registration) principal.Registration {
	return principal.Registration{Installation: installation, Team: principal.TeamID(g.TeamID), Machine: principal.MachineID(g.MachineID),
		Owner: principal.AccountID(g.OwnerUserID), Device: g.IdentityKey}
}

// decide authorizes right on attempt n of task id, running on connection.
// Every refusal is ErrSessionUnavailable.
func (c *liveChecker) decide(ctx context.Context, id int64, n int, connection int64, right LiveRight) error {
	if c.viewer.AccountID == 0 {
		// A machine agent carries no account and no delegation (#902).
		return ErrSessionUnavailable
	}
	scope, err := c.currentScope(ctx)
	if errors.Is(err, ErrNoTeamScope) {
		return ErrSessionUnavailable
	}
	if err != nil {
		return err
	}
	a, err := c.tx.Attempts().Get(ctx, id, n)
	if errors.Is(err, store.ErrNotFound) {
		return ErrSessionUnavailable
	}
	if err != nil {
		return err
	}
	w, err := c.tx.Scopes().WorkScope(ctx, WorkTask, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrSessionUnavailable
	}
	if err != nil {
		return err
	}
	if w.TeamID != c.viewer.TeamID {
		return ErrSessionUnavailable
	}
	work, ok := policyWork(scope, w)
	if !ok {
		return ErrSessionUnavailable
	}
	if connection == 0 {
		d, err := c.tx.Attempts().Destination(ctx, id, n)
		if errors.Is(err, store.ErrNotFound) {
			return ErrSessionUnavailable
		}
		if err != nil {
			return err
		}
		connection = d.ConnectionID
	}
	reg, err := c.registration(ctx, scope.installation, connection)
	if err != nil {
		return err
	}
	if reg == nil {
		return ErrSessionUnavailable
	}
	run := principal.Run{Installation: scope.installation, Team: principal.TeamID(w.TeamID), Registration: *reg}
	if id := a.LiveIdentity(); id != nil {
		if id.TeamID != w.TeamID {
			return ErrSessionUnavailable
		}
		run.Initiator = principal.AccountID(id.InitiatorUserID)
	}
	switch right {
	case LiveRead:
		err = principal.CanReadLive(scope.policy, run, work)
	case LiveInteract:
		err = principal.CanInteractLive(scope.policy, run, work)
	case LiveStop:
		err = principal.CanStopRun(scope.policy, run, work)
	default:
		err = ErrSessionUnavailable
	}
	if err != nil {
		return ErrSessionUnavailable
	}
	return nil
}

// policyWork is w as a policy fact for scope (see viewerScope.sees).
func policyWork(scope viewerScope, w WorkScope) (principal.Work, bool) {
	visibility, err := principal.ParseVisibility(string(w.Visibility))
	if err != nil {
		return principal.Work{}, false
	}
	owner := principal.AccountID(scope.viewer.AccountID)
	if visibility == principal.VisibilityPrivate {
		if w.OwnerUserID == nil {
			return principal.Work{}, false
		}
		owner = principal.AccountID(*w.OwnerUserID)
	}
	return principal.Work{Installation: scope.installation, Team: principal.TeamID(w.TeamID), Visibility: visibility, Owner: owner}, true
}

func newLiveChecker(tx store.Tx, v WorkViewer) *liveChecker {
	return &liveChecker{tx: tx, viewer: v, regs: map[int64]*principal.Registration{}}
}

// authorizeLiveAttempt decides right on attempt n of task id in tx.
// connection is the session's connection (0: the attempt's pinned
// destination).
func authorizeLiveAttempt(ctx context.Context, tx store.Tx, id int64, n int, connection int64, right LiveRight) error {
	v, scoped, err := liveScoped(ctx, tx)
	if err != nil || !scoped {
		return err
	}
	return newLiveChecker(tx, v).decide(ctx, id, n, connection, right)
}

// authorizeLiveRef resolves ref's owning attempt (past attempts included)
// and decides right. A session no attempt owns is closed when restricted.
func authorizeLiveRef(ctx context.Context, tx store.Tx, ref SessionRef, right LiveRight) (store.TaskSessionOwner, bool, error) {
	owner, err := tx.Tasks().SessionOwner(ctx, ref)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return owner, false, err
	}
	v, scoped, err := liveScoped(ctx, tx)
	if err != nil || !scoped {
		return owner, found, err
	}
	if !found {
		return owner, false, ErrSessionUnavailable
	}
	return owner, true, newLiveChecker(tx, v).decide(ctx, owner.TaskID, owner.Attempt, ref.ConnectionID, right)
}

// AuthorizeLiveSession decides ctx's right on the session ref and returns
// the attempt that owns it (found false when none, which only an
// unrestricted caller gets back without an error). Every refusal on a
// Teams v1 server is ErrSessionUnavailable.
func (s *Store) AuthorizeLiveSession(ctx context.Context, ref SessionRef, right LiveRight) (store.TaskSessionOwner, bool, error) {
	var owner store.TaskSessionOwner
	var found bool
	err := s.e.Read(ctx, func(tx store.Tx) error {
		var err error
		owner, found, err = authorizeLiveRef(ctx, tx, ref, right)
		return err
	})
	return owner, found, err
}

// AuthorizeLiveAttempt decides ctx's right on attempt n of task id
// (connection 0: its pinned destination).
func (s *Store) AuthorizeLiveAttempt(ctx context.Context, id int64, n int, connection int64, right LiveRight) error {
	return s.e.Read(ctx, func(tx store.Tx) error { return authorizeLiveAttempt(ctx, tx, id, n, connection, right) })
}

// LiveRestricted reports whether ctx's live session access is restricted
// (a Teams v1 request on a shared installation).
func (s *Store) LiveRestricted(ctx context.Context) (bool, error) {
	return read(ctx, s, func(tx store.Tx) (bool, error) {
		_, scoped, err := liveScoped(ctx, tx)
		return scoped, err
	})
}

// NoSession is the answer for a task without an execution session: a
// conflict on legacy servers, ErrSessionUnavailable when restricted (the
// same answer a hidden session gets).
func (s *Store) NoSession(ctx context.Context) error {
	restricted, err := s.LiveRestricted(ctx)
	if err != nil {
		return err
	}
	if restricted {
		return ErrSessionUnavailable
	}
	return Conflict("task has no execution session")
}

// LiveView decides which session refs ctx may read, in one transaction per
// call, for response projections (#900). Unrestricted callers read all.
type LiveView struct {
	restricted bool
	readable   map[SessionRef]bool
	attempts   map[store.TaskSessionOwner]bool
}

// Restricted reports whether the view filters anything.
func (v *LiveView) Restricted() bool { return v != nil && v.restricted }

// Ref reports whether the viewer may read ref's live session.
func (v *LiveView) Ref(ref *SessionRef) bool {
	if v == nil || !v.restricted {
		return true
	}
	if ref == nil {
		return false
	}
	return v.readable[*ref]
}

// Attempt reports whether the viewer may read attempt n of task id.
func (v *LiveView) Attempt(id int64, n int) bool {
	if v == nil || !v.restricted {
		return true
	}
	return v.attempts[store.TaskSessionOwner{TaskID: id, Attempt: n}]
}

// LiveViewFor decides refs and attempts for ctx's viewer in one read.
func (s *Store) LiveViewFor(ctx context.Context, refs []SessionRef, attempts []store.TaskSessionOwner) (*LiveView, error) {
	out := &LiveView{readable: map[SessionRef]bool{}, attempts: map[store.TaskSessionOwner]bool{}}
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
			ok, err := c.readable(ctx, owner, ref.ConnectionID, decided)
			if err != nil {
				return err
			}
			out.readable[ref] = ok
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

// readable decides LiveRead on o, memoized in decided.
func (c *liveChecker) readable(ctx context.Context, o store.TaskSessionOwner, connection int64, decided map[store.TaskSessionOwner]bool) (bool, error) {
	if ok, seen := decided[o]; seen {
		return ok, nil
	}
	err := c.decide(ctx, o.TaskID, o.Attempt, connection, LiveRead)
	var gone *UnavailableError
	switch {
	case err == nil:
		decided[o] = true
	case errors.As(err, &gone):
		decided[o] = false
	default:
		return false, err
	}
	return decided[o], nil
}
