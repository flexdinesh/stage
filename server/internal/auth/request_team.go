package auth

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/rollout"
)

// Request scoping (docs/adr/0033-teams-v1.md "Wire contract", #892). The
// transport parses the client's selector; these operations decide which
// team one admitted request acts in from the verified credential and the
// account's current memberships, in one transaction. Selection is
// client-local: nothing here stores a current team.

// ErrTeamRequired refuses a request without a selector from an account that
// has more than one team, or that has left or been removed from a team.
const ErrTeamRequired = userError("Choose a team for this request.")

// RequestTeam is the verified team of one request. Role is empty for a
// machine agent, which carries no account. Default reports whether it is
// the installation's default team, the one scope every unconverted route
// serves until its slice lands.
type RequestTeam struct {
	TeamID   int64
	TeamName string
	Role     store.TeamRole
	Default  bool
}

// Teams is the server's Teams v1 selection this service was composed with.
func (s *Service) Teams() rollout.Teams { return s.teams }

// ResolveRequestTeam resolves the team of a request admitted with actor's
// credential. token is the raw credential (needed to read an agent
// credential's binding); selected is the client's selector, zero for none.
//
//   - An agent credential acts only in the team it is bound to, at its
//     membership generation. A selector cannot override the binding, and an
//     unbound (legacy) agent credential has no team.
//   - Otherwise a selector names the team; without one, an account resolves
//     to its sole active membership, unless it has ever been removed from a
//     team (ErrTeamRequired: the remaining team is never chosen for it).
//
// Unknown teams, teams the account is not an active member of and stale
// selections fail with ErrTeamForbidden, disclosing nothing.
func (s *Service) ResolveRequestTeam(ctx context.Context, actor Actor, token string, selected int64) (RequestTeam, error) {
	if err := s.teamsOnly(); err != nil {
		return RequestTeam{}, err
	}
	if selected < 0 {
		return RequestTeam{}, ErrTeamForbidden
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) (RequestTeam, error) {
		f, err := loadFacts(ctx, r, actor, false)
		if err != nil {
			return RequestTeam{}, err
		}
		team := selected
		switch {
		case actor.Audience == store.SessionAgent:
			if team, err = s.agentBinding(ctx, r, token, selected); err != nil {
				return RequestTeam{}, err
			}
		case team == 0:
			if team, err = soleTeam(ctx, r, f.account.ID); err != nil {
				return RequestTeam{}, err
			}
		}
		return requestTeam(ctx, r, f, team)
	})
}

// agentBinding is the team an agent credential is bound to at its
// account's current membership generation.
func (s *Service) agentBinding(ctx context.Context, r store.Access, token string, selected int64) (int64, error) {
	digest, ok := tokenDigest(token)
	if !ok {
		return 0, ErrSession
	}
	now := s.now()
	session, err := r.ActiveSession(ctx, digest, store.SessionAgent, now)
	if errors.Is(err, store.ErrNotFound) {
		return 0, ErrSession
	}
	if err != nil {
		return 0, err
	}
	if session.TeamID == nil || selected != 0 && selected != *session.TeamID {
		return 0, ErrTeamForbidden
	}
	if _, err := r.ActiveTeamAgentSession(ctx, digest, *session.TeamID, now); errors.Is(err, store.ErrNotFound) {
		return 0, ErrTeamForbidden
	} else if err != nil {
		return 0, err
	}
	return *session.TeamID, nil
}

// soleTeam is the team a request without a selector resolves to.
func soleTeam(ctx context.Context, r store.Access, userID int64) (int64, error) {
	memberships, err := r.AccountMemberships(ctx, userID)
	if err != nil {
		return 0, err
	}
	switch {
	case len(memberships) == 0:
		return 0, ErrTeamForbidden
	case len(memberships) > 1:
		return 0, ErrTeamRequired
	}
	removed, err := r.HasRemovedMembership(ctx, userID)
	if err != nil {
		return 0, err
	}
	if removed {
		return 0, ErrTeamRequired
	}
	return memberships[0].TeamID, nil
}

// requestTeam admits the account to team with the #889 policy and reads its
// current membership.
func requestTeam(ctx context.Context, r store.Access, f facts, team int64) (RequestTeam, error) {
	if team <= 0 {
		return RequestTeam{}, ErrTeamForbidden
	}
	if _, err := principal.AgentScope(f.credential, principal.TeamID(team), f.memberships); err != nil {
		return RequestTeam{}, policyError(err)
	}
	m, err := r.ActiveMembership(ctx, team, f.account.ID)
	if errors.Is(err, store.ErrNotFound) {
		return RequestTeam{}, ErrTeamForbidden
	}
	if err != nil {
		return RequestTeam{}, err
	}
	return describeTeam(ctx, r, team, m.Role)
}

func describeTeam(ctx context.Context, r store.Access, team int64, role store.TeamRole) (RequestTeam, error) {
	t, err := r.Team(ctx, team)
	if err != nil {
		return RequestTeam{}, err
	}
	def, err := r.DefaultTeam(ctx)
	if err != nil {
		return RequestTeam{}, err
	}
	return RequestTeam{TeamID: t.ID, TeamName: t.Name, Role: role, Default: t.ID == def.ID}, nil
}

// MachineTeam is the team of a request from a machine agent (the worker
// gateway or the owner-private agent socket): its authenticated
// registration's team (#894), never the default team by assumption. A
// machine without a registration, or whose owner no longer has an active
// account and membership there, is ErrTeamForbidden.
func (s *Service) MachineTeam(ctx context.Context, machine int64) (RequestTeam, error) {
	if err := s.teamsOnly(); err != nil {
		return RequestTeam{}, err
	}
	var out RequestTeam
	err := s.db.ReadResources(ctx, func(tx db.ResourceTx) error {
		g, err := tx.Scopes().Registration(ctx, machine)
		if errors.Is(err, store.ErrNotFound) {
			return ErrTeamForbidden
		}
		if err != nil {
			return err
		}
		r := tx.Access()
		owner, err := r.Account(ctx, g.OwnerUserID)
		if errors.Is(err, store.ErrNotFound) {
			return ErrTeamForbidden
		}
		if err != nil {
			return err
		}
		if owner.Status != store.AccountActive {
			return ErrTeamForbidden
		}
		if _, err := r.ActiveMembership(ctx, g.TeamID, g.OwnerUserID); errors.Is(err, store.ErrNotFound) {
			return ErrTeamForbidden
		} else if err != nil {
			return err
		}
		out, err = describeTeam(ctx, r, g.TeamID, "")
		return err
	})
	return out, err
}

// DefaultTeam is the installation's default team.
func (s *Service) DefaultTeam(ctx context.Context) (RequestTeam, error) {
	if err := s.teamsOnly(); err != nil {
		return RequestTeam{}, err
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) (RequestTeam, error) {
		def, err := r.DefaultTeam(ctx)
		if err != nil {
			return RequestTeam{}, err
		}
		return describeTeam(ctx, r, def.ID, "")
	})
}

// RotateTeamAgent replaces this account's agent credential for one team:
// teamID, or with zero the team a request without a selector resolves to.
// The new credential is bound to that team at the membership's current
// generation, so any later change to the membership retires it. Only the
// account's previous credential for that team is revoked.
func (s *Service) RotateTeamAgent(ctx context.Context, issuer string, audience store.SessionAudience, teamID int64) (SignInResult, error) {
	if err := s.teamsOnly(); err != nil {
		return SignInResult{}, err
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (SignInResult, error) {
		account, team, err := s.agentTeam(ctx, r, issuer, audience, teamID)
		if err != nil {
			return SignInResult{}, err
		}
		m, err := r.ActiveMembership(ctx, team, account.ID)
		if errors.Is(err, store.ErrNotFound) {
			return SignInResult{}, ErrTeamForbidden
		}
		if err != nil {
			return SignInResult{}, err
		}
		now := s.now()
		if err := r.RevokeTeamSessions(ctx, team, account.ID, now); err != nil {
			return SignInResult{}, err
		}
		token, digest := newSecret()
		session := store.AuthSession{UserID: account.ID, Audience: store.SessionAgent, CreatedAt: now, ExpiresAt: now.Add(sessionLifetime),
			TeamID: &team, MembershipGeneration: &m.Generation}
		if session.ID, err = r.InsertSession(ctx, digest, session); err != nil {
			return SignInResult{}, err
		}
		userID := account.ID
		if err := auditTeam(ctx, r, now, "agent_credential_rotated", &userID, &userID, nil, &team); err != nil {
			return SignInResult{}, err
		}
		return SignInResult{Identity{account, session}, token}, nil
	})
}

// RevokeTeamAgent revokes this account's agent credential for one team
// (teamID, or with zero the sole team) and returns that team. An explicit
// team the account has no membership of revokes nothing and discloses
// nothing.
func (s *Service) RevokeTeamAgent(ctx context.Context, issuer string, audience store.SessionAudience, teamID int64) (int64, error) {
	if err := s.teamsOnly(); err != nil {
		return 0, err
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (int64, error) {
		account, team, err := s.agentTeam(ctx, r, issuer, audience, teamID)
		if err != nil {
			return 0, err
		}
		if _, err := r.Membership(ctx, team, account.ID); errors.Is(err, store.ErrNotFound) {
			// Never a member: no credential can be bound to the team.
			return team, nil
		} else if err != nil {
			return 0, err
		}
		now := s.now()
		if err := r.RevokeTeamSessions(ctx, team, account.ID, now); err != nil {
			return 0, err
		}
		userID := account.ID
		return team, auditTeam(ctx, r, now, "agent_credential_revoked", &userID, &userID, nil, &team)
	})
}

// agentTeam locks the installation, rechecks the issuing person's
// credential and picks the team an agent credential operation concerns.
func (s *Service) agentTeam(ctx context.Context, r store.Access, issuer string, audience store.SessionAudience, teamID int64) (store.Account, int64, error) {
	if teamID < 0 {
		return store.Account{}, 0, ErrTeamForbidden
	}
	account, err := s.lockAgentAccount(ctx, r, issuer, audience)
	if err != nil {
		return store.Account{}, 0, err
	}
	if teamID == 0 {
		teamID, err = soleTeam(ctx, r, account.ID)
	}
	return account, teamID, err
}
