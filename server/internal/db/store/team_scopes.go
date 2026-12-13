package store

import (
	"context"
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
	// WorkScope is the work's scope row; ErrNotFound when unscoped.
	WorkScope(ctx context.Context, kind WorkKind, id int64) (WorkScope, error)
	// SetWorkScope changes a work row's visibility and owner (owner nil for
	// Team). A tree's linked members and their need edges change with it;
	// a task or schedule changes alone, so a linked tree member fails at
	// commit unless its tree changes too. ErrNotFound when unscoped.
	SetWorkScope(ctx context.Context, kind WorkKind, id int64, v Visibility, owner *int64) error
	// TeamSnippets lists the team's snippets by name.
	TeamSnippets(ctx context.Context, teamID int64) ([]TeamSnippet, error)
	// TeamDefaultConnection is the team's default connection, ok false when
	// it has none.
	TeamDefaultConnection(ctx context.Context, teamID int64) (id int64, ok bool, err error)
	// ReconcileScopes runs the scope mapping (backfill.MapTeamScopes) in
	// this transaction: it scopes rows legacy paths wrote, fills matching
	// link copies, rebuilds legacy mirrors and counts unresolved rows.
	ReconcileScopes(ctx context.Context, at time.Time) (backfill.ScopeReport, error)
}
