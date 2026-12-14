package auth

import (
	"context"
	"errors"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Member is one active membership of a team as its admins see it.
type Member struct {
	UserID        int64
	DisplayName   string
	Email         string
	Role          store.TeamRole
	AccountStatus store.AccountStatus
}

// MembershipChange is a committed role or status change. The membership's
// generation grew and its team-bound credentials were revoked in the same
// commit, so a credential pinned to an older generation (#892) no longer
// confers access.
type MembershipChange struct {
	TeamID     int64
	UserID     int64
	Role       store.TeamRole
	Status     store.MembershipStatus
	Generation int64
	// AccessLoss is set on a removal: one entry per registration on which
	// the member lost use.
	AccessLoss []AccessLoss
}

// ListMembers lists a team's active memberships for its admins.
func (s *Service) ListMembers(ctx context.Context, actor Actor, teamID int64) ([]Member, error) {
	if err := s.teamsOnly(); err != nil {
		return nil, err
	}
	return withAccess(s.db.ReadAccess, ctx, func(r store.Access) ([]Member, error) {
		f, err := loadFacts(ctx, r, actor, false)
		if err != nil {
			return nil, err
		}
		if _, err := teamAdminScope(f, teamID); err != nil {
			return nil, err
		}
		stored, err := r.TeamMemberships(ctx, teamID)
		if err != nil {
			return nil, err
		}
		out := make([]Member, 0, len(stored))
		for _, m := range stored {
			if m.Status != store.MembershipActive {
				continue
			}
			a, err := r.Account(ctx, m.UserID)
			if err != nil {
				return nil, err
			}
			out = append(out, Member{UserID: a.ID, DisplayName: a.DisplayName, Email: deref(a.Email), Role: m.Role, AccountStatus: a.Status})
		}
		return out, nil
	})
}

// SetMemberRole changes one membership's team role. Demoting the team's
// last active admin is refused. Other memberships, the account and its
// credentials outside this team are untouched.
func (s *Service) SetMemberRole(ctx context.Context, actor Actor, teamID, target int64, role store.TeamRole) (MembershipChange, error) {
	if err := s.teamsOnly(); err != nil {
		return MembershipChange{}, err
	}
	if err := validTeamRole(role); err != nil {
		return MembershipChange{}, err
	}
	change := principal.ChangeToMember
	if role == store.TeamAdmin {
		change = principal.ChangeToAdmin
	}
	return withAccess(s.db.WriteAccess, ctx, func(r store.Access) (MembershipChange, error) {
		current, err := s.changeMembership(ctx, r, actor, teamID, target, change)
		if err != nil {
			return MembershipChange{}, err
		}
		if current.Role == role {
			return MembershipChange{TeamID: teamID, UserID: target, Role: current.Role, Status: current.Status, Generation: current.Generation}, nil
		}
		action := "team_role_promoted"
		if role == store.TeamMember {
			action = "team_role_demoted"
		}
		return s.commitMembership(ctx, r, actor, store.TeamMembership{TeamID: teamID, UserID: target, Role: role, Status: store.MembershipActive},
			current.Role == store.TeamAdmin && role == store.TeamMember, action)
	})
}

// RemoveMember ends one membership. The account, its other memberships and
// its sessions, and historical attribution are kept; the removed
// membership's team credentials, the invitations it issued for the team and
// its direct machine and connection grants end in the same commit, so a
// rejoin restores none of them. AccessLoss reports each registration on
// which the member lost use (#900); removal is never blocked by runs.
func (s *Service) RemoveMember(ctx context.Context, actor Actor, teamID, target int64) (MembershipChange, error) {
	if err := s.teamsOnly(); err != nil {
		return MembershipChange{}, err
	}
	var change MembershipChange
	err := s.writeResources(ctx, true, []int64{teamID}, func(tx db.ResourceTx) error {
		r := tx.Access()
		current, err := s.changeMembership(ctx, r, actor, teamID, target, principal.ChangeRemove)
		if err != nil {
			return err
		}
		f, err := loadFacts(ctx, r, actor, false)
		if err != nil {
			return err
		}
		losses, err := memberRemovalLoss(ctx, tx, f, teamID, target)
		if err != nil {
			return err
		}
		change, err = s.commitMembership(ctx, r, actor, store.TeamMembership{TeamID: teamID, UserID: target, Role: current.Role, Status: store.MembershipRemoved},
			current.Role == store.TeamAdmin, "team_member_removed")
		change.AccessLoss = losses
		return err
	})
	if err != nil {
		return MembershipChange{}, err
	}
	return change, nil
}

// changeMembership locks the installation, admits a team admin in person and
// checks one change to the target's active membership against the team's
// last active admin.
func (s *Service) changeMembership(ctx context.Context, r store.Access, actor Actor, teamID, target int64, change principal.MembershipChange) (store.TeamMembership, error) {
	f, err := loadFacts(ctx, r, actor, true)
	if err != nil {
		return store.TeamMembership{}, err
	}
	scope, err := teamAdminScope(f, teamID)
	if err != nil {
		return store.TeamMembership{}, err
	}
	current, err := r.Membership(ctx, teamID, target)
	if errors.Is(err, store.ErrNotFound) || err == nil && current.Status != store.MembershipActive {
		return store.TeamMembership{}, ErrMemberUnavailable
	}
	if err != nil {
		return store.TeamMembership{}, err
	}
	admins, err := r.CountActiveTeamAdmins(ctx, teamID)
	if err != nil {
		return store.TeamMembership{}, err
	}
	if current.Role == store.TeamAdmin {
		// The policy counts the target among the active admins. A
		// disabled account's admin row holds no authority and is not
		// counted, so changing it never leaves the team without one.
		if _, err := r.ActiveMembership(ctx, teamID, target); errors.Is(err, store.ErrNotFound) {
			admins++
		} else if err != nil {
			return store.TeamMembership{}, err
		}
	}
	err = principal.CanChangeMembership(scope, membershipFact(f.credential.Account.Installation, current), change, admins)
	return current, policyError(err)
}

func (s *Service) commitMembership(ctx context.Context, r store.Access, actor Actor, next store.TeamMembership, wasAdmin bool, action string) (MembershipChange, error) {
	now := s.now()
	m, err := r.PutMembership(ctx, next, now)
	if err != nil {
		return MembershipChange{}, err
	}
	if err := r.RevokeTeamSessions(ctx, next.TeamID, next.UserID, now); err != nil {
		return MembershipChange{}, err
	}
	if wasAdmin {
		if err := r.RevokeTeamInvites(ctx, next.TeamID, next.UserID, now); err != nil {
			return MembershipChange{}, err
		}
	}
	if err := auditTeam(ctx, r, now, action, &actor.UserID, &next.UserID, nil, &next.TeamID); err != nil {
		return MembershipChange{}, err
	}
	return MembershipChange{TeamID: m.TeamID, UserID: m.UserID, Role: m.Role, Status: m.Status, Generation: m.Generation}, nil
}

// ensureTeamAdmins refuses to disable the only active admin of any team: no
// team is left without someone to manage its people. Teams v1 only.
func ensureTeamAdmins(ctx context.Context, r store.Access, account store.Account) error {
	memberships, err := r.AccountMemberships(ctx, account.ID)
	if err != nil {
		return err
	}
	for _, m := range memberships {
		if m.Role != store.TeamAdmin {
			continue
		}
		count, err := r.CountActiveTeamAdmins(ctx, m.TeamID)
		if err != nil {
			return err
		}
		if count <= 1 {
			return ErrLastTeamAdmin
		}
	}
	return nil
}

// disableTeams applies Teams v1 to a global disable: the account's open
// team invitations stop working with it.
func disableTeams(ctx context.Context, r store.Access, target int64, now time.Time) error {
	return r.RevokeTeamInvites(ctx, 0, target, now)
}
