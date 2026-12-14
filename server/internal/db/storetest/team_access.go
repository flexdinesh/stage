package storetest

import (
	"errors"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("TeamScopesResourceAccess", caseTeamScopesResourceAccess)
}

// Resource access storage (#893): bulk team reads list only the team's live
// registrations, connections and grants; a registration takes a verified
// owner and drops its legacy grant for good; a removed member's direct
// grants go while team-wide grants stay; active runs name their connection.
func caseTeamScopesResourceAccess(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	team := defaultTeam(t, s).ID
	alice := insertMember(t, s, "alice@example.test")
	bob := insertMember(t, s, "bob@example.test")
	putMembership(t, s, team, alice, store.TeamMember, store.MembershipActive)
	putMembership(t, s, team, bob, store.TeamMember, store.MembershipActive)
	other := otherTeam(t, s)
	putMembership(t, s, other, bob, store.TeamMember, store.MembershipActive)
	m := join(t, s, ctx, "laptop", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	gone := join(t, s, ctx, "gone", "")
	fresh := join(t, s, ctx, "fresh", "")
	reconcileScopes(t, s)
	if err := s.RemoveMachine(ctx, gone.MachineID); err != nil {
		t.Fatal(err)
	}

	var conn int64
	if err := e.Write(ctx, func(tx store.Tx) error {
		var err error
		conn, err = tx.Connections().Insert(ctx, m.MachineID, "codex", "codex-1", "Codex", false)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// A registration owned by Alice: the legacy grant goes and never
	// returns; moving a registration with connections to another team is
	// refused.
	mustScopes(t, e, func(r store.TeamScopes) error {
		if err := r.SetRegistration(ctx, m.MachineID, team, alice); err != nil {
			return err
		}
		if err := r.SetRegistration(ctx, m.MachineID, other, bob); !errors.Is(err, store.ErrRegistrationInUse) {
			t.Fatalf("move with connections = %v", err)
		}
		if err := r.SetRegistration(ctx, 9999, team, alice); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("unmapped machine = %v", err)
		}
		// A fresh registration moves to another team with its owner.
		return r.SetRegistration(ctx, fresh.MachineID, other, bob)
	})
	reconcileScopes(t, s)
	mustScopes(t, e, func(r store.TeamScopes) error {
		reg, err := r.Registration(ctx, m.MachineID)
		if err != nil || reg.OwnerUserID != alice || reg.Origin != store.RegistrationRegistered || reg.TeamID != team || reg.IdentityKey != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
			t.Fatalf("registration = %+v, %v", reg, err)
		}
		if gs, err := r.MachineGrants(ctx, m.MachineID); err != nil || len(gs) != 0 {
			t.Fatalf("grants after registration and reconciliation = %+v, %v", gs, err)
		}
		if reg, err := r.Registration(ctx, fresh.MachineID); err != nil || reg.TeamID != other || reg.OwnerUserID != bob {
			t.Fatalf("moved registration = %+v, %v", reg, err)
		}
		return nil
	})

	mustScopes(t, e, func(r store.TeamScopes) error {
		for _, g := range []store.ResourceGrant{
			{TeamID: team, ResourceID: m.MachineID, GranteeUserID: &bob},
			{TeamID: team, ResourceID: m.MachineID},
		} {
			if _, err := r.PutMachineGrant(ctx, g, teamsNow); err != nil {
				return err
			}
		}
		_, err := r.PutConnectionGrant(ctx, store.ResourceGrant{TeamID: team, ResourceID: conn, GranteeUserID: &bob}, teamsNow)
		return err
	})

	mustScopes(t, e, func(r store.TeamScopes) error {
		regs, err := r.TeamRegistrations(ctx, team)
		if err != nil {
			return err
		}
		ids := map[int64]bool{}
		for _, g := range regs {
			ids[g.MachineID] = true
		}
		if !ids[m.MachineID] || ids[gone.MachineID] || ids[fresh.MachineID] {
			t.Fatalf("team registrations = %+v", regs)
		}
		if regs, err := r.TeamRegistrations(ctx, other); err != nil || len(regs) != 1 || regs[0].MachineID != fresh.MachineID {
			t.Fatalf("other team registrations = %+v, %v", regs, err)
		}
		cs, err := r.TeamConnections(ctx, team)
		if err != nil {
			return err
		}
		var found bool
		for _, c := range cs {
			if c.ConnectionID == conn {
				found = c.MachineID == m.MachineID && c.TeamID == team && c.Active
			}
		}
		if !found {
			t.Fatalf("team connections = %+v", cs)
		}
		if mg, err := r.TeamMachineGrants(ctx, team); err != nil || countMachine(mg, m.MachineID) != 2 {
			t.Fatalf("team machine grants = %+v, %v", mg, err)
		}
		if cg, err := r.TeamConnectionGrants(ctx, team); err != nil || len(cg) != 1 || cg[0].ResourceID != conn {
			t.Fatalf("team connection grants = %+v, %v", cg, err)
		}
		if mg, err := r.TeamMachineGrants(ctx, other); err != nil || len(mg) != 0 {
			t.Fatalf("other team machine grants = %+v, %v", mg, err)
		}

		// Bob's direct grants go; the team-wide grant stays.
		n, err := r.DeleteMemberGrants(ctx, team, bob)
		if err != nil || n != 2 {
			t.Fatalf("deleted member grants = %d, %v", n, err)
		}
		mg, err := r.MachineGrants(ctx, m.MachineID)
		if err != nil || len(mg) != 1 || mg[0].GranteeUserID != nil {
			t.Fatalf("machine grants after removal = %+v, %v", mg, err)
		}
		if cg, err := r.ConnectionGrants(ctx, conn); err != nil || len(cg) != 0 {
			t.Fatalf("connection grants after removal = %+v, %v", cg, err)
		}
		return nil
	})

	// Active runs: a running task on machine 1's connection, none on the
	// laptop.
	p := mustProject(t, s, ctx, "runs")
	task := mustTask(t, s, ctx, p.ID, "running", nil)
	setState(t, s, ctx, task.ID, db.StateRunning)
	idle := mustTask(t, s, ctx, p.ID, "idle", nil)
	mustScopes(t, e, func(r store.TeamScopes) error {
		runs, err := r.ActiveRuns(ctx, 1)
		if err != nil {
			return err
		}
		var seen bool
		for _, run := range runs {
			if run.TaskID == idle.ID {
				t.Fatalf("backlog task listed as active: %+v", runs)
			}
			if run.TaskID == task.ID {
				seen = run.ConnectionID == dbtest.T3Connection && run.InitiatorUserID == nil
			}
		}
		if !seen {
			t.Fatalf("active runs = %+v", runs)
		}
		if runs, err := r.ActiveRuns(ctx, m.MachineID); err != nil || len(runs) != 0 {
			t.Fatalf("laptop runs = %+v, %v", runs, err)
		}
		return nil
	})
}

func countMachine(gs []store.ResourceGrant, machine int64) int {
	n := 0
	for _, g := range gs {
		if g.ResourceID == machine {
			n++
		}
	}
	return n
}
