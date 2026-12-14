package store

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

// Team scope storage (docs/storage.md "Team scopes", ADR 0033). It holds no
// policy: services (#893 onward) decide who may call what, inside the
// transaction that acts. Until cutover (#911) no production path reads it.

// Visibility of a tree, task, schedule or notification.
type Visibility string

const (
	VisibilityTeam    Visibility = "team"
	VisibilityPrivate Visibility = "private"
)

// WorkKind names a work scope root.
type WorkKind string

const (
	WorkTree     WorkKind = "tree"
	WorkTask     WorkKind = "task"
	WorkSchedule WorkKind = "schedule"
)

// Registration origins: legacy (mapped from a pre-Teams machine or written
// by a legacy path) or registered (a Teams registration, #894).
const (
	RegistrationLegacy     = "legacy"
	RegistrationRegistered = "registered"
)

// Grant origins: legacy (the one team-wide grant preserving pre-Teams
// access) or explicit (an owner's share, #893).
const (
	GrantLegacy   = "legacy"
	GrantExplicit = "explicit"
)

// Automation states of a task or schedule (#899). Unknown is a legacy row
// whose authorizer was never proven.
const (
	AutomationUnknown              = "unknown"
	AutomationAuthorized           = "authorized"
	AutomationConfirmationRequired = "confirmation_required"
	AutomationAccessLost           = "access_lost"
)

// Registration is one machines.id as a registration of one team.
type Registration struct {
	MachineID   int64
	TeamID      int64
	OwnerUserID int64
	// IdentityKey is the team-scoped worker installation identity ("" when
	// unknown or held by another registration of the team).
	IdentityKey    string
	Origin         string
	LegacyAccessAt *time.Time
	CreatedAt      time.Time
}

// ResourceGrant is a machine or connection grant. A nil GranteeUserID is the
// whole team.
type ResourceGrant struct {
	ID         int64
	TeamID     int64
	ResourceID int64 // machine or connection
	// GranteeUserID is nil for the whole team.
	GranteeUserID *int64
	Origin        string
	GrantedBy     *int64
	CreatedAt     time.Time
}

// Automation is a task's or schedule's stored automation authorization.
type Automation struct {
	AuthorizerUserID    *int64
	State               string
	InstructionRevision int64
	ApprovedRevision    *int64
}

// WorkScope is a tree's, task's or schedule's scope row.
type WorkScope struct {
	Kind        WorkKind
	ID          int64
	TeamID      int64
	Visibility  Visibility
	OwnerUserID *int64
	// ProjectID is set for tasks and schedules.
	ProjectID *int64
	// TreeID and ScheduleID are a task's link copies: nil when unlinked or
	// not yet reconciled.
	TreeID     *int64
	ScheduleID *int64
	// Automation is set for tasks and schedules.
	Automation *Automation
}

// WorkScopeFields are a task's, tree's or schedule's stored scope, read with
// the row (nil when unscoped). Visibility and OwnerID are additive response
// fields on Teams servers only: the API clears them on legacy servers.
type WorkScopeFields struct {
	TeamID     *int64      `json:"-"`
	Visibility *Visibility `json:"visibility,omitempty"`
	OwnerID    *int64      `json:"ownerId,omitempty"`
}

// ClearScope drops the scope fields (legacy responses).
func (f *WorkScopeFields) ClearScope() { *f = WorkScopeFields{} }

// WorkViewer restricts work reads to what one viewer may see (ADR 0033
// "Visibility", #896): Team work of TeamID, and private work of TeamID
// owned by AccountID. A nil viewer is unrestricted (legacy servers and
// background work over stored scope). Filters carry it, so a list cursor is
// bound to the team and viewer it was issued for.
type WorkViewer struct {
	TeamID int64 `json:"teamId"`
	// AccountID is the viewer's account (0: none, such as a machine
	// agent, which sees Team work only).
	AccountID int64 `json:"accountId"`
	// System is a team-bound internal context: it sees every row of the
	// team, private included.
	System bool `json:"system,omitempty"`
}

// Sees reports whether v may see work with stored scope f (unscoped work is
// never visible to a viewer).
func (v *WorkViewer) Sees(f WorkScopeFields) bool {
	if v == nil {
		return true
	}
	if f.TeamID == nil || *f.TeamID != v.TeamID || f.Visibility == nil {
		return false
	}
	if v.System || *f.Visibility == VisibilityTeam {
		return true
	}
	return *f.Visibility == VisibilityPrivate && f.OwnerID != nil && v.AccountID > 0 && *f.OwnerID == v.AccountID
}

// TeamSnippet is a team snippet; LegacySnippetID is set on a legacy mirror.
type TeamSnippet struct {
	ID              int64
	TeamID          int64
	Name            string
	Body            string
	ProjectID       *int64
	Origin          string
	LegacySnippetID *int64
}

// ConnectionScope is a not forgotten connection's registration and team.
type ConnectionScope struct {
	ConnectionID int64
	MachineID    int64
	TeamID       int64
	Active       bool
}

// ActiveRun is a task launching, running or needing input on a connection,
// with its current attempt's recorded initiator (nil: a legacy unknown).
type ActiveRun struct {
	TaskID          int64
	Attempt         int
	ConnectionID    int64
	InitiatorUserID *int64
}

// JoinScope is the team a pairing code or enrollment key joins machines
// into and the account that issued it (#894).
type JoinScope struct {
	TeamID       int64
	IssuerUserID int64
}

// IdentityHolder is the registration holding an identity key in a team,
// with its machine's facts.
type IdentityHolder struct {
	MachineID   int64
	OwnerUserID int64
	Origin      string
	Removed     bool
	Label       string
	CreatedBy   int64
}

// ErrRegistrationInUse refuses moving a registration to another team once
// connections are scoped to it.
var ErrRegistrationInUse = errors.New("registration has connections in its team")

// TeamScopes reads and writes team scope rows. Writes keep the schema's
// constraints: a write that would cross teams or give private work a
// non-member owner fails as a foreign-key or check violation, at the latest
// when the transaction commits.
type TeamScopes interface {
	// ProjectTeam is the project's team; ErrNotFound when unscoped.
	ProjectTeam(ctx context.Context, projectID int64) (int64, error)
	// Registration is the machine's registration; ErrNotFound when unmapped.
	Registration(ctx context.Context, machineID int64) (Registration, error)
	// ConnectionTeam is the connection's team; ErrNotFound when unscoped.
	ConnectionTeam(ctx context.Context, connectionID int64) (int64, error)
	// MachineGrants lists the machine's grants by ID.
	MachineGrants(ctx context.Context, machineID int64) ([]ResourceGrant, error)
	// ConnectionGrants lists the connection's grants by ID.
	ConnectionGrants(ctx context.Context, connectionID int64) ([]ResourceGrant, error)
	// PutMachineGrant grants g.ResourceID (a machine) in g.TeamID to
	// g.GranteeUserID (nil: the whole team) as an explicit grant. An
	// identical grant already present is returned unchanged.
	PutMachineGrant(ctx context.Context, g ResourceGrant, at time.Time) (ResourceGrant, error)
	// PutConnectionGrant is PutMachineGrant for a connection.
	PutConnectionGrant(ctx context.Context, g ResourceGrant, at time.Time) (ResourceGrant, error)
	// DeleteMachineGrant removes one of the machine's grants; false when
	// absent.
	DeleteMachineGrant(ctx context.Context, machineID, grantID int64) (bool, error)
	// DeleteConnectionGrant removes one of the connection's grants.
	DeleteConnectionGrant(ctx context.Context, connectionID, grantID int64) (bool, error)
	// TeamRegistrations lists the team's registrations of machines not
	// removed, by machine ID.
	TeamRegistrations(ctx context.Context, teamID int64) ([]Registration, error)
	// TeamConnections lists the team's not forgotten connections, by ID.
	TeamConnections(ctx context.Context, teamID int64) ([]ConnectionScope, error)
	// TeamMachineGrants lists the team's machine grants by ID.
	TeamMachineGrants(ctx context.Context, teamID int64) ([]ResourceGrant, error)
	// TeamConnectionGrants lists the team's connection grants by ID.
	TeamConnectionGrants(ctx context.Context, teamID int64) ([]ResourceGrant, error)
	// DeleteMemberGrants removes every machine and connection grant naming
	// the member in the team (team-wide grants stay) and counts them.
	DeleteMemberGrants(ctx context.Context, teamID, userID int64) (int64, error)
	// SetRegistration makes the machine a registered registration of
	// teamID owned by owner (a member) and removes its legacy team-wide
	// grant; legacy_access_at stays, so reconciliation never reissues it.
	// Moving to another team while connections are scoped to the
	// registration is ErrRegistrationInUse; ErrNotFound when unmapped.
	SetRegistration(ctx context.Context, machineID, teamID, owner int64) error
	// RegistrationByIdentity is the registration of teamID holding a
	// non-empty identity key; ErrNotFound when none. It never reads another
	// team or machines.fingerprint.
	RegistrationByIdentity(ctx context.Context, teamID int64, key string) (IdentityHolder, error)
	// SetIdentityKey sets the machine's registration identity key ("" clears
	// it). A key another registration of the team holds fails as a unique
	// violation.
	SetIdentityKey(ctx context.Context, machineID int64, key string) error
	// PairingScope is the pairing code's team and issuer; ErrNotFound when
	// unscoped or unknown.
	PairingScope(ctx context.Context, codeID int64) (JoinScope, error)
	// SetPairingScope records (or overwrites) the pairing code's team and
	// issuer.
	SetPairingScope(ctx context.Context, codeID int64, s JoinScope) error
	// EnrollmentKeyScope is the enrollment key's team and issuer; ErrNotFound
	// when unscoped or unknown.
	EnrollmentKeyScope(ctx context.Context, keyID int64) (JoinScope, error)
	// SetEnrollmentKeyScope records (or overwrites) the enrollment key's team
	// and issuer.
	SetEnrollmentKeyScope(ctx context.Context, keyID int64, s JoinScope) error
	// TeamEnrollmentKeys lists the enrollment keys of s.TeamID issued by
	// s.IssuerUserID, newest first (only id when nonzero).
	TeamEnrollmentKeys(ctx context.Context, s JoinScope, id int64) ([]EnrollmentKeyRow, error)
	// TeamRemovedMachines lists removed remote machines registered in teamID
	// and owned by owner (a legacy registration: created by owner), most
	// recently removed first (only id when nonzero).
	TeamRemovedMachines(ctx context.Context, teamID, owner, id int64) ([]RemovedMachine, error)
	// ActiveRuns lists tasks launching, running or needing input on the
	// machine's connections, by task ID.
	ActiveRuns(ctx context.Context, machineID int64) ([]ActiveRun, error)
	// WorkScope is the work's scope row; ErrNotFound when unscoped.
	WorkScope(ctx context.Context, kind WorkKind, id int64) (WorkScope, error)
	// SetWorkScope changes a work row's visibility and owner (owner nil for
	// Team). A tree's linked members and their need edges change with it;
	// a task or schedule changes alone, so a linked tree member fails at
	// commit unless its tree changes too. ErrNotFound when unscoped.
	SetWorkScope(ctx context.Context, kind WorkKind, id int64, v Visibility, owner *int64) error
	// PlaceProject moves a project without work or schedules to teamID
	// (legacy creators place it in its connection's team, else the default
	// team; project scoping itself is #895's). Work in the project fails at
	// commit. ErrNotFound when unscoped.
	PlaceProject(ctx context.Context, projectID, teamID int64) error
	// PlaceTree moves a new, memberless tree's scope to teamID (legacy
	// creators place it in the default team). ErrNotFound when unscoped.
	PlaceTree(ctx context.Context, treeID, teamID int64) error
	// LinkTask copies the task's current tree link into its scope row, so
	// the matching keys hold it to the tree's team, visibility and owner
	// from then on (a NULL link is unchecked). ErrNotFound when unscoped.
	LinkTask(ctx context.Context, taskID int64) error
	// ScopeNeed scopes the need edge taskID -> needID with the dependent's
	// scope (a no-op when already scoped); a need of another scope fails at
	// commit.
	ScopeNeed(ctx context.Context, taskID, needID int64) error
	// TeamSnippets lists the team's snippets by name.
	TeamSnippets(ctx context.Context, teamID int64) ([]TeamSnippet, error)
	// TeamDefaultConnection is the team's default connection, ok false when
	// it has none.
	TeamDefaultConnection(ctx context.Context, teamID int64) (id int64, ok bool, err error)
	// ReconcileScopes runs the scope mapping (backfill.MapTeamScopes) in
	// this transaction: it scopes rows legacy paths wrote, fills matching
	// link copies, rebuilds legacy mirrors and counts unresolved rows.
	ReconcileScopes(ctx context.Context, at time.Time) (backfill.ScopeReport, error)
	// Automations reads the stored automation of each scoped task or
	// schedule in ids (kind WorkTask or WorkSchedule); unscoped IDs are
	// absent.
	Automations(ctx context.Context, kind WorkKind, ids []int64) (map[int64]Automation, error)
	// SetAutomation replaces a task's or schedule's stored automation.
	// ErrNotFound when unscoped.
	SetAutomation(ctx context.Context, kind WorkKind, id int64, a Automation) error
	// AuthorizedAutomation lists teamID's automation that may still launch
	// on its own under a stored authorizer (#899): schedules and open,
	// unarchived backlog tasks never launched or returned to backlog, in
	// state authorized, by kind then ID.
	AuthorizedAutomation(ctx context.Context, teamID int64) ([]AutomationRef, error)
}

// AutomationRef names one task or schedule with its stored automation.
type AutomationRef struct {
	Kind WorkKind
	ID   int64
	Automation
}
