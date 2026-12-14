package backfill

import (
	"context"
	"time"
)

// DefaultTeam is migration 0081: the installation's default team and its
// memberships (docs/adr/0033-teams-v1.md, docs/storage.md "Teams").
var DefaultTeam = Step{Version: 81, Name: "default_team"}

// DefaultTeamName is the default team's display name. It is presentation;
// installation_teams.default_team_id is the identity.
const DefaultTeamName = "Default"

// Account is a user row as the default team mapping reads it: every user,
// including the email-less user 1, with its instance role ("admin" or
// "member"). Account status is not mapped: a disabled account keeps an
// active membership and its account status gates effective authority.
type Account struct {
	ID   int64
	Role string
}

// DefaultTeamPort is the query port of the default team mapping. Migrations
// 0081 and 0088 (the Teams cutover) each implement it inside their own
// transaction.
type DefaultTeamPort interface {
	// DefaultTeamID is the installation's default team, ok false before one
	// exists.
	DefaultTeamID(ctx context.Context) (id int64, ok bool, err error)
	// CreateDefaultTeam inserts a team and maps the installation to it.
	CreateDefaultTeam(ctx context.Context, name string, at time.Time) (int64, error)
	// Accounts lists every user by ID.
	Accounts(ctx context.Context) ([]Account, error)
	// PutDefaultMembership makes userID an active member of teamID with
	// role, bumping the membership generation when role or status changes.
	PutDefaultMembership(ctx context.Context, teamID, userID int64, role string, at time.Time) error
	// BindUnscopedInvites binds every unscoped invitation to teamID with the
	// member role, keeping digests, expiry, consumption and revocation. An
	// open unscoped invitation that would duplicate an open invitation of
	// teamID for the same address is revoked at at instead.
	BindUnscopedInvites(ctx context.Context, teamID int64, at time.Time) error
}

// SeedDefaultTeam creates the default team once per installation: every
// account becomes an active member, admins as team admins, and existing
// invitations bind to the team as members. With a default team already in
// place it changes nothing. It creates no login and consumes no grant.
func SeedDefaultTeam(ctx context.Context, p DefaultTeamPort, at time.Time) error {
	if _, ok, err := p.DefaultTeamID(ctx); err != nil || ok {
		return err
	}
	_, err := MapDefaultTeam(ctx, p, at)
	return err
}

// MapDefaultTeam creates the default team if it is missing, then maps the
// current accounts and unscoped invitations onto it. Repeating it converges
// on the same rows. It returns the default team.
func MapDefaultTeam(ctx context.Context, p DefaultTeamPort, at time.Time) (int64, error) {
	team, ok, err := p.DefaultTeamID(ctx)
	if err != nil {
		return 0, err
	}
	if !ok {
		if team, err = p.CreateDefaultTeam(ctx, DefaultTeamName, at); err != nil {
			return 0, err
		}
	}
	accounts, err := p.Accounts(ctx)
	if err != nil {
		return 0, err
	}
	for _, a := range accounts {
		if err := p.PutDefaultMembership(ctx, team, a.ID, TeamRole(a.Role), at); err != nil {
			return 0, err
		}
	}
	return team, p.BindUnscopedInvites(ctx, team, at)
}

// TeamRole maps an instance role to the default team role: admins become
// team admins, everyone else a member.
func TeamRole(instanceRole string) string {
	if instanceRole == "admin" {
		return "admin"
	}
	return "member"
}
