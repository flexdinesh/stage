package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/text/cases"
)

type AccessMode string

const (
	AccessPersonal AccessMode = "personal"
	AccessPending  AccessMode = "setup_pending"
	AccessClaimed  AccessMode = "claimed"
)

type InstallationAccess struct {
	ID        string
	Mode      AccessMode
	ClaimedAt *time.Time
}

type AccountRole string

const (
	RoleAdmin  AccountRole = "admin"
	RoleMember AccountRole = "member"
)

type AccountStatus string

const (
	AccountActive   AccountStatus = "active"
	AccountDisabled AccountStatus = "disabled"
)

// Account is the sign-in record. Operational user lookups use User, which
// has no login address.
type Account struct {
	User
	Email           *string
	EmailVerifiedAt *time.Time
	Role            AccountRole
	Status          AccountStatus
}

type AccountInput struct {
	DisplayName string
	Email       string
}

// EmailKey is the unique login key on either engine. Store the trimmed
// submitted address separately for presentation.
func EmailKey(email string) string {
	return cases.Fold().String(strings.TrimSpace(email))
}

type SessionAudience string

const (
	SessionBrowser SessionAudience = "browser"
	SessionCLI     SessionAudience = "cli"
	SessionAgent   SessionAudience = "agent"
)

// TokenDigest is the SHA-256 digest of an opaque credential. The repository
// never receives the raw credential.
type TokenDigest [32]byte

// AuthSession is a credential. TeamID and MembershipGeneration bind an
// agent credential to one team membership generation (#892); both are nil
// for browser and CLI sessions and for legacy agent credentials, which
// never carry team access.
type AuthSession struct {
	ID                   int64
	UserID               int64
	Audience             SessionAudience
	CreatedAt            time.Time
	ExpiresAt            time.Time
	IdleExpiresAt        *time.Time
	TeamID               *int64
	MembershipGeneration *int64
}

type GrantPurpose string

const (
	GrantSetup         GrantPurpose = "setup"
	GrantInvite        GrantPurpose = "invite"
	GrantPasswordReset GrantPurpose = "password_reset"
)

// A nil issuer denotes the local installation owner. For an invitation,
// Email is the fixed recipient, TeamID and TeamRole its scope, and
// InviteeUserID the known account it is bound to, if any. A reset instead
// binds TargetUserID. Setup and reset grants are never scoped.
type AuthGrant struct {
	ID            int64
	Purpose       GrantPurpose
	IssuerUserID  *int64
	Email         *string
	TargetUserID  *int64
	TeamID        *int64
	TeamRole      *TeamRole
	InviteeUserID *int64
	CreatedAt     time.Time
	ExpiresAt     time.Time
	ConsumedAt    *time.Time
	RevokedAt     *time.Time
}

// TeamRole is an account's role in one team (docs/adr/0033-teams-v1.md).
// The instance role stays Account.Role.
type TeamRole string

const (
	TeamAdmin  TeamRole = "admin"
	TeamMember TeamRole = "member"
)

// Valid reports whether r is a team role.
func (r TeamRole) Valid() bool { return r == TeamAdmin || r == TeamMember }

type MembershipStatus string

const (
	MembershipActive  MembershipStatus = "active"
	MembershipRemoved MembershipStatus = "removed"
)

// Team is an isolated data scope inside the installation. Name is
// presentation; ID is the identity.
type Team struct {
	ID        int64
	Name      string
	CreatedAt time.Time
}

// TeamMembership is an account's role and status in one team. Generation
// grows with every role or status change, so a credential bound to an older
// generation no longer matches.
type TeamMembership struct {
	TeamID     int64
	UserID     int64
	Role       TeamRole
	Status     MembershipStatus
	Generation int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// TeamInvite is the input of a team-scoped invitation: always one team and
// one team role. InviteeUserID binds it to a known account.
type TeamInvite struct {
	TeamID        int64
	Role          TeamRole
	IssuerUserID  int64
	Email         string
	InviteeUserID *int64
	CreatedAt     time.Time
	ExpiresAt     time.Time
}

// ErrUnscopedInvite rejects a team invitation without a team or team role.
var ErrUnscopedInvite = errors.New("an invitation needs a team and a team role")

// AccessAudit records a committed access-management action. A nil actor is
// the local installation owner. Grant IDs remain meaningful after a copy
// discards the grants themselves.
type AccessAudit struct {
	Action       string
	ActorUserID  *int64
	TargetUserID *int64
	GrantID      *int64
	// TeamID is the team a Teams v1 action concerns, nil for instance and
	// legacy actions.
	TeamID    *int64
	CreatedAt time.Time
}

// Access is the transactional storage contract for installation and sign-in
// state. Take InstallationForUpdate before changing installation mode or
// making account changes that depend on shared invariants.
type Access interface {
	Installation(context.Context) (InstallationAccess, error)
	InstallationForUpdate(context.Context) (InstallationAccess, error)
	// InstallationForShare reads the installation and holds it against
	// InstallationForUpdate until commit: a write that authorizes from current
	// access (a launch approval, #898) is serialized with access changes
	// (grant revocation, membership changes), which take it for update.
	InstallationForShare(context.Context) (InstallationAccess, error)
	InitializeInstallation(context.Context, string, AccessMode) error
	MarkClaimed(context.Context, time.Time) error

	Account(context.Context, int64) (Account, error)
	AccountByEmail(context.Context, string) (Account, error)
	// ListAccounts includes disabled sign-in accounts, newest ID first.
	// Pass beforeID zero for the first page.
	ListAccounts(ctx context.Context, beforeID int64, limit int) ([]Account, error)
	ClaimOwner(context.Context, AccountInput) error
	InsertMember(context.Context, AccountInput) (int64, error)
	InsertLocalCredential(context.Context, int64, string) error
	LocalVerifier(context.Context, int64) (string, error)
	UpdateLocalVerifier(context.Context, int64, string) error
	UpdateDisplayName(context.Context, int64, string) error
	CountActiveAdmins(context.Context) (int, error)
	SetAccountRole(context.Context, int64, AccountRole) error
	DisableAccount(context.Context, int64) error

	InsertSession(context.Context, TokenDigest, AuthSession) (int64, error)
	// ActiveSession matches the exact audience and an active user. Both
	// deadlines must be in the future and the session must be unrevoked.
	ActiveSession(context.Context, TokenDigest, SessionAudience, time.Time) (AuthSession, error)
	// ExtendSessionIdle only extends an active idle deadline, capped at the
	// absolute expiry, and cannot revive an expired or revoked credential.
	ExtendSessionIdle(context.Context, int64, time.Time, time.Time) error
	RevokeSession(context.Context, int64, int64, time.Time) error
	RevokeUserSessions(context.Context, int64, time.Time) error
	RevokeUserAudience(context.Context, int64, SessionAudience, time.Time) error

	InsertGrant(context.Context, TokenDigest, AuthGrant) (int64, error)
	Grant(context.Context, TokenDigest, GrantPurpose) (AuthGrant, error)
	GrantByID(context.Context, int64) (AuthGrant, error)
	// OpenGrant selects the unconsumed, unrevoked row, including expired
	// rows. Use email for invitations and targetUserID for password resets.
	OpenGrant(ctx context.Context, purpose GrantPurpose, email string, targetUserID int64) (AuthGrant, error)
	// ListInvites includes invite history, newest ID first. Pass beforeID
	// zero for the first page.
	ListInvites(ctx context.Context, beforeID int64, limit int) ([]AuthGrant, error)
	// ConsumeGrant succeeds once and returns ErrNotFound for an unusable
	// grant. Call in the same write transaction as the operation it grants.
	ConsumeGrant(context.Context, TokenDigest, GrantPurpose, time.Time) (AuthGrant, error)
	RevokeGrant(context.Context, int64, time.Time) error

	InsertAccessAudit(context.Context, AccessAudit) error
	DiscardTransientAccess(context.Context) error

	TeamAccess
}

// TeamAccess is the Teams v1 storage (docs/storage.md "Teams"). It holds no
// policy: services decide who may call what. Effective reads count only an
// active membership of an active account that can sign in (a login address,
// or user 1 in personal mode), so a pending installation grants nothing
// before its claim. The legacy paths keep reading Account.Role and status
// until cutover.
type TeamAccess interface {
	// DefaultTeam is the installation's default team, the scope every
	// pre-Teams record migrates into (#890).
	DefaultTeam(context.Context) (Team, error)
	Team(context.Context, int64) (Team, error)
	InsertTeam(ctx context.Context, name string, at time.Time) (Team, error)
	// ListTeams lists teams, newest ID first. Pass beforeID zero for the
	// first page.
	ListTeams(ctx context.Context, beforeID int64, limit int) ([]Team, error)

	// Membership is the stored row in any status.
	Membership(ctx context.Context, teamID, userID int64) (TeamMembership, error)
	// ActiveMembership is the effective membership, ErrNotFound otherwise.
	ActiveMembership(ctx context.Context, teamID, userID int64) (TeamMembership, error)
	// AccountMemberships lists an account's effective memberships by team.
	AccountMemberships(ctx context.Context, userID int64) ([]TeamMembership, error)
	// HasRemovedMembership reports whether the account has any membership
	// row in the removed status. Request scoping (#892) never infers a sole
	// team for such an account.
	HasRemovedMembership(ctx context.Context, userID int64) (bool, error)
	// TeamMemberships lists every stored membership of a team by user.
	TeamMemberships(ctx context.Context, teamID int64) ([]TeamMembership, error)
	// PutMembership inserts or updates one membership, leaving the account's
	// other memberships untouched. A role or status change bumps the
	// generation. It returns the stored row.
	PutMembership(ctx context.Context, m TeamMembership, at time.Time) (TeamMembership, error)
	// CountActiveTeamAdmins counts a team's effective admins.
	CountActiveTeamAdmins(ctx context.Context, teamID int64) (int, error)

	// InsertTeamInvite stores a scoped invitation. Zero team or an invalid
	// role fails with ErrUnscopedInvite; an open invitation of the same team
	// for the same address is a unique violation.
	InsertTeamInvite(context.Context, TokenDigest, TeamInvite) (int64, error)
	// OpenTeamInvite selects a team's unconsumed, unrevoked invitation for
	// an address, including expired rows.
	OpenTeamInvite(ctx context.Context, teamID int64, email string) (AuthGrant, error)
	// ConsumeTeamInvite succeeds once, only for an unexpired invitation of
	// that team and role, and returns ErrNotFound otherwise.
	ConsumeTeamInvite(ctx context.Context, digest TokenDigest, teamID int64, role TeamRole, now time.Time) (AuthGrant, error)
	// TeamInvite and TeamInviteByID select a scoped invitation of any team
	// in any state; unscoped invitations and other grants are ErrNotFound.
	TeamInvite(context.Context, TokenDigest) (AuthGrant, error)
	TeamInviteByID(context.Context, int64) (AuthGrant, error)
	// ListTeamInvites lists one team's invitation history, newest ID first.
	ListTeamInvites(ctx context.Context, teamID, beforeID int64, limit int) ([]AuthGrant, error)
	// RevokeTeamInvites revokes open scoped invitations of teamID issued by
	// issuerID. Zero matches any team or any issuer; both zero fails with
	// ErrUnscopedInvite.
	RevokeTeamInvites(ctx context.Context, teamID, issuerID int64, at time.Time) error

	// ActiveTeamAgentSession matches an agent credential bound to teamID at
	// its account's current effective membership generation. Unbound
	// (legacy) agent credentials never match.
	ActiveTeamAgentSession(ctx context.Context, digest TokenDigest, teamID int64, now time.Time) (AuthSession, error)
	// RevokeTeamSessions revokes an account's credentials bound to teamID.
	RevokeTeamSessions(ctx context.Context, teamID, userID int64, at time.Time) error

	// MapDefaultTeam creates the default team if missing and maps every
	// current account (instance admins as team admins) and unscoped
	// invitation onto it. It returns the default team's ID.
	MapDefaultTeam(ctx context.Context, at time.Time) (int64, error)
	// TeamsReconciledAt is when the one-time Teams reconciliation committed,
	// nil before.
	TeamsReconciledAt(context.Context) (*time.Time, error)
	MarkTeamsReconciled(context.Context, time.Time) error
}
