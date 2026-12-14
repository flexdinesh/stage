package auth

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// sharing is a Teams v1 installation where Alice owns a registration of the
// default team with connections c1 and c2; Bob and Carol are members, and
// the instance owner is the default team's admin.
type sharing struct {
	*teamsFixture
	team                    int64
	owner, alice, bob, carl int64
	machine, c1, c2         int64
}

func newSharing(t *testing.T) *sharing {
	t.Helper()
	ctx := t.Context()
	f := newTeamsFixture(t)
	owner := claim(t, f.fixture)
	sh := &sharing{teamsFixture: f, team: defaultTeamID(t, f.fixture), owner: owner.Account.ID}
	sh.alice = person(t, f.fixture, sh.owner, "alice@example.test", "Alice").Account.ID
	sh.bob = person(t, f.fixture, sh.owner, "bob@example.test", "Bob").Account.ID
	sh.carl = person(t, f.fixture, sh.owner, "carol@example.test", "Carol").Account.ID
	if _, err := f.database.ReconcileTeams(ctx, f.nowAt); err != nil {
		t.Fatal(err)
	}
	sh.machine = joinMachine(t, f.database, "laptop")
	sh.own(t, sh.machine, sh.team, sh.alice)
	sh.c1 = sh.connection(t, sh.machine, "codex", "Codex")
	sh.c2 = sh.connection(t, sh.machine, "opencode", "OpenCode")
	return sh
}

func joinMachine(t *testing.T, s *db.Store, label string) int64 {
	t.Helper()
	p, err := s.CreatePairing(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.RedeemJoin(t.Context(), db.JoinRequest{Code: p.Code, Label: label, Version: "1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	return g.MachineID
}

// own makes owner the registration's owner in team, without grants.
func (sh *sharing) own(t *testing.T, machine, team, owner int64) {
	t.Helper()
	checkErr(t, sh.database.WriteResources(t.Context(), func(tx db.ResourceTx) error {
		return tx.Scopes().SetRegistration(t.Context(), machine, team, owner)
	}), nil)
}

func (sh *sharing) connection(t *testing.T, machine int64, harness, label string) int64 {
	t.Helper()
	var id int64
	checkErr(t, sh.database.WriteResources(t.Context(), func(tx db.ResourceTx) error {
		var err error
		id, err = tx.Connections().Insert(t.Context(), machine, harness, harness+"-id", label, false)
		return err
	}), nil)
	return id
}

func (sh *sharing) put(t *testing.T, actor int64, res Resource, user int64) Grant {
	t.Helper()
	g, _, err := sh.PutGrant(t.Context(), browser(actor), sh.team, res, user)
	checkErr(t, err, nil)
	return g
}

func (sh *sharing) revoke(t *testing.T, res Resource, grant int64) AccessLoss {
	t.Helper()
	return require[AccessLoss](t)(sh.RevokeGrant(t.Context(), browser(sh.alice), sh.team, res, grant, DispositionNone, ""))
}

// uses lists the connections of the machine user can use now.
func (sh *sharing) uses(t *testing.T, user int64, conns ...int64) []int64 {
	t.Helper()
	var out []int64
	for _, c := range conns {
		if require[ConnectionAccess](t)(sh.ConnectionAccess(t.Context(), browser(user), sh.team, c)).Use {
			out = append(out, c)
		}
	}
	return out
}

func (sh *sharing) grantRows(t *testing.T) (int, int) {
	t.Helper()
	var machines, conns int
	checkErr(t, sh.database.ReadResources(t.Context(), func(tx db.ResourceTx) error {
		mg, err := tx.Scopes().TeamMachineGrants(t.Context(), sh.team)
		machines = len(mg)
		if err != nil {
			return err
		}
		cg, err := tx.Scopes().TeamConnectionGrants(t.Context(), sh.team)
		conns = len(cg)
		return err
	}), nil)
	return machines, conns
}

func lossOn(l AccessLoss, conn int64) []int64 {
	for _, c := range l.Connections {
		if c.ConnectionID == conn {
			return c.Users
		}
	}
	return nil
}

func machineRes(id int64) Resource    { return Resource{Kind: ResourceMachine, ID: id} }
func connectionRes(id int64) Resource { return Resource{Kind: ResourceConnection, ID: id} }

// Alice shares one connection with Bob, widens to the whole team on the
// machine (covering a sibling added later), then narrows again: Bob keeps
// only his connection, Carol loses everything, and AccessLoss names only
// who actually lost use.
func TestResourceSharingWidenAndNarrow(t *testing.T) {
	sh := newSharing(t)
	ctx := t.Context()
	all := []int64{sh.c1, sh.c2}

	alice := require[MachineAccess](t)(sh.MachineAccess(ctx, browser(sh.alice), sh.team, sh.machine))
	if !alice.Use || !alice.AddConnections || !alice.Share || !slices.Equal(alice.Sources, []GrantSource{SourceOwner}) {
		t.Fatalf("owner access = %+v", alice)
	}
	for _, u := range []int64{sh.bob, sh.carl, sh.owner} {
		if inv := require[Inventory](t)(sh.Inventory(ctx, browser(u), sh.team)); inv.Visible(sh.machine) || len(inv.Connections) != 0 {
			t.Fatalf("user %d sees a private machine: %+v", u, inv)
		}
	}

	g1, created, err := sh.PutGrant(ctx, browser(sh.alice), sh.team, connectionRes(sh.c1), sh.bob)
	checkErr(t, err, nil)
	if !created || g1.UserID != sh.bob || g1.DisplayName != "Bob" || g1.Resource != connectionRes(sh.c1) || g1.MachineID != sh.machine {
		t.Fatalf("connection grant = %+v, created %v", g1, created)
	}
	if again, created, err := sh.PutGrant(ctx, browser(sh.alice), sh.team, connectionRes(sh.c1), sh.bob); err != nil || created || again.ID != g1.ID {
		t.Fatalf("repeated grant = %+v, %v, %v", again, created, err)
	}
	bob := require[ConnectionAccess](t)(sh.ConnectionAccess(ctx, browser(sh.bob), sh.team, sh.c1))
	if !bob.Use || bob.Configure || !slices.Equal(bob.Sources, []GrantSource{SourceConnectionMember}) {
		t.Fatalf("connection grantee access = %+v", bob)
	}
	// A connection grant is not a grant on its machine.
	bm := require[MachineAccess](t)(sh.MachineAccess(ctx, browser(sh.bob), sh.team, sh.machine))
	if bm.Use || bm.AddConnections || bm.Share {
		t.Fatalf("connection grantee machine access = %+v", bm)
	}
	inv := require[Inventory](t)(sh.Inventory(ctx, browser(sh.bob), sh.team))
	if !inv.Visible(sh.machine) || inv.Machines[sh.machine].Use || len(inv.Connections) != 1 {
		t.Fatalf("connection grantee inventory = %+v", inv)
	}
	if got := sh.uses(t, sh.carl, all...); len(got) != 0 {
		t.Fatalf("carol uses %v", got)
	}

	team := sh.put(t, sh.alice, machineRes(sh.machine), 0)
	if team.UserID != 0 || team.Origin != store.GrantExplicit {
		t.Fatalf("team grant = %+v", team)
	}
	c3 := sh.connection(t, sh.machine, "claude", "Claude")
	all = append(all, c3)
	for _, u := range []int64{sh.bob, sh.carl} {
		if got := sh.uses(t, u, all...); !slices.Equal(got, all) {
			t.Fatalf("user %d uses %v after the machine grant, want %v", u, got, all)
		}
		m := require[MachineAccess](t)(sh.MachineAccess(ctx, browser(u), sh.team, sh.machine))
		if !m.Use || !m.AddConnections || m.Share || !slices.Contains(m.Sources, SourceMachineTeam) {
			t.Fatalf("machine grantee %d access = %+v", u, m)
		}
	}

	loss := sh.revoke(t, machineRes(sh.machine), team.ID)
	if !slices.Equal(loss.Users, []int64{sh.owner, sh.bob, sh.carl}) || loss.Cause != LossGrantRevoked || loss.MachineID != sh.machine || loss.TeamID != sh.team {
		t.Fatalf("narrowing loss = %+v", loss)
	}
	if got := lossOn(loss, sh.c1); !slices.Equal(got, []int64{sh.owner, sh.carl}) {
		t.Fatalf("c1 loss = %v; Bob keeps it through his connection grant", got)
	}
	for _, c := range []int64{sh.c2, c3} {
		if got := lossOn(loss, c); !slices.Equal(got, []int64{sh.owner, sh.bob, sh.carl}) {
			t.Fatalf("connection %d loss = %v", c, got)
		}
	}
	if got := sh.uses(t, sh.bob, all...); !slices.Equal(got, []int64{sh.c1}) {
		t.Fatalf("bob uses %v after narrowing", got)
	}
	if got := sh.uses(t, sh.carl, all...); len(got) != 0 {
		t.Fatalf("carol uses %v after narrowing", got)
	}

	// The last grant goes: Bob loses c1, even with c1 as the team's cached
	// default (a hint, never authority).
	last := sh.revoke(t, connectionRes(sh.c1), g1.ID)
	if !slices.Equal(last.Users, []int64{sh.bob}) || !slices.Equal(lossOn(last, sh.c1), []int64{sh.bob}) {
		t.Fatalf("last grant loss = %+v", last)
	}
	if got := sh.uses(t, sh.bob, all...); len(got) != 0 {
		t.Fatalf("bob uses %v after the last grant", got)
	}
	if gs := require[[]Grant](t)(sh.ListGrants(ctx, browser(sh.alice), sh.team, machineRes(sh.machine))); len(gs) != 0 {
		t.Fatalf("machine grants = %+v", gs)
	}
}

// Revoking in the other order: deleting one of several grants loses
// nothing; overlapping member and team grants keep the member.
func TestResourceRevocationOrderAndOverlap(t *testing.T) {
	sh := newSharing(t)
	g1 := sh.put(t, sh.alice, connectionRes(sh.c1), sh.bob)
	member := sh.put(t, sh.alice, machineRes(sh.machine), sh.bob)
	team := sh.put(t, sh.alice, machineRes(sh.machine), 0)

	if loss := sh.revoke(t, connectionRes(sh.c1), g1.ID); !loss.Empty() || len(loss.Connections) != 0 {
		t.Fatalf("revoking a redundant connection grant = %+v", loss)
	}
	loss := sh.revoke(t, machineRes(sh.machine), team.ID)
	if !slices.Equal(loss.Users, []int64{sh.owner, sh.carl}) {
		t.Fatalf("team grant loss with Bob's member grant = %+v", loss)
	}
	loss = sh.revoke(t, machineRes(sh.machine), member.ID)
	if !slices.Equal(loss.Users, []int64{sh.bob}) || len(loss.Connections) != 2 {
		t.Fatalf("member grant loss = %+v", loss)
	}
	if got := sh.uses(t, sh.alice, sh.c1, sh.c2); len(got) != 2 {
		t.Fatalf("owner lost use: %v", got)
	}
}

// Only the owner, in person, shares: team admins, grantees (no resharing),
// agents and members of other teams cannot, subjects must be other active
// members, and a refused write changes no row.
func TestResourceSharingDenials(t *testing.T) {
	sh := newSharing(t)
	ctx := t.Context()
	sh.put(t, sh.alice, machineRes(sh.machine), sh.bob)
	machines, conns := sh.grantRows(t)

	// The team admin with no grant does not even see the machine.
	_, err := sh.ListGrants(ctx, browser(sh.owner), sh.team, machineRes(sh.machine))
	checkErr(t, err, ErrResourceUnavailable)
	_, _, err = sh.PutGrant(ctx, browser(sh.owner), sh.team, machineRes(sh.machine), sh.owner)
	checkErr(t, err, ErrResourceUnavailable)
	// A grantee cannot reshare, list grants or revoke.
	_, _, err = sh.PutGrant(ctx, browser(sh.bob), sh.team, machineRes(sh.machine), sh.carl)
	checkErr(t, err, ErrSharingForbidden)
	_, err = sh.ListGrants(ctx, browser(sh.bob), sh.team, machineRes(sh.machine))
	checkErr(t, err, ErrSharingForbidden)
	_, err = sh.GrantRecipients(ctx, browser(sh.bob), sh.team, connectionRes(sh.c1))
	checkErr(t, err, ErrSharingForbidden)
	// The owner's agent acts with her rights but never shares.
	_, _, err = sh.PutGrant(ctx, Actor{UserID: sh.alice, Audience: store.SessionAgent}, sh.team, machineRes(sh.machine), sh.carl)
	checkErr(t, err, ErrSharingForbidden)

	red, redAdmin := newTeamWithAdmin(t, sh.fixture, sh.owner, "Red", "red@example.test")
	for label, user := range map[string]int64{"herself": sh.alice, "another team's member": redAdmin.Account.ID, "unknown": 9999, "negative": -1} {
		_, _, err := sh.PutGrant(ctx, browser(sh.alice), sh.team, machineRes(sh.machine), user)
		if !errors.Is(err, ErrGrantSubject) {
			t.Errorf("%s: %v", label, err)
		}
	}
	// A registration in another team is invisible from this one, and that
	// team refuses a non-member outright.
	other := joinMachine(t, sh.database, "red-box")
	sh.own(t, other, red, redAdmin.Account.ID)
	_, err = sh.ListGrants(ctx, browser(sh.alice), sh.team, machineRes(other))
	checkErr(t, err, ErrResourceUnavailable)
	_, err = sh.ListGrants(ctx, browser(sh.alice), red, machineRes(other))
	checkErr(t, err, ErrTeamForbidden)
	_, _, err = sh.PutGrant(ctx, browser(redAdmin.Account.ID), red, machineRes(other), sh.alice)
	checkErr(t, err, ErrGrantSubject)
	// Unknown grants and retired connections.
	_, err = sh.RevokeGrant(ctx, browser(sh.alice), sh.team, machineRes(sh.machine), 9999, DispositionNone, "")
	checkErr(t, err, ErrGrantUnavailable)
	checkErr(t, sh.database.WriteResources(ctx, func(tx db.ResourceTx) error { return tx.Connections().Retire(ctx, sh.c2) }), nil)
	_, _, err = sh.PutGrant(ctx, browser(sh.alice), sh.team, connectionRes(sh.c2), sh.carl)
	checkErr(t, err, ErrGrantRetired)
	_, err = sh.RevokeGrant(ctx, browser(sh.alice), sh.team, machineRes(sh.machine), 1, "later", "")
	checkErr(t, err, ErrDisposition)

	if m, c := sh.grantRows(t); m != machines || c != conns {
		t.Fatalf("denied writes changed rows: %d/%d machine grants, %d/%d connection grants", m, machines, c, conns)
	}
	// Recipients: active members other than the owner, names only.
	rs := require[[]Recipient](t)(sh.GrantRecipients(ctx, browser(sh.alice), sh.team, machineRes(sh.machine)))
	var names []string
	for _, r := range rs {
		if r.UserID == sh.alice {
			t.Fatalf("recipients include the owner: %+v", rs)
		}
		names = append(names, r.DisplayName)
	}
	if strings.Join(names, ",") != "Owner,Bob,Carol" {
		t.Fatalf("recipients = %+v", rs)
	}
}

// Membership removal deletes the member's direct grants in the same commit,
// reports the access lost, and a rejoin restores none of them; a grant
// racing the removal never survives it.
func TestResourceMemberRemovalAndRejoin(t *testing.T) {
	sh := newSharing(t)
	ctx := t.Context()
	sh.put(t, sh.alice, connectionRes(sh.c1), sh.bob)
	sh.put(t, sh.alice, machineRes(sh.machine), sh.carl)

	change := require[MembershipChange](t)(sh.RemoveMember(ctx, browser(sh.owner), sh.team, sh.bob))
	if len(change.AccessLoss) != 1 || change.AccessLoss[0].Cause != LossMemberRemoved || !slices.Equal(change.AccessLoss[0].Users, []int64{sh.bob}) ||
		!slices.Equal(lossOn(change.AccessLoss[0], sh.c1), []int64{sh.bob}) {
		t.Fatalf("removal loss = %+v", change.AccessLoss)
	}
	_, conns := sh.grantRows(t)
	if conns != 0 {
		t.Fatalf("removed member's connection grant survived: %d", conns)
	}
	_, _, err := sh.PutGrant(ctx, browser(sh.alice), sh.team, connectionRes(sh.c1), sh.bob)
	checkErr(t, err, ErrGrantSubject)

	issued := require[IssuedTeamInvite](t)(sh.InviteMember(ctx, browser(sh.owner), sh.team, "bob@example.test", store.TeamMember))
	require[TeamMembership](t)(sh.AcceptTeamInvite(ctx, browser(sh.bob), inviteToken(t, issued)))
	if got := sh.uses(t, sh.bob, sh.c1, sh.c2); len(got) != 0 {
		t.Fatalf("rejoined member regained %v", got)
	}

	// Race: Alice grants Carol's connection while the admin removes Carol.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _, _ = sh.PutGrant(ctx, browser(sh.alice), sh.team, connectionRes(sh.c2), sh.carl)
	}()
	go func() {
		defer wg.Done()
		_, _ = sh.RemoveMember(ctx, browser(sh.owner), sh.team, sh.carl)
	}()
	wg.Wait()
	checkErr(t, sh.database.ReadResources(ctx, func(tx db.ResourceTx) error {
		for _, list := range []func() ([]store.ResourceGrant, error){
			func() ([]store.ResourceGrant, error) { return tx.Scopes().TeamMachineGrants(ctx, sh.team) },
			func() ([]store.ResourceGrant, error) { return tx.Scopes().TeamConnectionGrants(ctx, sh.team) },
		} {
			gs, err := list()
			if err != nil {
				return err
			}
			for _, g := range gs {
				if g.GranteeUserID != nil && *g.GranteeUserID == sh.carl {
					t.Fatalf("grant to a removed member survived the race: %+v", g)
				}
			}
		}
		return nil
	}), nil)
}

// A revocation that takes destination access from an active run needs the
// owner's disposition: without one nothing changes; with one the result
// carries it and the affected runs, and nothing stops a run here.
func TestResourceRevocationPreflight(t *testing.T) {
	sh := newSharing(t)
	ctx := t.Context()
	team := sh.put(t, sh.alice, machineRes(sh.machine), 0)
	task := runningTask(t, sh.database, sh.c1)
	before, _ := sh.grantRows(t)

	_, err := sh.RevokeGrant(ctx, browser(sh.alice), sh.team, machineRes(sh.machine), team.ID, DispositionNone, "")
	var required *DispositionRequiredError
	if !errors.As(err, &required) || required.ActiveRuns != 1 {
		t.Fatalf("revocation without disposition = %v", err)
	}
	if m, _ := sh.grantRows(t); m != before {
		t.Fatalf("refused revocation changed grants: %d", m)
	}
	if _, err := sh.RevokeGrant(ctx, browser(sh.alice), sh.team, machineRes(sh.machine), team.ID, DispositionFinish, "stale"); !errors.As(err, new(*ImpactStaleError)) {
		t.Fatalf("revocation with a stale impact = %v", err)
	}
	impact := require[RevocationImpact](t)(sh.GrantImpact(ctx, browser(sh.alice), sh.team, machineRes(sh.machine), team.ID))
	if len(impact.Handles) != 1 || impact.Revision == "" {
		t.Fatalf("impact = %+v", impact)
	}
	loss := require[AccessLoss](t)(sh.RevokeGrant(ctx, browser(sh.alice), sh.team, machineRes(sh.machine), team.ID, DispositionFinish, impact.Revision))
	if loss.Disposition != DispositionFinish || len(loss.ActiveRuns) != 1 || loss.ActiveRuns[0].TaskID != task.ID ||
		loss.ActiveRuns[0].ConnectionID != sh.c1 {
		t.Fatalf("loss = %+v", loss)
	}
	if got := require[db.Task](t)(sh.database.GetTask(ctx, task.ID)); got.State != db.StateRunning {
		t.Fatalf("revocation touched the run: %s", got.State)
	}
}

func runningTask(t *testing.T, s *db.Store, conn int64) db.Task {
	t.Helper()
	ctx := t.Context()
	if _, err := s.RefreshWorkspaces(ctx, conn, []execution.WorkspaceInfo{{ID: "runs", WorkspaceRoot: "/w/runs"}}); err != nil {
		t.Fatal(err)
	}
	p, err := s.InsertProject(ctx, db.Project{Title: "runs", Bindings: []db.ProjectBinding{{ConnectionID: conn, ExternalProjectID: "runs", Workspace: "/w/runs"}}})
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, db.NewTask{ConnectionID: conn, ProjectID: p.ID, Title: "run", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateRunning}); err != nil {
		t.Fatal(err)
	}
	return task
}

// StartAccess (#898) is the request evaluation from stored IDs: it agrees
// with ConnectionAccess for the owner, a whole-machine grantee, a
// connection-only grantee and a member without a grant, as a person and as
// their agent, and an account removed from the team has no use instead of
// an error.
func TestStartAccessMatchesConnectionAccess(t *testing.T) {
	sh := newSharing(t)
	ctx := t.Context()
	sh.put(t, sh.alice, connectionRes(sh.c1), sh.bob)
	sh.put(t, sh.alice, machineRes(sh.machine), sh.carl)
	start := func(user int64, agent bool) []int64 {
		t.Helper()
		var out []int64
		checkErr(t, sh.database.ReadResources(ctx, func(tx db.ResourceTx) error {
			u, err := sh.StartAccess(sh.team, user, agent)(ctx, tx)
			if err != nil {
				return err
			}
			for _, c := range []int64{sh.c1, sh.c2} {
				if u.Has(c) {
					out = append(out, c)
				}
			}
			return nil
		}), nil)
		return out
	}
	for _, tc := range []struct {
		label string
		user  int64
		want  []int64
	}{
		{"owner", sh.alice, []int64{sh.c1, sh.c2}},
		{"connection-only grantee", sh.bob, []int64{sh.c1}},
		{"machine grantee", sh.carl, []int64{sh.c1, sh.c2}},
		{"team admin without a grant", sh.owner, nil},
	} {
		if got := sh.uses(t, tc.user, sh.c1, sh.c2); !slices.Equal(got, tc.want) {
			t.Fatalf("%s: ConnectionAccess uses %v, want %v", tc.label, got, tc.want)
		}
		for _, agent := range []bool{false, true} {
			if got := start(tc.user, agent); !slices.Equal(got, tc.want) {
				t.Fatalf("%s (agent %v): StartAccess uses %v, want %v", tc.label, agent, got, tc.want)
			}
		}
	}
	checkErr(t, sh.database.WriteAccess(ctx, func(r store.Access) error {
		m, err := r.Membership(ctx, sh.team, sh.bob)
		if err != nil {
			return err
		}
		m.Status = store.MembershipRemoved
		_, err = r.PutMembership(ctx, m, sh.nowAt)
		return err
	}), nil)
	if got := start(sh.bob, false); len(got) != 0 {
		t.Fatalf("removed member StartAccess uses %v", got)
	}
}
