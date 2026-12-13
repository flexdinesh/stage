package storetest

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/backfill"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("TeamScopesLegacyCreators", caseTeamScopesLegacyCreators)
	register("TeamScopesGrants", caseTeamScopesGrants)
	register("TeamScopesPrivateWork", caseTeamScopesPrivateWork)
}

// scopes runs fn on the team scope repository in one write transaction.
func scopes(t *testing.T, e store.Engine, fn func(r store.TeamScopes) error) error {
	t.Helper()
	return e.Write(t.Context(), func(tx store.Tx) error { return fn(tx.Scopes()) })
}

func mustScopes(t *testing.T, e store.Engine, fn func(r store.TeamScopes) error) {
	t.Helper()
	if err := scopes(t, e, fn); err != nil {
		t.Fatal(err)
	}
}

func workScope(t *testing.T, e store.Engine, kind store.WorkKind, id int64) store.WorkScope {
	t.Helper()
	var w store.WorkScope
	mustScopes(t, e, func(r store.TeamScopes) error {
		var err error
		w, err = r.WorkScope(t.Context(), kind, id)
		return err
	})
	return w
}

func reconcileScopes(t *testing.T, s *db.Store) backfill.ScopeReport {
	t.Helper()
	rep, err := s.ReconcileTeamScopes(t.Context(), teamsNow)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func changedTotal(r backfill.ScopeReport) int64 {
	var n int64
	for _, v := range r.Changed {
		n += v
	}
	return n
}

// Legacy creators scope what they write in the same transaction: projects,
// tasks, trees and schedules are Team work, an enrollment key is bound to
// the default team of the default team; a joined
// machine is a legacy registration of user 1 with one legacy team-wide
// grant. Reconciliation scopes rows legacy writes left unscoped (a raw
// connection insert, bindings) and the link a legacy move left (a task
// joining a tree), quarantines nothing and then changes nothing.
func caseTeamScopesLegacyCreators(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	team := defaultTeam(t, s).ID
	p := mustProject(t, s, ctx, "scoped")
	task := mustTask(t, s, ctx, p.ID, "member", nil)
	tree := mustTree(t, s, ctx, "Tree", "", db.TreeMember{TaskID: task.ID})
	selector := db.WorkspaceID(dbtest.T3Connection, "scoped", "/w/scoped")
	sc, err := s.CreateSchedule(ctx, db.NewSchedule{ConnectionID: dbtest.T3Connection, WorkspaceID: selector, ProjectID: p.ID,
		Title: "nightly", Prompt: "p", Cron: "*/5 * * * *", Tz: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	worker := join(t, s, ctx, "worker", "")
	if _, err := s.CreateEnrollmentKey(ctx, db.EnrollmentKeyInput{Label: "fleet"}); err != nil {
		t.Fatal(err)
	}

	mustScopes(t, e, func(r store.TeamScopes) error {
		if got, err := r.ProjectTeam(ctx, p.ID); err != nil || got != team {
			t.Fatalf("project team = %d, %v", got, err)
		}
		reg, err := r.Registration(ctx, worker.MachineID)
		if err != nil || reg.TeamID != team || reg.OwnerUserID != db.DefaultUser || reg.Origin != store.RegistrationLegacy || reg.LegacyAccessAt == nil {
			t.Fatalf("worker registration = %+v, %v", reg, err)
		}
		grants, err := r.MachineGrants(ctx, worker.MachineID)
		if err != nil || len(grants) != 1 || grants[0].GranteeUserID != nil || grants[0].Origin != store.GrantLegacy {
			t.Fatalf("worker grants = %+v, %v", grants, err)
		}
		return nil
	})
	if w := workScope(t, e, store.WorkTree, tree.ID); w.TeamID != team || w.Visibility != store.VisibilityTeam || w.OwnerUserID != nil {
		t.Fatalf("tree scope = %+v", w)
	}
	if w := workScope(t, e, store.WorkSchedule, sc.ID); w.TeamID != team || w.Visibility != store.VisibilityTeam ||
		w.Automation == nil || w.Automation.State != store.AutomationUnknown {
		t.Fatalf("schedule scope = %+v", w)
	}
	w := workScope(t, e, store.WorkTask, task.ID)
	if w.TeamID != team || w.Visibility != store.VisibilityTeam || w.ProjectID == nil || *w.ProjectID != p.ID || w.TreeID != nil {
		t.Fatalf("task scope before reconciliation = %+v", w)
	}
	rep := reconcileScopes(t, s)
	if rep.QuarantinedTotal() != 0 || rep.Changed[backfill.PhaseTaskLinks] != 1 || rep.Changed[backfill.PhaseEnrollmentKeys] != 0 {
		t.Fatalf("reconciliation = %+v", rep)
	}
	if w := workScope(t, e, store.WorkTask, task.ID); w.TreeID == nil || *w.TreeID != tree.ID {
		t.Fatalf("task scope after reconciliation = %+v", w)
	}
	// dbtest seeds T3Connection with a raw insert, as a legacy write: the
	// reconciliation scopes it.
	mustScopes(t, e, func(r store.TeamScopes) error {
		if got, err := r.ConnectionTeam(ctx, dbtest.T3Connection); err != nil || got != team {
			t.Fatalf("connection team = %d, %v", got, err)
		}
		return nil
	})
	if again := reconcileScopes(t, s); changedTotal(again) != 0 || again.QuarantinedTotal() != 0 {
		t.Fatalf("second reconciliation = %+v", again)
	}
}

// Grants stay inside the registration's team: a member grant is idempotent,
// a grant to a non-member fails; a revoked legacy grant is never reissued.
func caseTeamScopesGrants(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	team := defaultTeam(t, s).ID
	ada := insertMember(t, s, "ada@example.test")
	putMembership(t, s, team, ada, store.TeamMember, store.MembershipActive)
	outsider := insertMember(t, s, "out@example.test")
	other := otherTeam(t, s)
	putMembership(t, s, other, outsider, store.TeamMember, store.MembershipActive)
	worker := join(t, s, ctx, "worker", "")
	reconcileScopes(t, s)

	var legacy store.ResourceGrant
	mustScopes(t, e, func(r store.TeamScopes) error {
		grants, err := r.MachineGrants(ctx, worker.MachineID)
		if err != nil || len(grants) != 1 {
			t.Fatalf("grants = %+v, %v", grants, err)
		}
		legacy = grants[0]
		g := store.ResourceGrant{TeamID: team, ResourceID: worker.MachineID, GranteeUserID: &ada, Origin: store.GrantExplicit, GrantedBy: ptr(db.DefaultUser)}
		first, err := r.PutMachineGrant(ctx, g, teamsNow)
		if err != nil {
			return err
		}
		again, err := r.PutMachineGrant(ctx, g, teamsNow)
		if err != nil || again.ID != first.ID {
			t.Fatalf("repeated grant = %+v, %v; want id %d", again, err, first.ID)
		}
		c := store.ResourceGrant{TeamID: team, ResourceID: dbtest.T3Connection, GranteeUserID: &ada, Origin: store.GrantExplicit}
		if _, err := r.PutConnectionGrant(ctx, c, teamsNow); err != nil {
			return err
		}
		cs, err := r.ConnectionGrants(ctx, dbtest.T3Connection)
		if err != nil || len(cs) != 1 || cs[0].GranteeUserID == nil || *cs[0].GranteeUserID != ada {
			t.Fatalf("connection grants = %+v, %v", cs, err)
		}
		return nil
	})
	for label, g := range map[string]store.ResourceGrant{
		"non-member":           {TeamID: team, ResourceID: worker.MachineID, GranteeUserID: &outsider, Origin: store.GrantExplicit},
		"another team's grant": {TeamID: other, ResourceID: worker.MachineID, GranteeUserID: &outsider, Origin: store.GrantExplicit},
	} {
		if err := scopes(t, e, func(r store.TeamScopes) error {
			_, err := r.PutMachineGrant(ctx, g, teamsNow)
			return err
		}); err == nil {
			t.Errorf("%s: machine grant accepted", label)
		}
	}
	mustScopes(t, e, func(r store.TeamScopes) error {
		if ok, err := r.DeleteMachineGrant(ctx, worker.MachineID, legacy.ID); err != nil || !ok {
			t.Fatalf("revoke legacy grant = %v, %v", ok, err)
		}
		if ok, err := r.DeleteMachineGrant(ctx, worker.MachineID, legacy.ID); err != nil || ok {
			t.Fatalf("second revoke = %v, %v", ok, err)
		}
		return nil
	})
	reconcileScopes(t, s)
	mustScopes(t, e, func(r store.TeamScopes) error {
		grants, err := r.MachineGrants(ctx, worker.MachineID)
		if err != nil || len(grants) != 1 || grants[0].GranteeUserID == nil || *grants[0].GranteeUserID != ada {
			t.Fatalf("grants after reconciliation = %+v, %v; want only ada's", grants, err)
		}
		return nil
	})
}

// otherTeam adds a second team.
func otherTeam(t *testing.T, s *db.Store) int64 {
	t.Helper()
	var id int64
	if err := s.WriteAccess(t.Context(), func(r store.Access) error {
		team, err := r.InsertTeam(t.Context(), "Red", teamsNow)
		id = team.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// A tree turns private with its members and their needs in one call;
// reconciliation never widens it; an owner outside the team, a private
// scope without an owner and a member diverging from its tree fail.
func caseTeamScopesPrivateWork(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	team := defaultTeam(t, s).ID
	ada := insertMember(t, s, "ada@example.test")
	putMembership(t, s, team, ada, store.TeamMember, store.MembershipActive)
	outsider := insertMember(t, s, "out@example.test")
	p := mustProject(t, s, ctx, "private")
	a := mustTask(t, s, ctx, p.ID, "a", nil)
	b := mustTask(t, s, ctx, p.ID, "b", nil)
	tree := mustTree(t, s, ctx, "Tree", "", db.TreeMember{TaskID: a.ID}, db.TreeMember{TaskID: b.ID, Needs: []int64{a.ID}})
	reconcileScopes(t, s)

	mustScopes(t, e, func(r store.TeamScopes) error {
		return r.SetWorkScope(ctx, store.WorkTree, tree.ID, store.VisibilityPrivate, &ada)
	})
	wantPrivate := func(label string) {
		t.Helper()
		for _, w := range []store.WorkScope{workScope(t, e, store.WorkTree, tree.ID), workScope(t, e, store.WorkTask, a.ID), workScope(t, e, store.WorkTask, b.ID)} {
			if w.TeamID != team || w.Visibility != store.VisibilityPrivate || w.OwnerUserID == nil || *w.OwnerUserID != ada {
				t.Fatalf("%s: %s %d scope = %+v", label, w.Kind, w.ID, w)
			}
		}
	}
	wantPrivate("set private")
	if rep := reconcileScopes(t, s); changedTotal(rep) != 0 || rep.QuarantinedTotal() != 0 {
		t.Fatalf("reconciliation = %+v", rep)
	}
	wantPrivate("after reconciliation")
	for label, fn := range map[string]func(r store.TeamScopes) error{
		"owner outside the team": func(r store.TeamScopes) error {
			return r.SetWorkScope(ctx, store.WorkTree, tree.ID, store.VisibilityPrivate, &outsider)
		},
		"private without owner": func(r store.TeamScopes) error {
			return r.SetWorkScope(ctx, store.WorkTree, tree.ID, store.VisibilityPrivate, nil)
		},
		"member diverging from its tree": func(r store.TeamScopes) error {
			return r.SetWorkScope(ctx, store.WorkTask, a.ID, store.VisibilityTeam, nil)
		},
	} {
		if err := scopes(t, e, fn); err == nil {
			t.Errorf("%s: accepted", label)
		}
	}
	wantPrivate("after refusals")
	mustScopes(t, e, func(r store.TeamScopes) error {
		return r.SetWorkScope(ctx, store.WorkTree, tree.ID, store.VisibilityTeam, nil)
	})
	if w := workScope(t, e, store.WorkTask, b.ID); w.Visibility != store.VisibilityTeam || w.OwnerUserID != nil {
		t.Fatalf("member after the tree turned team = %+v", w)
	}
}
