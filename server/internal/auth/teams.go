package auth

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Teams v1 account operations (docs/adr/0033-teams-v1.md, #891). They take
// the verified actor from the transport and explicit target IDs, load
// current facts in the transaction that acts and decide with the #889
// policy. Until cutover they run only on a server that selected Teams v1.

// Actor is the verified caller: the credential's account and audience.
// Instance and membership management admit people (browser or CLI) only.
type Actor struct {
	UserID   int64
	Audience store.SessionAudience
}

// TeamMembership is one of the actor's own memberships: minimal team
// identity and the membership's role and status.
type TeamMembership struct {
	TeamID   int64
	TeamName string
	Role     store.TeamRole
	Status   store.MembershipStatus
}

// MyTeams is the actor's effective memberships and, separately, whether the
// actor holds instance authority. Instance authority grants no team access.
type MyTeams struct {
	Teams         []TeamMembership
	InstanceAdmin bool
}

// TeamSummary is what instance administration sees of a team: no members,
// invitations or work. Activated reports whether the team has had any
// membership, which closes its first-admin invitation route for good.
type TeamSummary struct {
	ID        int64
	Name      string
	CreatedAt time.Time
	Activated bool
}

func (s *Service) teamsOnly() error {
	if !s.teams.Enabled() {
		return ErrForbidden
	}
	return nil
}

// facts are the actor's current account and memberships, loaded in the
// transaction that acts.
type facts struct {
	state       store.InstallationAccess
	account     store.Account
	credential  principal.Credential
	memberships []principal.Membership
}

// loadFacts reads the installation (locking it for writes) and the actor's
// current account and effective memberships. A pending installation, an
// unknown account and an account that cannot sign in are denied.
func loadFacts(ctx context.Context, r store.Access, actor Actor, lock bool) (facts, error) {
	var state store.InstallationAccess
	var err error
	if lock {
		state, err = r.InstallationForUpdate(ctx)
	} else {
		state, err = r.Installation(ctx)
	}
	if err != nil {
		return facts{}, err
	}
	personal := state.Mode == store.AccessPersonal
	if state.Mode != store.AccessClaimed && !personal {
		return facts{}, ErrForbidden
	}
	account, err := r.Account(ctx, actor.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return facts{}, ErrForbidden
	}
	if err != nil {
		return facts{}, err
	}
	if account.Email == nil && !(personal && account.ID == db.DefaultUser) {
		return facts{}, ErrForbidden
	}
	installation := principal.InstallationID(state.ID)
	if installation == "" {
		// A personal database that never configured access has no
		// installation ID yet; the implicit team is still one scope.
		installation = "personal"
	}
	f := facts{state: state, account: account, credential: principal.Credential{
		Account:  principal.Account{Installation: installation, ID: principal.AccountID(account.ID), Status: accountStatus(account.Status), Role: instanceRole(account.Role)},
		Audience: audience(actor.Audience),
	}}
	stored, err := r.AccountMemberships(ctx, account.ID)
	if err != nil {
		return facts{}, err
	}
	for _, m := range stored {
		f.memberships = append(f.memberships, membershipFact(installation, m))
	}
	return f, nil
}

func membershipFact(installation principal.InstallationID, m store.TeamMembership) principal.Membership {
	return principal.Membership{Installation: installation, Team: principal.TeamID(m.TeamID), Account: principal.AccountID(m.UserID),
		Role: teamRole(m.Role), Status: membershipStatus(m.Status)}
}

func accountStatus(s store.AccountStatus) principal.AccountStatus {
	status, _ := principal.ParseAccountStatus(string(s))
	return status
}

func instanceRole(r store.AccountRole) principal.InstanceRole {
	role, _ := principal.ParseInstanceRole(string(r))
	return role
}

func teamRole(r store.TeamRole) principal.TeamRole {
	role, _ := principal.ParseTeamRole(string(r))
	return role
}

func membershipStatus(s store.MembershipStatus) principal.MembershipStatus {
	status, _ := principal.ParseMembershipStatus(string(s))
	return status
}

func audience(a store.SessionAudience) principal.Audience {
	switch a {
	case store.SessionBrowser:
		return principal.AudienceBrowser
	case store.SessionCLI:
		return principal.AudienceCLI
	case store.SessionAgent:
		return principal.AudienceAgent
	}
	return 0
}

// policyError maps a policy denial onto account copy that discloses
// nothing about other accounts or teams.
func policyError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, principal.ErrTeamForbidden):
		return ErrTeamForbidden
	case errors.Is(err, principal.ErrLastAdmin):
		return ErrLastTeamAdmin
	}
	return ErrForbidden
}

// instanceAuthority admits a claimed installation's active instance admin
// in person.
func instanceAuthority(f facts) (principal.InstanceAuthority, error) {
	if f.state.Mode != store.AccessClaimed {
		return principal.InstanceAuthority{}, ErrForbidden
	}
	a, err := principal.NewInstanceAuthority(f.credential)
	return a, policyError(err)
}

// teamAdminScope admits an active admin of team, in person, to manage its
// memberships and invitations.
func teamAdminScope(f facts, team int64) (principal.Scope, error) {
	if f.state.Mode != store.AccessClaimed {
		return principal.Scope{}, ErrForbidden
	}
	scope, err := principal.HumanScope(f.credential, principal.TeamID(team), f.memberships)
	if err != nil {
		return principal.Scope{}, policyError(err)
	}
	if err := principal.CanManageMembers(scope); err != nil {
		// A member who is not an admin learns nothing new about the team.
		return principal.Scope{}, ErrTeamForbidden
	}
	return scope, nil
}

// activated reports whether a team has ever had a membership. A team is
// activated by its first acceptance and stays activated.
func activated(ctx context.Context, r store.Access, team int64) (bool, error) {
	memberships, err := r.TeamMemberships(ctx, team)
	return len(memberships) > 0, err
}

func existingTeam(ctx context.Context, r store.Access, id int64) (store.Team, error) {
	if id <= 0 {
		return store.Team{}, ErrTeamForbidden
	}
	team, err := r.Team(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.Team{}, ErrTeamForbidden
	}
	return team, err
}

// ListMyTeams lists the actor's effective memberships. In personal mode it
// is user 1's implicit default team.
func (s *Service) ListMyTeams(ctx context.Context, actor Actor) (MyTeams, error) {
	if err := s.teamsOnly(); err != nil {
		return MyTeams{}, err
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) (MyTeams, error) {
		f, err := loadFacts(ctx, r, actor, false)
		if err != nil {
			return MyTeams{}, err
		}
		if f.account.Status != store.AccountActive {
			return MyTeams{}, ErrForbidden
		}
		stored, err := r.AccountMemberships(ctx, f.account.ID)
		if err != nil {
			return MyTeams{}, err
		}
		out := MyTeams{Teams: make([]TeamMembership, 0, len(stored)),
			InstanceAdmin: f.state.Mode == store.AccessClaimed && f.account.Role == store.RoleAdmin}
		for _, m := range stored {
			team, err := r.Team(ctx, m.TeamID)
			if err != nil {
				return MyTeams{}, err
			}
			out.Teams = append(out.Teams, TeamMembership{TeamID: team.ID, TeamName: team.Name, Role: m.Role, Status: m.Status})
		}
		return out, nil
	})
}

// ResolveMembership checks the actor's current membership of one team for
// any credential audience. Unknown teams, teams the actor never joined or
// left, and disabled accounts all fail with ErrTeamForbidden or
// ErrForbidden, with no team metadata.
func (s *Service) ResolveMembership(ctx context.Context, actor Actor, teamID int64) (TeamMembership, error) {
	if err := s.teamsOnly(); err != nil {
		return TeamMembership{}, err
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) (TeamMembership, error) {
		f, err := loadFacts(ctx, r, actor, false)
		if err != nil {
			return TeamMembership{}, err
		}
		if teamID <= 0 {
			return TeamMembership{}, ErrTeamForbidden
		}
		if _, err := principal.AgentScope(f.credential, principal.TeamID(teamID), f.memberships); err != nil {
			return TeamMembership{}, policyError(err)
		}
		m, err := r.ActiveMembership(ctx, teamID, f.account.ID)
		if errors.Is(err, store.ErrNotFound) {
			return TeamMembership{}, ErrTeamForbidden
		}
		if err != nil {
			return TeamMembership{}, err
		}
		team, err := r.Team(ctx, teamID)
		if err != nil {
			return TeamMembership{}, err
		}
		return TeamMembership{TeamID: team.ID, TeamName: team.Name, Role: m.Role, Status: m.Status}, nil
	})
}

// ListTeams is instance administration's view of the installation's teams,
// newest first: names and activation only.
func (s *Service) ListTeams(ctx context.Context, actor Actor, beforeID int64, limit int) ([]TeamSummary, error) {
	if err := s.teamsOnly(); err != nil {
		return nil, err
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) ([]TeamSummary, error) {
		f, err := loadFacts(ctx, r, actor, false)
		if err != nil {
			return nil, err
		}
		if _, err := instanceAuthority(f); err != nil {
			return nil, err
		}
		teams, err := r.ListTeams(ctx, beforeID, pageLimit(limit))
		if err != nil {
			return nil, err
		}
		out := make([]TeamSummary, 0, len(teams))
		for _, t := range teams {
			active, err := activated(ctx, r, t.ID)
			if err != nil {
				return nil, err
			}
			out = append(out, TeamSummary{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, Activated: active})
		}
		return out, nil
	})
}

// CreateTeam provisions an empty team. The instance admin who creates it
// gets no membership; InviteFirstAdmin names its first admin.
func (s *Service) CreateTeam(ctx context.Context, actor Actor, name string) (TeamSummary, error) {
	if err := s.teamsOnly(); err != nil {
		return TeamSummary{}, err
	}
	name, err := validName(name)
	if err != nil {
		return TeamSummary{}, ErrTeamName
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (TeamSummary, error) {
		f, err := loadFacts(ctx, r, actor, true)
		if err != nil {
			return TeamSummary{}, err
		}
		authority, err := instanceAuthority(f)
		if err == nil {
			err = policyError(principal.CanCreateTeam(authority))
		}
		if err != nil {
			return TeamSummary{}, err
		}
		now := s.now()
		team, err := r.InsertTeam(ctx, name, now)
		if err != nil {
			return TeamSummary{}, err
		}
		if err := auditTeam(ctx, r, now, "team_created", &f.account.ID, nil, nil, &team.ID); err != nil {
			return TeamSummary{}, err
		}
		return TeamSummary{ID: team.ID, Name: team.Name, CreatedAt: team.CreatedAt}, nil
	})
}

// InviteFirstAdmin issues the one first-admin invitation of a team that has
// never had a membership, replacing any outstanding one in the same commit.
// The instance admin may name themselves; acceptance still needs their
// explicit action. After the first acceptance the route stays closed.
func (s *Service) InviteFirstAdmin(ctx context.Context, actor Actor, teamID int64, email string) (IssuedTeamInvite, error) {
	if err := s.teamsOnly(); err != nil {
		return IssuedTeamInvite{}, err
	}
	email, err := validEmail(email)
	if err != nil {
		return IssuedTeamInvite{}, err
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (IssuedTeamInvite, error) {
		f, err := loadFacts(ctx, r, actor, true)
		if err != nil {
			return IssuedTeamInvite{}, err
		}
		authority, err := instanceAuthority(f)
		if err != nil {
			return IssuedTeamInvite{}, err
		}
		team, err := existingTeam(ctx, r, teamID)
		if err != nil {
			return IssuedTeamInvite{}, err
		}
		if err := s.firstAdminOpen(ctx, r, f, authority, team.ID); err != nil {
			return IssuedTeamInvite{}, err
		}
		now := s.now()
		if err := r.RevokeTeamInvites(ctx, team.ID, 0, now); err != nil {
			return IssuedTeamInvite{}, err
		}
		return s.issueTeamInvite(ctx, r, f.account.ID, team.ID, store.TeamAdmin, email, nil, now, "team_first_admin_invited")
	})
}

// firstAdminOpen admits an instance admin to a team's first-admin
// invitation while the team has never had a membership.
func (s *Service) firstAdminOpen(ctx context.Context, r store.Access, f facts, authority principal.InstanceAuthority, team int64) error {
	active, err := activated(ctx, r, team)
	if err != nil {
		return err
	}
	if active {
		return ErrTeamActive
	}
	return policyError(principal.CanInviteFirstAdmin(authority, f.credential.Account.Installation, principal.TeamID(team), 0))
}
