package auth

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Team invitations: bound to one team and one team role, single use,
// seven-day expiry, stored as a secret digest and delivered privately as a
// fragment link. An invitation to an address that already has an account is
// pinned to that account's ID. Neither the link nor a sign-in proves mailbox
// ownership: acceptance never marks an address verified, links identities,
// merges accounts or changes credentials.

// IssuedTeamInvite is a new invitation and its private link. It omits
// whether the address has an account.
type IssuedTeamInvite struct {
	ID        int64
	TeamID    int64
	Email     string
	Role      store.TeamRole
	ExpiresAt time.Time
	Link      Link
}

// TeamInvitation is one row of a team's invitation history.
type TeamInvitation struct {
	ID        int64
	Email     string
	Role      store.TeamRole
	Status    string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// TeamInviteInfo is what the holder of an invitation link may see before
// accepting. Inspection never consumes the invitation.
type TeamInviteInfo struct {
	Email     string
	TeamName  string
	Role      store.TeamRole
	ExpiresAt time.Time
}

func (s *Service) issueTeamInvite(ctx context.Context, r store.Access, issuer, team int64, role store.TeamRole, email string,
	invitee *int64, now time.Time, action string) (IssuedTeamInvite, error) {
	if s.origin == "" {
		return IssuedTeamInvite{}, ErrPublicOrigin
	}
	if invitee == nil {
		known, err := r.AccountByEmail(ctx, email)
		if err == nil {
			invitee = &known.ID
		} else if !errors.Is(err, store.ErrNotFound) {
			return IssuedTeamInvite{}, err
		}
	}
	if invitee != nil {
		if err := notMember(ctx, r, team, *invitee); err != nil {
			return IssuedTeamInvite{}, err
		}
	}
	if _, err := r.OpenTeamInvite(ctx, team, email); err == nil {
		return IssuedTeamInvite{}, ErrInviteExists
	} else if !errors.Is(err, store.ErrNotFound) {
		return IssuedTeamInvite{}, err
	}
	token, digest := newSecret()
	expires := now.Add(inviteLifetime)
	id, err := r.InsertTeamInvite(ctx, digest, store.TeamInvite{TeamID: team, Role: role, IssuerUserID: issuer, Email: email,
		InviteeUserID: invitee, CreatedAt: now, ExpiresAt: expires})
	if err != nil {
		return IssuedTeamInvite{}, err
	}
	if err := auditTeam(ctx, r, now, action, &issuer, invitee, &id, &team); err != nil {
		return IssuedTeamInvite{}, err
	}
	return IssuedTeamInvite{ID: id, TeamID: team, Email: email, Role: role, ExpiresAt: expires,
		Link: Link{Secret{s.origin + grantPath(store.GrantInvite) + "#token=" + token.Reveal()}, expires}}, nil
}

// notMember refuses an invitation for an account that already holds an
// active membership row in the team, whatever its account status.
func notMember(ctx context.Context, r store.Access, team, user int64) error {
	m, err := r.Membership(ctx, team, user)
	if err == nil && m.Status == store.MembershipActive {
		return ErrAlreadyMember
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// inviteManager admits managing a team's invitations: its active team
// admins, or an instance admin while the team has never had a membership.
func (s *Service) inviteManager(ctx context.Context, r store.Access, actor Actor, teamID int64, lock bool) (facts, error) {
	f, err := loadFacts(ctx, r, actor, lock)
	if err != nil {
		return facts{}, err
	}
	team, err := existingTeam(ctx, r, teamID)
	if err != nil {
		return facts{}, err
	}
	active, err := activated(ctx, r, team.ID)
	if err != nil {
		return facts{}, err
	}
	if active {
		_, err = teamAdminScope(f, team.ID)
		return f, err
	}
	authority, err := instanceAuthority(f)
	if err == nil {
		err = s.firstAdminOpen(ctx, r, f, authority, team.ID)
	}
	if err != nil {
		return facts{}, ErrTeamForbidden
	}
	return f, nil
}

func validTeamRole(role store.TeamRole) error {
	if !role.Valid() {
		return ErrRole
	}
	return nil
}

// InviteMember lets a team admin invite an address to the team with a team
// role. The outcome does not reveal whether the address has an account.
func (s *Service) InviteMember(ctx context.Context, actor Actor, teamID int64, email string, role store.TeamRole) (IssuedTeamInvite, error) {
	if err := s.teamsOnly(); err != nil {
		return IssuedTeamInvite{}, err
	}
	if err := validTeamRole(role); err != nil {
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
		if _, err := existingTeam(ctx, r, teamID); err != nil {
			return IssuedTeamInvite{}, err
		}
		if _, err := teamAdminScope(f, teamID); err != nil {
			return IssuedTeamInvite{}, err
		}
		return s.issueTeamInvite(ctx, r, f.account.ID, teamID, role, email, nil, s.now(), "team_invite_issued")
	})
}

// ListTeamInvites lists a team's invitation history, newest first.
func (s *Service) ListTeamInvites(ctx context.Context, actor Actor, teamID, beforeID int64, limit int) ([]TeamInvitation, error) {
	if err := s.teamsOnly(); err != nil {
		return nil, err
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) ([]TeamInvitation, error) {
		if _, err := s.inviteManager(ctx, r, actor, teamID, false); err != nil {
			return nil, err
		}
		grants, err := r.ListTeamInvites(ctx, teamID, beforeID, pageLimit(limit))
		if err != nil {
			return nil, err
		}
		now := s.now()
		out := make([]TeamInvitation, 0, len(grants))
		for _, g := range grants {
			out = append(out, TeamInvitation{ID: g.ID, Email: deref(g.Email), Role: derefRole(g.TeamRole), Status: grantState(g, now),
				CreatedAt: g.CreatedAt, ExpiresAt: g.ExpiresAt})
		}
		return out, nil
	})
}

func grantState(g store.AuthGrant, now time.Time) string {
	switch {
	case g.ConsumedAt != nil:
		return "used"
	case g.RevokedAt != nil:
		return "revoked"
	case !now.Before(g.ExpiresAt):
		return "expired"
	}
	return "pending"
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefRole(r *store.TeamRole) store.TeamRole {
	if r == nil {
		return ""
	}
	return *r
}

// openTeamInvite selects an unconsumed, unrevoked (possibly expired)
// invitation of the given team.
func openTeamInvite(ctx context.Context, r store.Access, teamID, grantID int64) (store.AuthGrant, error) {
	g, err := r.TeamInviteByID(ctx, grantID)
	if errors.Is(err, store.ErrNotFound) || err == nil && (g.TeamID == nil || *g.TeamID != teamID || g.Email == nil ||
		g.TeamRole == nil || g.ConsumedAt != nil || g.RevokedAt != nil) {
		return store.AuthGrant{}, ErrInvite
	}
	return g, err
}

// ReplaceTeamInvite revokes an open invitation and issues a new link for
// the same team, role and address in one commit; the old link stops
// working. A pinned account stays pinned; an address registered since
// issuance is pinned to that account now.
func (s *Service) ReplaceTeamInvite(ctx context.Context, actor Actor, teamID, grantID int64) (IssuedTeamInvite, error) {
	if err := s.teamsOnly(); err != nil {
		return IssuedTeamInvite{}, err
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (IssuedTeamInvite, error) {
		f, err := s.inviteManager(ctx, r, actor, teamID, true)
		if err != nil {
			return IssuedTeamInvite{}, err
		}
		old, err := openTeamInvite(ctx, r, teamID, grantID)
		if err != nil {
			return IssuedTeamInvite{}, err
		}
		now := s.now()
		if err := r.RevokeGrant(ctx, old.ID, now); err != nil {
			return IssuedTeamInvite{}, err
		}
		return s.issueTeamInvite(ctx, r, f.account.ID, teamID, *old.TeamRole, *old.Email, old.InviteeUserID, now, "team_invite_replaced")
	})
}

// RevokeTeamInvite revokes one open invitation of a team.
func (s *Service) RevokeTeamInvite(ctx context.Context, actor Actor, teamID, grantID int64) error {
	if err := s.teamsOnly(); err != nil {
		return err
	}
	return s.db.WriteAccess(ctx, func(r store.Access) error {
		f, err := s.inviteManager(ctx, r, actor, teamID, true)
		if err != nil {
			return err
		}
		old, err := openTeamInvite(ctx, r, teamID, grantID)
		if err != nil {
			return err
		}
		now := s.now()
		if err := r.RevokeGrant(ctx, old.ID, now); err != nil {
			return err
		}
		return auditTeam(ctx, r, now, "team_invite_revoked", &f.account.ID, old.InviteeUserID, &old.ID, &teamID)
	})
}

// usableTeamInvite reads the invitation behind a token: scoped, unconsumed,
// unrevoked and unexpired.
func usableTeamInvite(ctx context.Context, r store.Access, digest store.TokenDigest, now time.Time) (store.AuthGrant, error) {
	g, err := r.TeamInvite(ctx, digest)
	if errors.Is(err, store.ErrNotFound) || err == nil && (g.TeamID == nil || g.TeamRole == nil || g.Email == nil ||
		g.ConsumedAt != nil || g.RevokedAt != nil || now.Before(g.CreatedAt) || !now.Before(g.ExpiresAt)) {
		return store.AuthGrant{}, ErrInvite
	}
	return g, err
}

// InspectTeamInvite lets a link holder see the invitation before deciding.
func (s *Service) InspectTeamInvite(ctx context.Context, token string) (TeamInviteInfo, error) {
	if err := s.teamsOnly(); err != nil {
		return TeamInviteInfo{}, err
	}
	digest, ok := tokenDigest(token)
	if !ok {
		return TeamInviteInfo{}, ErrInvite
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) (TeamInviteInfo, error) {
		state, err := r.Installation(ctx)
		if err != nil {
			return TeamInviteInfo{}, err
		}
		if state.Mode != store.AccessClaimed {
			return TeamInviteInfo{}, ErrInvite
		}
		g, err := usableTeamInvite(ctx, r, digest, s.now())
		if err != nil {
			return TeamInviteInfo{}, err
		}
		team, err := r.Team(ctx, *g.TeamID)
		if err != nil {
			return TeamInviteInfo{}, err
		}
		return TeamInviteInfo{Email: *g.Email, TeamName: team.Name, Role: *g.TeamRole, ExpiresAt: g.ExpiresAt}, nil
	})
}

// issuerStillAuthorized rechecks, at acceptance, that whoever issued the
// invitation still could: an active admin of its team; while the team has
// never had a membership, an active instance admin issuing its first admin;
// or an active instance admin's legacy invitation to the default team as a
// member. A first-admin invitation is useless once the team is activated.
func issuerStillAuthorized(ctx context.Context, r store.Access, g store.AuthGrant) error {
	if g.IssuerUserID == nil {
		return ErrInvite
	}
	issuer, err := activeAccount(ctx, r, *g.IssuerUserID, ErrInvite)
	if err != nil {
		return err
	}
	team, role := *g.TeamID, *g.TeamRole
	active, err := activated(ctx, r, team)
	if err != nil {
		return err
	}
	if !active {
		if role == store.TeamAdmin && issuer.Role == store.RoleAdmin {
			return nil
		}
		return ErrInvite
	}
	m, err := r.ActiveMembership(ctx, team, issuer.ID)
	if err == nil && m.Role == store.TeamAdmin {
		return nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if role == store.TeamMember && issuer.Role == store.RoleAdmin {
		def, err := r.DefaultTeam(ctx)
		if err != nil {
			return err
		}
		if def.ID == team {
			return nil
		}
	}
	return ErrInvite
}

// AcceptTeamInvite is an existing account's explicit acceptance. It needs
// the invitation secret and the actor's current credential (a person, not
// an agent), rechecked in this transaction: the actor must be the pinned
// account or, for an invitation issued before the address had an account,
// the account whose login is that address. A typed address is never
// consulted. An existing membership is refused and keeps its role.
func (s *Service) AcceptTeamInvite(ctx context.Context, actor Actor, token string) (TeamMembership, error) {
	if err := s.teamsOnly(); err != nil {
		return TeamMembership{}, err
	}
	if actor.Audience != store.SessionBrowser && actor.Audience != store.SessionCLI {
		return TeamMembership{}, ErrForbidden
	}
	digest, ok := tokenDigest(token)
	if !ok {
		return TeamMembership{}, ErrInvite
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (TeamMembership, error) {
		if err := lockedMode(ctx, r, store.AccessClaimed, ErrInvite); err != nil {
			return TeamMembership{}, err
		}
		now := s.now()
		g, err := usableTeamInvite(ctx, r, digest, now)
		if err != nil {
			return TeamMembership{}, err
		}
		account, err := activeAccount(ctx, r, actor.UserID, ErrSession)
		if err != nil {
			return TeamMembership{}, err
		}
		if g.InviteeUserID != nil && *g.InviteeUserID != account.ID ||
			g.InviteeUserID == nil && store.EmailKey(*account.Email) != store.EmailKey(*g.Email) {
			return TeamMembership{}, ErrInvite
		}
		if err := issuerStillAuthorized(ctx, r, g); err != nil {
			return TeamMembership{}, err
		}
		team := *g.TeamID
		if err := notMember(ctx, r, team, account.ID); err != nil {
			return TeamMembership{}, err
		}
		if _, err := r.ConsumeTeamInvite(ctx, digest, team, *g.TeamRole, now); errors.Is(err, store.ErrNotFound) {
			return TeamMembership{}, ErrInvite
		} else if err != nil {
			return TeamMembership{}, err
		}
		m, err := r.PutMembership(ctx, store.TeamMembership{TeamID: team, UserID: account.ID, Role: *g.TeamRole, Status: store.MembershipActive}, now)
		if err != nil {
			return TeamMembership{}, err
		}
		if err := auditTeam(ctx, r, now, "team_invite_accepted", &account.ID, &account.ID, &g.ID, &team); err != nil {
			return TeamMembership{}, err
		}
		t, err := r.Team(ctx, team)
		if err != nil {
			return TeamMembership{}, err
		}
		return TeamMembership{TeamID: t.ID, TeamName: t.Name, Role: m.Role, Status: m.Status}, nil
	})
}

// RedeemTeamInvite creates one login for an address with no account and
// its membership, credential and browser session in one commit. An
// invitation pinned to an account, or an address that gained an account
// since issuance, needs sign-in and acceptance instead; the invitation
// stays usable.
func (s *Service) RedeemTeamInvite(ctx context.Context, token, name, password string) (SignInResult, error) {
	if err := s.teamsOnly(); err != nil {
		return SignInResult{}, err
	}
	digest, ok := tokenDigest(token)
	if !ok {
		return SignInResult{}, ErrInvite
	}
	if _, err := withAccess(s.db.ReadAccess, ctx, func(r store.Access) (store.AuthGrant, error) {
		g, err := usableTeamInvite(ctx, r, digest, s.now())
		if err == nil && g.InviteeUserID != nil {
			err = ErrInviteSignIn
		}
		return g, err
	}); err != nil {
		return SignInResult{}, err
	}
	name, err := validName(name)
	if err != nil {
		return SignInResult{}, err
	}
	verifier, err := s.hashPassword(ctx, password)
	if err != nil {
		return SignInResult{}, err
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (SignInResult, error) {
		if err := lockedMode(ctx, r, store.AccessClaimed, ErrInvite); err != nil {
			return SignInResult{}, err
		}
		now := s.now()
		g, err := usableTeamInvite(ctx, r, digest, now)
		if err != nil {
			return SignInResult{}, err
		}
		if g.InviteeUserID != nil {
			return SignInResult{}, ErrInviteSignIn
		}
		if err := emailAvailable(ctx, r, *g.Email); errors.Is(err, ErrAccountExists) {
			return SignInResult{}, ErrInviteSignIn
		} else if err != nil {
			return SignInResult{}, err
		}
		if err := issuerStillAuthorized(ctx, r, g); err != nil {
			return SignInResult{}, err
		}
		team := *g.TeamID
		if _, err := r.ConsumeTeamInvite(ctx, digest, team, *g.TeamRole, now); errors.Is(err, store.ErrNotFound) {
			return SignInResult{}, ErrInvite
		} else if err != nil {
			return SignInResult{}, err
		}
		id, err := r.InsertMember(ctx, store.AccountInput{DisplayName: name, Email: *g.Email})
		if err != nil {
			return SignInResult{}, err
		}
		if err := r.InsertLocalCredential(ctx, id, verifier); err != nil {
			return SignInResult{}, err
		}
		if _, err := r.PutMembership(ctx, store.TeamMembership{TeamID: team, UserID: id, Role: *g.TeamRole, Status: store.MembershipActive}, now); err != nil {
			return SignInResult{}, err
		}
		if err := auditTeam(ctx, r, now, "team_invite_redeemed", &id, &id, &g.ID, &team); err != nil {
			return SignInResult{}, err
		}
		account, err := r.Account(ctx, id)
		if err != nil {
			return SignInResult{}, err
		}
		return insertSession(ctx, r, account, store.SessionBrowser, now)
	})
}
