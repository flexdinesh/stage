package db

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Start authorization (ADR 0033 "Direct start", docs/storage.md "Start
// authorization", #898). On a Teams v1 server a direct start needs visible
// work and an accessible destination: the task's connection must be in the
// work's team, on a live registration, and usable by the starting account
// (owner, machine grant or that connection's grant). Project visibility,
// matching paths on other connections and administrative roles confer
// nothing. One decision serves every caller and every checkpoint: the
// early check before any adapter call, the launch claim (which pins the
// verified initiator and team to the attempt) and every checkpoint save
// before dispatch, which rechecks the pinned identity. Personal mode is
// implicit and unrestricted; legacy servers pass no StartAccess and nothing
// is checked or recorded.

type (
	// AttemptIdentity is a run attempt's pinned start authorization.
	AttemptIdentity = store.AttemptIdentity
	// StartEligibility is a caller's start authorization for one task.
	StartEligibility = store.StartEligibility
)

const (
	InitiatorUser               = store.InitiatorUser
	InitiatorAgent              = store.InitiatorAgent
	InitiatorAutomation         = store.InitiatorAutomation
	StartDestinationRequired    = store.StartDestinationRequired
	StartDestinationUnavailable = store.StartDestinationUnavailable
)

// StartAccess evaluates an account's current connection use in its team
// (auth.Service.StartAccess). agent: the account acts through its agent
// credential, with its own destination rights (ADR 0033).
type StartAccess func(team, account int64, agent bool) ConnectionUse

// ErrStartDenied answers a start the caller may not make at its
// destination. It is one generic answer for a missing grant, another
// team's connection, a removed machine, a replaced connection and a caller
// without an account, so it reveals nothing the caller cannot see.
var ErrStartDenied = &ForbiddenError{Code: StartDestinationUnavailable,
	Msg: "This task cannot start on its destination. Choose a connection and workspace you can use."}

// startFacts are what one start decision reads in its transaction.
type startFacts struct {
	// personal: the installation is in personal mode (implicit, unrestricted).
	personal bool
}

func loadStartFacts(ctx context.Context, tx store.Tx, lock bool) (startFacts, error) {
	var state store.InstallationAccess
	var err error
	if lock {
		state, err = tx.Access().InstallationForShare(ctx)
	} else {
		state, err = tx.Access().Installation(ctx)
	}
	if err != nil {
		return startFacts{}, err
	}
	return startFacts{personal: state.Mode == store.AccessPersonal}, nil
}

// requestIdentity is the start identity of ctx's verified work viewer: the
// account (a person, or the account an agent credential is bound to) in
// the request's team. A machine agent or a system context has no account,
// and no viewer is an unattended request: neither can start (#899, #902).
func requestIdentity(ctx context.Context) (*AttemptIdentity, WorkViewer, bool) {
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.AccountID == 0 || v.System {
		return nil, v, ok
	}
	kind := InitiatorUser
	if v.Agent {
		kind = InitiatorAgent
	}
	return &AttemptIdentity{TeamID: v.TeamID, InitiatorUserID: v.AccountID, Kind: kind}, v, true
}

// viewerOf is the work viewer a stored identity acts as (an automation
// identity acts as its authorizer, a person).
func viewerOf(id AttemptIdentity) WorkViewer {
	return WorkViewer{TeamID: id.TeamID, AccountID: id.InitiatorUserID, Agent: id.Kind == InitiatorAgent}
}

// destinations decides one identity's destinations in one transaction,
// reading its connection use once and each connection's team and
// registration once.
type destinations struct {
	tx       store.Tx
	access   StartAccess
	id       AttemptIdentity
	usable   *Usable
	teams    map[int64]int64
	live     map[int64]bool
	workTeam map[workKey]int64
}

// workKey names one work row.
type workKey struct {
	kind WorkKind
	id   int64
}

func newDestinations(tx store.Tx, access StartAccess, id AttemptIdentity) *destinations {
	return &destinations{tx: tx, access: access, id: id, teams: map[int64]int64{}, live: map[int64]bool{}, workTeam: map[workKey]int64{}}
}

// destination is one start's pinned destination: a task's, or the
// schedule's a fire would spawn from (#899).
type destination struct {
	kind       WorkKind
	id         int64
	connection int64
	pin        *WorkspacePin
	active     bool
}

func taskDestination(t Task) destination {
	return destination{kind: WorkTask, id: t.ID, connection: connID(t.ConnectionID), pin: t.WorkspacePin, active: t.ConnectionActive}
}

// Destination verdicts (check). verdictInactive and verdictDenied both read
// as StartDestinationUnavailable to callers; automation tells them apart
// (#899): an inactive destination holds the work for repair, a denied one
// means its authorizer lost access.
type verdict int

const (
	verdictAllowed verdict = iota
	verdictRequired
	verdictInactive
	verdictDenied
)

// reason decides whether the identity may use task's destination now: ""
// when it may, else a StartDestination* reason. The work's visibility is
// the caller's check.
func (d *destinations) reason(ctx context.Context, task Task) (string, error) {
	v, err := d.check(ctx, taskDestination(task))
	return verdictReason(v), err
}

func verdictReason(v verdict) string {
	switch v {
	case verdictAllowed:
		return ""
	case verdictRequired:
		return StartDestinationRequired
	}
	return StartDestinationUnavailable
}

// check decides the identity's use of dst now.
func (d *destinations) check(ctx context.Context, dst destination) (verdict, error) {
	connection := dst.connection
	if connection == 0 || dst.pin == nil {
		return verdictRequired, nil
	}
	if !dst.active {
		return verdictInactive, nil
	}
	if d.access == nil {
		return verdictDenied, nil
	}
	team, ok := d.teams[connection]
	if !ok {
		t, err := d.tx.Scopes().ConnectionTeam(ctx, connection)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
		team, d.teams[connection] = t, t
	}
	if team != d.id.TeamID {
		return verdictDenied, nil
	}
	key := workKey{dst.kind, dst.id}
	work, ok := d.workTeam[key]
	if !ok {
		w, err := d.tx.Scopes().WorkScope(ctx, dst.kind, dst.id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
		work, d.workTeam[key] = w.TeamID, w.TeamID
	}
	if work != d.id.TeamID {
		return verdictDenied, nil
	}
	live, ok := d.live[connection]
	if !ok {
		var err error
		if live, err = liveRegistration(ctx, d.tx, team, connection); err != nil {
			return 0, err
		}
		d.live[connection] = live
	}
	if !live {
		return verdictInactive, nil
	}
	if d.usable == nil {
		u := UsableConnections()
		if use := d.access(d.id.TeamID, d.id.InitiatorUserID, d.id.Kind == InitiatorAgent); use != nil {
			got, err := use(ctx, d.tx)
			var denied *ForbiddenError
			switch {
			case errors.As(err, &denied):
				// An account that lost its membership or was disabled
				// has no use.
			case err != nil:
				return 0, err
			default:
				u = got
			}
		}
		d.usable = &u
	}
	if !d.usable.Has(connection) {
		return verdictDenied, nil
	}
	return verdictAllowed, nil
}

func destinationReason(ctx context.Context, tx store.Tx, access StartAccess, id AttemptIdentity, task Task) (string, error) {
	return newDestinations(tx, access, id).reason(ctx, task)
}

// reasonErr is the start error for reason ("" is nil).
func reasonErr(reason string) error {
	switch reason {
	case "":
		return nil
	case StartDestinationRequired:
		return DestinationRequired()
	}
	return ErrStartDenied
}

// authorizeRequestStart decides ctx's request start of task id in tx and
// returns the identity to pin (nil in personal mode). Hidden work is
// ErrNotFound, as an absent ID.
func authorizeRequestStart(ctx context.Context, tx store.Tx, access StartAccess, id int64, lock bool) (*AttemptIdentity, error) {
	f, err := loadStartFacts(ctx, tx, lock)
	if err != nil || f.personal {
		return nil, err
	}
	identity, _, viewer := requestIdentity(ctx)
	if viewer {
		// Visibility first: hidden work answers as absent to every caller.
		if _, err := VisibleWork(ctx, tx, WorkTask, id); err != nil {
			return nil, err
		}
	}
	if identity == nil {
		return nil, ErrStartDenied
	}
	task, err := tx.Tasks().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	reason, err := destinationReason(ctx, tx, access, *identity, task)
	if err != nil {
		return nil, err
	}
	return identity, reasonErr(reason)
}

// authorizeStoredStart rechecks an attempt's pinned identity in tx: the
// account's current membership and visibility of the work, and its use of
// the task's destination, which must still be the pinned connection.
func authorizeStoredStart(ctx context.Context, tx store.Tx, access StartAccess, a Attempt, lock bool) error {
	f, err := loadStartFacts(ctx, tx, lock)
	if err != nil || f.personal {
		return err
	}
	if a.Identity == nil {
		// No verified authorization (a legacy or unattended attempt):
		// closed until #899 defines the authorizer.
		return ErrStartDenied
	}
	vctx := WithWorkViewer(ctx, viewerOf(*a.Identity))
	if _, err := VisibleWork(vctx, tx, WorkTask, a.TaskID); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoTeamScope) {
			return ErrStartDenied
		}
		return err
	}
	task, err := tx.Tasks().Get(ctx, a.TaskID)
	if err != nil {
		return err
	}
	d, err := tx.Attempts().Destination(ctx, a.TaskID, a.Number)
	if errors.Is(err, store.ErrNotFound) || err == nil && d.ConnectionID != connID(task.ConnectionID) {
		return ErrStartDenied
	}
	if err != nil {
		return err
	}
	if a.Intent != nil && a.Intent.ConnectionID != d.ConnectionID {
		return ErrStartDenied
	}
	reason, err := destinationReason(ctx, tx, access, *a.Identity, task)
	if err != nil {
		return err
	}
	if reason != "" {
		return ErrStartDenied
	}
	return nil
}

// StartDecision is the early start check (#898): ctx's caller may start
// task id at its destination now. It runs before any inventory or adapter
// call; the launch claim rechecks it under lock. nil access: no check
// (legacy servers).
func (s *Store) StartDecision(ctx context.Context, id int64, access StartAccess, teams bool) error {
	if !teams {
		return nil
	}
	_, err := read(ctx, s, func(tx store.Tx) (*AttemptIdentity, error) { return authorizeRequestStart(ctx, tx, access, id, false) })
	return err
}

// AuthorizeAttempt rechecks a's pinned start authorization before an
// adapter effect or retry (#898). nil when teams is off.
func (s *Store) AuthorizeAttempt(ctx context.Context, a Attempt, access StartAccess, teams bool) error {
	if !teams {
		return nil
	}
	return s.e.Read(ctx, func(tx store.Tx) error { return authorizeStoredStart(ctx, tx, access, a, false) })
}

// ResumeAllowed: ctx's caller may resume a's launch. A request resumes only
// the attempt its own account started; background reconciliation (no
// viewer) always uses the stored identity, and a personal installation
// is unrestricted.
func (s *Store) ResumeAllowed(ctx context.Context, a Attempt) (bool, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok {
		return true, nil
	}
	if a.Identity != nil && v.AccountID != 0 && !v.System && a.Identity.InitiatorUserID == v.AccountID && a.Identity.TeamID == v.TeamID {
		return true, nil
	}
	f, err := read(ctx, s, func(tx store.Tx) (startFacts, error) { return loadStartFacts(ctx, tx, false) })
	return err == nil && f.personal, err
}

// requestAccess is ctx's bound connection use evaluator as a StartAccess:
// the request's own account in its team (nil when none is bound).
func requestAccess(ctx context.Context) StartAccess {
	use, ok := ctx.Value(connectionUseKey{}).(ConnectionUse)
	if !ok || use == nil {
		return nil
	}
	return func(int64, int64, bool) ConnectionUse { return use }
}

// markStartEligibility fills each task's StartEligibility for ctx's work
// viewer, deciding destinations as authorizeRequestStart does. Without a
// viewer (legacy servers, background work) nothing is filled.
func markStartEligibility(ctx context.Context, tx store.Tx, tasks []Task) error {
	access := requestAccess(ctx)
	if _, ok := WorkViewerFrom(ctx); !ok || len(tasks) == 0 {
		return nil
	}
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil {
		return err
	}
	identity, _, _ := requestIdentity(ctx)
	var d *destinations
	if identity != nil {
		d = newDestinations(tx, access, *identity)
	}
	for i := range tasks {
		t := &tasks[i]
		var reason string
		switch {
		case connID(t.ConnectionID) == 0 || t.WorkspacePin == nil:
			reason = StartDestinationRequired
		case f.personal:
			if !t.ConnectionActive {
				reason = StartDestinationUnavailable
			}
		case identity == nil:
			reason = StartDestinationUnavailable
		default:
			if reason, err = d.reason(ctx, *t); err != nil {
				return err
			}
		}
		t.StartEligibility = &StartEligibility{Allowed: reason == "", Reason: reason}
	}
	return nil
}
