package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Visible work (ADR 0033 "Visibility", docs/storage.md "Visible work",
// #896). On a Teams v1 server the API sets the request's verified work
// viewer; every work read and write then sees only Team work of the
// viewer's team and private work the viewer's account owns. Without a
// viewer (legacy servers, background work over stored scope) nothing is
// restricted, so production behavior is unchanged until cutover (#911).

type (
	// Visibility of a task, tree or schedule: team or private.
	Visibility = store.Visibility
	// WorkKind names a work scope root (tree, task, schedule).
	WorkKind = store.WorkKind
	// WorkScope is a work row's canonical team, visibility and owner.
	WorkScope = store.WorkScope
)

const (
	VisibilityTeam    = store.VisibilityTeam
	VisibilityPrivate = store.VisibilityPrivate
	WorkTree          = store.WorkTree
	WorkTask          = store.WorkTask
	WorkSchedule      = store.WorkSchedule
)

// WorkViewer is a request's verified work scope: the team the request was
// admitted to and the account it acts for. It never comes from attribution
// (createdBy, actor, session hints) or a role.
type WorkViewer struct {
	TeamID int64
	// AccountID is the person, or the account an agent credential is bound
	// to; 0 for a machine agent (no account), which sees Team work only.
	AccountID int64
	// Agent: an agent credential, bound to Generation of its membership.
	Agent      bool
	Generation *int64
	// System is an explicitly team-bound internal context (background work
	// for one team): it sees the team's private work too, and has no account.
	System bool
}

type workViewerKey struct{}

// WithWorkViewer binds ctx to a verified work viewer. Only the API (for a
// request a Teams v1 server admitted to its team) and team-bound internal
// work call it.
func WithWorkViewer(ctx context.Context, v WorkViewer) context.Context {
	return context.WithValue(ctx, workViewerKey{}, v)
}

// WorkViewerFrom is ctx's work viewer, ok false when unrestricted.
func WorkViewerFrom(ctx context.Context) (WorkViewer, bool) {
	v, ok := ctx.Value(workViewerKey{}).(WorkViewer)
	return v, ok
}

// viewerFilter is ctx's viewer as a store filter (nil: unrestricted).
func viewerFilter(ctx context.Context) *store.WorkViewer {
	v, ok := WorkViewerFrom(ctx)
	if !ok {
		return nil
	}
	return &store.WorkViewer{TeamID: v.TeamID, AccountID: v.AccountID, System: v.System}
}

// ErrNoTeamScope: VisibleWork was asked without a verified team scope.
var ErrNoTeamScope = &ForbiddenError{Msg: "This request has no team scope.", Code: "team_forbidden"}

func workNotFound(kind WorkKind, id int64) error {
	return fmt.Errorf("%s %d: %w", kind, id, ErrNotFound)
}

// VisibleWork is the one visible-work lookup (ADR 0033, #896), inside the
// transaction that acts: it rechecks the viewer's active membership (and an
// agent credential's membership generation), then returns the work's
// canonical team, visibility and private owner when the viewer may see it.
// No viewer: ErrNoTeamScope. Missing, unscoped, another team's or someone
// else's private work: ErrNotFound, the response an absent ID gets.
func VisibleWork(ctx context.Context, tx store.Tx, kind WorkKind, id int64) (WorkScope, error) {
	v, ok := WorkViewerFrom(ctx)
	if !ok {
		return WorkScope{}, ErrNoTeamScope
	}
	scope, err := currentScope(ctx, tx, v)
	if err != nil {
		return WorkScope{}, err
	}
	w, err := tx.Scopes().WorkScope(ctx, kind, id)
	if errors.Is(err, store.ErrNotFound) {
		return WorkScope{}, workNotFound(kind, id)
	}
	if err != nil {
		return WorkScope{}, err
	}
	if !scope.sees(w) {
		return WorkScope{}, workNotFound(kind, id)
	}
	return w, nil
}

// VisibleWork is VisibleWork in its own read transaction: a parent
// authorization check that loads no response (#897, #898).
func (s *Store) VisibleWork(ctx context.Context, kind WorkKind, id int64) (WorkScope, error) {
	return read(ctx, s, func(tx store.Tx) (WorkScope, error) { return VisibleWork(ctx, tx, kind, id) })
}

// guardWork is VisibleWork when ctx has a viewer, else nothing (legacy and
// background work keep their behavior).
func guardWork(ctx context.Context, tx store.Tx, kind WorkKind, id int64) error {
	if _, ok := WorkViewerFrom(ctx); !ok {
		return nil
	}
	_, err := VisibleWork(ctx, tx, kind, id)
	return err
}

// guardTasks guards every task in ids.
func guardTasks(ctx context.Context, tx store.Tx, ids ...int64) error {
	for _, id := range ids {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return err
		}
	}
	return nil
}

// teamProject: with a viewer, project is in the viewer's team; otherwise it
// reads as absent.
func teamProject(ctx context.Context, tx store.Tx, project int64) error {
	v, ok := WorkViewerFrom(ctx)
	if !ok {
		return nil
	}
	team, err := tx.Scopes().ProjectTeam(ctx, project)
	if errors.Is(err, store.ErrNotFound) || err == nil && team != v.TeamID {
		return fmt.Errorf("project %d: %w", project, ErrNotFound)
	}
	return err
}

// teamConnection: with a viewer, connection (0: none) is in the viewer's
// team; otherwise it reads as absent. Destination access is #898's.
func teamConnection(ctx context.Context, tx store.Tx, connection int64) error {
	v, ok := WorkViewerFrom(ctx)
	if !ok || connection == 0 {
		return nil
	}
	team, err := tx.Scopes().ConnectionTeam(ctx, connection)
	if errors.Is(err, store.ErrNotFound) || err == nil && team != v.TeamID {
		return fmt.Errorf("harness connection %d: %w", connection, ErrNotFound)
	}
	return err
}

// ParseVisibility validates a requested visibility ("" = unset).
func ParseVisibility(s string) (Visibility, error) {
	switch v := Visibility(s); v {
	case "", VisibilityTeam, VisibilityPrivate:
		return v, nil
	}
	return "", Invalid("invalid visibility %q (want team|private)", s)
}

// creationScope is new work's visibility and private owner: requested
// ("" = team, principal.CreationVisibility). Private work belongs to the
// viewer's account, never a supplied owner; a viewer without an account
// (machine agent, system) or no viewer cannot create it.
func creationScope(ctx context.Context, requested Visibility) (Visibility, *int64, error) {
	if requested == "" || requested == VisibilityTeam {
		return VisibilityTeam, nil, nil
	}
	if requested != VisibilityPrivate {
		return "", nil, Invalid("invalid visibility %q (want team|private)", requested)
	}
	v, ok := WorkViewerFrom(ctx)
	if !ok || v.AccountID == 0 || v.System {
		return "", nil, Invalid("private work needs a person, or their agent, in a team. An agent on a private socket needs its person's team agent credential (STAGE_AGENT_CREDENTIAL_FILE)")
	}
	owner := v.AccountID
	return VisibilityPrivate, &owner, nil
}

// sameScope: a and b share one team, visibility and owner.
func sameScope(a, b WorkScope) bool {
	return a.TeamID == b.TeamID && a.Visibility == b.Visibility && equalPtr(a.OwnerUserID, b.OwnerUserID)
}

// scopeWord names a scope for a conflict message the viewer may read.
func scopeWord(w WorkScope) string {
	if w.Visibility == VisibilityPrivate {
		return "private"
	}
	return "team work"
}

// scopeConflict: two pieces of work the viewer sees cannot share a tree or a
// need edge (ADR 0033: a tree and its members have one visibility and owner).
func scopeConflict(a string, as WorkScope, b string, bs WorkScope) error {
	return Conflict("%s is %s and %s is %s: a tree, its members and their needs share one visibility (and private owner)", a, scopeWord(as), b, scopeWord(bs))
}

// setCreatedScope gives a newly inserted row (still on its legacy default
// scope: Team, no owner) visibility v and owner.
func setCreatedScope(ctx context.Context, tx store.Tx, kind WorkKind, id int64, v Visibility, owner *int64) error {
	if v == "" || v == VisibilityTeam && owner == nil {
		return nil
	}
	return tx.Scopes().SetWorkScope(ctx, kind, id, v, owner)
}

// linkTask writes the task's tree link into its scope row on a Teams
// request (legacy paths leave it to reconciliation).
func linkTask(ctx context.Context, tx store.Tx, id int64) error {
	if _, ok := WorkViewerFrom(ctx); !ok {
		return nil
	}
	return tx.Scopes().LinkTask(ctx, id)
}

// scopeEdges scopes new need edges on a Teams request.
func scopeEdges(ctx context.Context, tx store.Tx, edges []store.TreeEdge) error {
	if _, ok := WorkViewerFrom(ctx); !ok {
		return nil
	}
	for _, e := range edges {
		if err := tx.Scopes().ScopeNeed(ctx, e.TaskID, e.NeedID); err != nil {
			return err
		}
	}
	return nil
}

// viewerScope is a viewer whose current access was verified in the acting
// transaction.
type viewerScope struct {
	viewer WorkViewer
	// policy is the account's #889 scope (unset for machine and system
	// viewers, which carry no account).
	policy       principal.Scope
	installation principal.InstallationID
}

// currentScope verifies v in tx: the account's current state and active
// membership (and an agent credential's generation) through the #889
// policy constructors.
func currentScope(ctx context.Context, tx store.Tx, v WorkViewer) (viewerScope, error) {
	out := viewerScope{viewer: v}
	if v.TeamID <= 0 {
		return out, ErrNoTeamScope
	}
	if v.AccountID == 0 {
		// A machine agent or a system context: bound to its team only.
		return out, nil
	}
	a := tx.Access()
	state, err := a.Installation(ctx)
	if err != nil {
		return out, err
	}
	out.installation = principal.InstallationID(state.ID)
	if out.installation == "" {
		out.installation = "personal"
	}
	account, err := a.Account(ctx, v.AccountID)
	if errors.Is(err, store.ErrNotFound) {
		return out, ErrNoTeamScope
	}
	if err != nil {
		return out, err
	}
	stored, err := a.AccountMemberships(ctx, v.AccountID)
	if err != nil {
		return out, err
	}
	var memberships []principal.Membership
	for _, m := range stored {
		if v.Agent && v.Generation != nil && m.TeamID == v.TeamID && m.Generation != *v.Generation {
			// The credential was bound to an earlier membership.
			return out, ErrNoTeamScope
		}
		memberships = append(memberships, membershipFact(out.installation, m))
	}
	status, _ := principal.ParseAccountStatus(string(account.Status))
	role, _ := principal.ParseInstanceRole(string(account.Role))
	cred := principal.Credential{
		Account:  principal.Account{Installation: out.installation, ID: principal.AccountID(account.ID), Status: status, Role: role},
		Audience: principal.AudienceBrowser,
	}
	if v.Agent {
		cred.Audience = principal.AudienceAgent
		out.policy, err = principal.AgentScope(cred, principal.TeamID(v.TeamID), memberships)
	} else {
		out.policy, err = principal.HumanScope(cred, principal.TeamID(v.TeamID), memberships)
	}
	if err != nil {
		return out, ErrNoTeamScope
	}
	return out, nil
}

func membershipFact(installation principal.InstallationID, m store.TeamMembership) principal.Membership {
	role, _ := principal.ParseTeamRole(string(m.Role))
	status, _ := principal.ParseMembershipStatus(string(m.Status))
	return principal.Membership{Installation: installation, Team: principal.TeamID(m.TeamID), Account: principal.AccountID(m.UserID), Role: role, Status: status}
}

// sees decides one work scope: CanViewWork for an account, the team and
// Team visibility for a machine agent, the team for a system context.
func (s viewerScope) sees(w WorkScope) bool {
	if w.TeamID != s.viewer.TeamID {
		return false
	}
	if s.viewer.AccountID == 0 {
		return s.viewer.System || w.Visibility == VisibilityTeam
	}
	visibility, err := principal.ParseVisibility(string(w.Visibility))
	if err != nil {
		return false
	}
	// Team work's owner never decides visibility; the policy needs one, so
	// it gets the viewer.
	owner := principal.AccountID(s.viewer.AccountID)
	if visibility == principal.VisibilityPrivate {
		if w.OwnerUserID == nil {
			return false
		}
		owner = principal.AccountID(*w.OwnerUserID)
	}
	return principal.CanViewWork(s.policy, principal.Work{Installation: s.installation, Team: principal.TeamID(w.TeamID), Visibility: visibility, Owner: owner}) == nil
}

// sourceScope is the scope a copy of kind id keeps (duplicate, schedule
// spawn): nil when the source is unscoped (a legacy row awaiting
// reconciliation keeps the legacy default).
func sourceScope(ctx context.Context, tx store.Tx, kind WorkKind, id int64) (*WorkScope, error) {
	w, err := tx.Scopes().WorkScope(ctx, kind, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}
