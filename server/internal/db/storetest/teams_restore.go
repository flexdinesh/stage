package storetest

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("TeamsRestoreKeepsDurable", caseTeamsRestoreKeepsDurable)
}

// teamsDurable is the Teams state a restore keeps, read through the
// storage ports.
type teamsDurable struct {
	Default       store.Team
	Teams         []store.Team
	Memberships   map[int64][]store.TeamMembership
	Registration  store.Registration
	MachineGrants []store.ResourceGrant
	TaskScope     store.WorkScope
	Reconciled    *time.Time
	Roles         map[int64]store.AccountRole
}

func readTeamsDurable(t *testing.T, e store.Engine, teams []int64, machine, task int64, users []int64) teamsDurable {
	t.Helper()
	ctx := t.Context()
	out := teamsDurable{Memberships: map[int64][]store.TeamMembership{}, Roles: map[int64]store.AccountRole{}}
	if err := e.Read(ctx, func(tx store.Tx) error {
		r := tx.Access()
		var err error
		if out.Default, err = r.DefaultTeam(ctx); err != nil {
			return err
		}
		if out.Teams, err = r.ListTeams(ctx, 0, 100); err != nil {
			return err
		}
		for _, team := range teams {
			if out.Memberships[team], err = r.TeamMemberships(ctx, team); err != nil {
				return err
			}
		}
		for _, user := range users {
			a, err := r.Account(ctx, user)
			if err != nil {
				return err
			}
			out.Roles[user] = a.Role
		}
		if out.Reconciled, err = r.TeamsReconciledAt(ctx); err != nil {
			return err
		}
		if out.Registration, err = tx.Scopes().Registration(ctx, machine); err != nil {
			return err
		}
		if out.MachineGrants, err = tx.Scopes().MachineGrants(ctx, machine); err != nil {
			return err
		}
		out.TaskScope, err = tx.Scopes().WorkScope(ctx, store.WorkTask, task)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// An offline restore (InvalidateRestoredAccess) drops browser sessions,
// legacy and team-bound agent credentials, team invitations and reset links,
// and keeps teams, memberships with their roles, statuses and generations,
// worker registrations, grants and team scopes.
func caseTeamsRestoreKeepsDurable(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	if done, err := s.ReconcileTeams(ctx, teamsNow); err != nil || !done {
		t.Fatalf("ReconcileTeams = %v, %v", done, err)
	}
	team := defaultTeam(t, s).ID
	red := insertTeam(t, s, "Red")
	ada, bob := insertMember(t, s, "ada@example.test"), insertMember(t, s, "bob@example.test")
	putMembership(t, s, team, ada, store.TeamMember, store.MembershipActive)
	adaRed := putMembership(t, s, red, ada, store.TeamAdmin, store.MembershipActive)
	putMembership(t, s, red, bob, store.TeamMember, store.MembershipActive)
	putMembership(t, s, team, bob, store.TeamMember, store.MembershipActive)
	putMembership(t, s, team, bob, store.TeamMember, store.MembershipRemoved)

	worker := join(t, s, ctx, "worker", "")
	p := mustProject(t, s, ctx, "restore")
	task := mustTask(t, s, ctx, p.ID, "private", nil)
	mustScopes(t, e, func(r store.TeamScopes) error {
		if err := r.SetRegistration(ctx, worker.MachineID, red, ada); err != nil {
			return err
		}
		if _, err := r.PutMachineGrant(ctx, store.ResourceGrant{TeamID: red, ResourceID: worker.MachineID, Origin: store.GrantExplicit, GrantedBy: &ada}, teamsNow); err != nil {
			return err
		}
		if _, err := r.PutMachineGrant(ctx, store.ResourceGrant{TeamID: red, ResourceID: worker.MachineID, GranteeUserID: &bob, Origin: store.GrantExplicit, GrantedBy: &ada}, teamsNow); err != nil {
			return err
		}
		return r.SetWorkScope(ctx, store.WorkTask, task.ID, store.VisibilityPrivate, &ada)
	})

	browser, legacyAgent, redAgent, invite, reset := store.TokenDigest{0x31}, store.TokenDigest{0x32}, store.TokenDigest{0x33}, store.TokenDigest{0x34}, store.TokenDigest{0x35}
	var inviteID, resetID int64
	if err := s.WriteAccess(ctx, func(r store.Access) error {
		session := func(d store.TokenDigest, audience store.SessionAudience, team, gen *int64) error {
			_, err := r.InsertSession(ctx, d, store.AuthSession{UserID: ada, Audience: audience, CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour),
				TeamID: team, MembershipGeneration: gen})
			return err
		}
		if err := session(browser, store.SessionBrowser, nil, nil); err != nil {
			return err
		}
		if err := session(legacyAgent, store.SessionAgent, nil, nil); err != nil {
			return err
		}
		if err := session(redAgent, store.SessionAgent, &red, &adaRed.Generation); err != nil {
			return err
		}
		var err error
		if inviteID, err = r.InsertTeamInvite(ctx, invite, store.TeamInvite{TeamID: red, Role: store.TeamMember, IssuerUserID: ada,
			Email: "new@example.test", CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)}); err != nil {
			return err
		}
		resetID, err = r.InsertGrant(ctx, reset, store.AuthGrant{Purpose: store.GrantPasswordReset, IssuerUserID: ptr(db.DefaultUser), TargetUserID: &bob,
			CreatedAt: teamsNow, ExpiresAt: teamsNow.Add(time.Hour)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// transient reports whether each credential and link still resolves.
	transient := func() map[string]error {
		out := map[string]error{}
		if err := s.ReadAccess(ctx, func(r store.Access) error {
			_, out["browser session"] = r.ActiveSession(ctx, browser, store.SessionBrowser, teamsNow)
			_, out["legacy agent credential"] = r.ActiveSession(ctx, legacyAgent, store.SessionAgent, teamsNow)
			_, out["team agent credential"] = r.ActiveTeamAgentSession(ctx, redAgent, red, teamsNow)
			_, out["team invitation"] = r.TeamInviteByID(ctx, inviteID)
			_, out["password reset"] = r.GrantByID(ctx, resetID)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for name, err := range transient() {
		if err != nil {
			t.Fatalf("%s before the restore: %v", name, err)
		}
	}

	teams, users := []int64{team, red}, []int64{db.DefaultUser, ada, bob}
	before := readTeamsDurable(t, e, teams, worker.MachineID, task.ID, users)
	if before.Registration.TeamID != red || before.Registration.OwnerUserID != ada || len(before.MachineGrants) != 2 ||
		before.TaskScope.Visibility != store.VisibilityPrivate || before.Reconciled == nil {
		t.Fatalf("seeded Teams state: registration team %d owner %d, %d grants, task visibility %q, reconciled %v",
			before.Registration.TeamID, before.Registration.OwnerUserID, len(before.MachineGrants), before.TaskScope.Visibility, before.Reconciled)
	}
	if err := s.InvalidateRestoredAccess(ctx); err != nil {
		t.Fatal(err)
	}
	s = db.NewStore(e)
	for name, err := range transient() {
		if !errors.Is(err, db.ErrNotFound) {
			t.Errorf("%s after the restore = %v, want not found", name, err)
		}
	}
	after := readTeamsDurable(t, e, teams, worker.MachineID, task.ID, users)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("restore changed durable Teams state:\n before %+v\n after  %+v", before, after)
	}
	for _, want := range []struct {
		team, user int64
		role       store.TeamRole
	}{{team, db.DefaultUser, store.TeamAdmin}, {team, ada, store.TeamMember}, {red, ada, store.TeamAdmin}, {red, bob, store.TeamMember}, {team, bob, ""}} {
		if got := activeRole(t, s, want.team, want.user); got != want.role {
			t.Errorf("team %d user %d effective role after the restore = %q, want %q", want.team, want.user, got, want.role)
		}
	}
	if got, err := s.AuthenticateMachine(ctx, worker.Token); err != nil || got != worker.MachineID {
		t.Errorf("worker after the restore authenticates as %d, %v", got, err)
	}
}
