package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Teams v1 account routes (docs/api.md "Teams"). They are registered only
// on a server that selected Teams v1 and take the verified credential's
// account; team administration takes the team from its path.

// accountActor is the verified credential's account and audience.
func accountActor(ctx context.Context) auth.Actor {
	c, _ := credentialFrom(ctx)
	return auth.Actor{UserID: c.identity.Account.ID, Audience: c.identity.Session.Audience}
}

// teamView is one of the caller's memberships, or a checked selection.
type teamView struct {
	ID   int64          `json:"id"`
	Name string         `json:"name"`
	Role store.TeamRole `json:"role"`
}

func viewMembership(m auth.TeamMembership) teamView { return teamView{m.TeamID, m.TeamName, m.Role} }

// listMyTeams is GET /api/teams: the caller's active memberships.
func (s *server) listMyTeams(w http.ResponseWriter, r *http.Request) error {
	mine, err := s.Access.service.ListMyTeams(r.Context(), accountActor(r.Context()))
	if err != nil {
		return err
	}
	out := make([]teamView, 0, len(mine.Teams))
	for _, m := range mine.Teams {
		if m.Status == store.MembershipActive {
			out = append(out, viewMembership(m))
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// checkTeam is GET /api/teams/{teamId}: whether the caller may select the
// team now. It changes no session and no other client's selection.
func (s *server) checkTeam(w http.ResponseWriter, r *http.Request) error {
	m, err := s.Access.service.ResolveMembership(r.Context(), accountActor(r.Context()), pathTeam(r))
	if err == nil {
		writeJSON(w, http.StatusOK, viewMembership(m))
	}
	return err
}

// acceptTeamInvite is POST /api/auth/invite/accept: a signed-in person's
// explicit acceptance of a team invitation addressed to their account. It
// needs no membership.
func (s *server) acceptTeamInvite(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Token string }
	if err := accountBody(r, &in); err != nil {
		return err
	}
	m, err := s.Access.service.AcceptTeamInvite(r.Context(), accountActor(r.Context()), in.Token)
	if err == nil {
		writeJSON(w, http.StatusOK, viewMembership(m))
	}
	return err
}

type memberView struct {
	UserID        int64               `json:"userId"`
	DisplayName   string              `json:"displayName"`
	Email         string              `json:"email"`
	Role          store.TeamRole      `json:"role"`
	AccountStatus store.AccountStatus `json:"accountStatus"`
}

// listMembers is GET /api/teams/{teamId}/members, for the team's admins.
func (s *server) listMembers(w http.ResponseWriter, r *http.Request) error {
	members, err := s.Access.service.ListMembers(r.Context(), accountActor(r.Context()), pathTeam(r))
	if err != nil {
		return err
	}
	out := make([]memberView, 0, len(members))
	for _, m := range members {
		out = append(out, memberView{m.UserID, m.DisplayName, m.Email, m.Role, m.AccountStatus})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type membershipView struct {
	TeamID int64                  `json:"teamId"`
	UserID int64                  `json:"userId"`
	Role   store.TeamRole         `json:"role"`
	Status store.MembershipStatus `json:"status"`
}

func pathUser(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("userId"), 10, 64)
	if err != nil || id <= 0 {
		return 0, db.Invalid("invalid user id")
	}
	return id, nil
}

// setMemberRole is PATCH /api/teams/{teamId}/members/{userId}.
func (s *server) setMemberRole(w http.ResponseWriter, r *http.Request) error {
	user, err := pathUser(r)
	if err != nil {
		return err
	}
	var in struct{ Role store.TeamRole }
	if err := accountBody(r, &in); err != nil {
		return err
	}
	c, err := s.Access.service.SetMemberRole(r.Context(), accountActor(r.Context()), pathTeam(r), user, in.Role)
	if err == nil {
		writeJSON(w, http.StatusOK, membershipView{c.TeamID, c.UserID, c.Role, c.Status})
	}
	return err
}

// removeMember is DELETE /api/teams/{teamId}/members/{userId}.
func (s *server) removeMember(w http.ResponseWriter, r *http.Request) error {
	user, err := pathUser(r)
	if err != nil {
		return err
	}
	if _, err := s.Access.service.RemoveMember(r.Context(), accountActor(r.Context()), pathTeam(r), user); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type teamSummaryView struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Activated bool      `json:"activated"`
}

// listTeams is GET /api/admin/teams: instance administration's view of the
// installation's teams (names and activation only).
func (s *server) listTeams(w http.ResponseWriter, r *http.Request) error {
	before, limit, err := accountPage(r)
	if err != nil {
		return err
	}
	teams, err := s.Access.service.ListTeams(r.Context(), accountActor(r.Context()), before, limit)
	if err != nil {
		return err
	}
	out := make([]teamSummaryView, 0, len(teams))
	for _, t := range teams {
		out = append(out, teamSummaryView{t.ID, t.Name, t.CreatedAt, t.Activated})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// createTeam is POST /api/admin/teams. The creating instance admin gets no
// membership.
func (s *server) createTeam(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Name string }
	if err := accountBody(r, &in); err != nil {
		return err
	}
	t, err := s.Access.service.CreateTeam(r.Context(), accountActor(r.Context()), in.Name)
	if err == nil {
		writeJSON(w, http.StatusCreated, teamSummaryView{t.ID, t.Name, t.CreatedAt, t.Activated})
	}
	return err
}

type teamInvitationView struct {
	ID        int64          `json:"id"`
	Email     string         `json:"email"`
	Role      store.TeamRole `json:"role"`
	Status    string         `json:"status"`
	CreatedAt time.Time      `json:"createdAt"`
	ExpiresAt time.Time      `json:"expiresAt"`
}

// listTeamInvites lists a team's invitation history for its admins, or for
// an instance admin while the team has never had a membership.
func (s *server) listTeamInvites(w http.ResponseWriter, r *http.Request) error {
	before, limit, err := accountPage(r)
	if err != nil {
		return err
	}
	invites, err := s.Access.service.ListTeamInvites(r.Context(), accountActor(r.Context()), pathTeam(r), before, limit)
	if err != nil {
		return err
	}
	out := make([]teamInvitationView, 0, len(invites))
	for _, i := range invites {
		out = append(out, teamInvitationView{i.ID, i.Email, i.Role, i.Status, i.CreatedAt, i.ExpiresAt})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func respondTeamInvite(w http.ResponseWriter, g auth.IssuedTeamInvite, err error) error {
	if err == nil {
		writeJSON(w, http.StatusCreated, map[string]any{"id": g.ID, "teamId": g.TeamID, "email": g.Email, "role": g.Role,
			"url": g.Link.URL(), "expiresAt": g.ExpiresAt})
	}
	return err
}

// inviteMember is POST /api/teams/{teamId}/invitations, for team admins.
func (s *server) inviteMember(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email string
		Role  store.TeamRole
	}
	if err := accountBody(r, &in); err != nil {
		return err
	}
	g, err := s.Access.service.InviteMember(r.Context(), accountActor(r.Context()), pathTeam(r), in.Email, in.Role)
	return respondTeamInvite(w, g, err)
}

// inviteFirstAdmin is POST /api/admin/teams/{teamId}/first-admin-invitations.
func (s *server) inviteFirstAdmin(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Email string }
	if err := accountBody(r, &in); err != nil {
		return err
	}
	g, err := s.Access.service.InviteFirstAdmin(r.Context(), accountActor(r.Context()), pathTeam(r), in.Email)
	return respondTeamInvite(w, g, err)
}

// replaceTeamInvite is POST .../invitations/{id}/replace: a new link for the
// same team, role and address; the old link stops working.
func (s *server) replaceTeamInvite(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	g, err := s.Access.service.ReplaceTeamInvite(r.Context(), accountActor(r.Context()), pathTeam(r), id)
	return respondTeamInvite(w, g, err)
}

// revokeTeamInvite is DELETE .../invitations/{id}.
func (s *server) revokeTeamInvite(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Access.service.RevokeTeamInvite(r.Context(), accountActor(r.Context()), pathTeam(r), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
