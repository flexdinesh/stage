package storetest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// Machine identity (ADR 0032): a host fingerprint or a re-pairing code
// brings a removed machine back with its id; machines record their OS.
func init() {
	register("JoinFingerprintRestoresRemovedMachine", caseJoinFingerprintRestoresRemovedMachine)
	register("JoinFingerprintRefusesJoinedMachine", caseJoinFingerprintRefusesJoinedMachine)
	register("JoinWithoutFingerprintAddsMachines", caseJoinWithoutFingerprintAddsMachines)
	register("JoinRejectsMalformedFingerprint", caseJoinRejectsMalformedFingerprint)
	register("RepairingRestoresRemovedMachine", caseRepairingRestoresRemovedMachine)
	register("RepairingRefusesJoinedMachines", caseRepairingRefusesJoinedMachines)
	register("RepairingMovesFingerprint", caseRepairingMovesFingerprint)
	register("RestoredMachineRevivesConnection", caseRestoredMachineRevivesConnection)
	register("SetMachineOS", caseSetMachineOS)
	// Teams worker registrations (#894): identity is matched within one team.
	register("TeamJoinSameHostTwoTeams", caseTeamJoinSameHostTwoTeams)
	register("TeamJoinActiveCollisionKeepsCode", caseTeamJoinActiveCollisionKeepsCode)
	register("TeamJoinRestoresOwnRemoved", caseTeamJoinRestoresOwnRemoved)
	register("TeamJoinRemovedOtherOwnerAddsMachine", caseTeamJoinRemovedOtherOwnerAddsMachine)
	register("TeamJoinLegacyRemovedRestoredByCreator", caseTeamJoinLegacyRemovedRestoredByCreator)
	register("TeamJoinRejectsStaleCodes", caseTeamJoinRejectsStaleCodes)
	register("TeamJoinRequiresActiveIssuer", caseTeamJoinRequiresActiveIssuer)
	register("TeamRepairingTargets", caseTeamRepairingTargets)
	register("TeamJoinConcurrentSingleWinner", caseTeamJoinConcurrentSingleWinner)
	register("TeamKeyJoinRotatesOnlyOwned", caseTeamKeyJoinRotatesOnlyOwned)
	register("TeamJoinScopedReads", caseTeamJoinScopedReads)
	register("TeamJoinLegacyCodeRedeems", caseTeamJoinLegacyCodeRedeems)
	register("MovedConnectionsStayInTeamAndOwner", caseMovedConnectionsStayInTeamAndOwner)
}

var (
	fpA = strings.Repeat("a", 64)
	fpB = strings.Repeat("b", 64)
)

// join redeems a new pairing code with fingerprint fp.
func join(t *testing.T, s *db.Store, ctx context.Context, label, fp string) db.MachineGrant {
	t.Helper()
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Label: label, Version: "1.2.3", Fingerprint: fp})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func removeMachine(t *testing.T, s *db.Store, ctx context.Context, id int64) {
	t.Helper()
	if err := s.RemoveMachine(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func listed(t *testing.T, s *db.Store, ctx context.Context, id int64) bool {
	t.Helper()
	_, err := s.GetMachineInfo(ctx, id)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

func caseJoinFingerprintRestoresRemovedMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	first := join(t, s, ctx, "mac-mini", fpA)
	if first.Restored {
		t.Fatalf("first join restored: %+v", first)
	}
	if err := s.RenameMachine(ctx, first.MachineID, "studio"); err != nil {
		t.Fatal(err)
	}
	removeMachine(t, s, ctx, first.MachineID)
	if rs, err := s.ListRemovedMachines(ctx); err != nil || len(rs) != 1 || rs[0].ID != first.MachineID || rs[0].Label != "studio" {
		t.Fatalf("removed %+v, %v", rs, err)
	}
	again := join(t, s, ctx, "hostname", fpA)
	if !again.Restored || again.MachineID != first.MachineID || again.Label != "studio" {
		t.Fatalf("rejoin %+v, want machine %d named studio", again, first.MachineID)
	}
	if !listed(t, s, ctx, first.MachineID) {
		t.Fatal("restored machine not listed")
	}
	if rs, _ := s.ListRemovedMachines(ctx); len(rs) != 0 {
		t.Fatalf("still removed: %+v", rs)
	}
	if id, err := s.AuthenticateMachine(ctx, again.Token); err != nil || id != first.MachineID {
		t.Fatalf("new token %d, %v", id, err)
	}
	if _, err := s.AuthenticateMachine(ctx, first.Token); !errors.Is(err, db.ErrInvalidMachineToken) {
		t.Fatalf("old token: %v", err)
	}
	// A code's label still renames it.
	removeMachine(t, s, ctx, first.MachineID)
	p, err := s.CreatePairing(ctx, "renamed")
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Fingerprint: fpA})
	if err != nil || g.MachineID != first.MachineID || g.Label != "renamed" {
		t.Fatalf("labelled rejoin %+v, %v", g, err)
	}
}

func caseJoinFingerprintRefusesJoinedMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	first := join(t, s, ctx, "mac-mini", fpA)
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Fingerprint: fpA})
	if conflictCode(err) != "machine_active" || !strings.Contains(err.Error(), "mac-mini") {
		t.Fatalf("joined host: %v", err)
	}
	// The refused join left the code unredeemed.
	if g, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Fingerprint: fpB}); err != nil || g.MachineID == first.MachineID {
		t.Fatalf("code after refusal %+v, %v", g, err)
	}
}

func caseJoinWithoutFingerprintAddsMachines(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	a := join(t, s, ctx, "a", "")
	removeMachine(t, s, ctx, a.MachineID)
	b := join(t, s, ctx, "a", "")
	if b.Restored || b.MachineID == a.MachineID {
		t.Fatalf("join without fingerprint %+v after %+v", b, a)
	}
}

func caseJoinRejectsMalformedFingerprint(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, fp := range []string{"abc", strings.Repeat("A", 64), strings.Repeat("g", 64), strings.Repeat("a", 65)} {
		if _, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Fingerprint: fp}); !isInvalid(err) {
			t.Fatalf("fingerprint %q: %v", fp, err)
		}
	}
}

func caseRepairingRestoresRemovedMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	first := join(t, s, ctx, "box", "")
	removeMachine(t, s, ctx, first.MachineID)
	p, err := s.CreateRepairing(ctx, first.MachineID, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Label: "hostname"})
	if err != nil || !g.Restored || g.MachineID != first.MachineID || g.Label != "box" {
		t.Fatalf("re-pair %+v, %v", g, err)
	}
	if st, err := s.PairingStatus(ctx, p.ID); err != nil || st.State != "joined" || st.MachineID == nil || *st.MachineID != first.MachineID {
		t.Fatalf("pairing status %+v, %v", st, err)
	}
}

func caseRepairingRefusesJoinedMachines(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	worker := join(t, s, ctx, "box", "")
	if _, err := s.CreateRepairing(ctx, worker.MachineID, ""); conflictCode(err) != "machine_active" {
		t.Fatalf("joined machine: %v", err)
	}
	if _, err := s.CreateRepairing(ctx, db.LocalMachine, ""); conflictCode(err) != "local_machine" {
		t.Fatalf("local machine: %v", err)
	}
	if _, err := s.CreateRepairing(ctx, 999, ""); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unknown machine: %v", err)
	}
	// A code made while removed refuses once the machine is back.
	removeMachine(t, s, ctx, worker.MachineID)
	p, err := s.CreateRepairing(ctx, worker.MachineID, "")
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.CreateRepairing(ctx, worker.MachineID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemJoin(ctx, db.JoinRequest{Code: q.Code}); conflictCode(err) != "machine_active" {
		t.Fatalf("second re-pair: %v", err)
	}
}

func caseRepairingMovesFingerprint(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	a := join(t, s, ctx, "a", fpA)
	b := join(t, s, ctx, "b", "")
	removeMachine(t, s, ctx, a.MachineID)
	removeMachine(t, s, ctx, b.MachineID)
	p, err := s.CreateRepairing(ctx, b.MachineID, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Fingerprint: fpA})
	if err != nil || g.MachineID != b.MachineID {
		t.Fatalf("re-pair with a's fingerprint %+v, %v", g, err)
	}
	// The fingerprint now names b: removing b and joining again restores b.
	removeMachine(t, s, ctx, b.MachineID)
	if again := join(t, s, ctx, "", fpA); again.MachineID != b.MachineID {
		t.Fatalf("fingerprint follows the re-paired machine: %+v", again)
	}
	if listed(t, s, ctx, a.MachineID) {
		t.Fatal("a came back")
	}
}

func caseRestoredMachineRevivesConnection(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	worker := join(t, s, ctx, "box", fpA)
	sw, err := s.SwitchInstance(ctx, worker.MachineID, t3.Descriptor, "env-box", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	p := mustProject(t, s, ctx, "revive")
	task, err := s.CreateTask(ctx, db.NewTask{ConnectionID: sw.New, ProjectID: p.ID, Title: "On the box", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	removeMachine(t, s, ctx, worker.MachineID)
	again := join(t, s, ctx, "", fpA)
	if again.MachineID != worker.MachineID {
		t.Fatalf("rejoin %+v", again)
	}
	back, err := s.SwitchInstance(ctx, worker.MachineID, t3.Descriptor, "env-box", "", 0)
	if err != nil || back.New != sw.New || !back.Revived {
		t.Fatalf("same T3 on the restored machine %+v, %v; want connection %d revived", back, err, sw.New)
	}
	got, err := s.GetTask(ctx, task.ID)
	if err != nil || got.Connection() != sw.New || !got.ConnectionActive {
		t.Fatalf("task after revival: connection %d active %v, %v", got.Connection(), got.ConnectionActive, err)
	}
}

func caseSetMachineOS(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	worker := join(t, s, ctx, "box", "")
	if m, err := s.GetMachineInfo(ctx, worker.MachineID); err != nil || m.OS != "" {
		t.Fatalf("new machine OS %q, %v", m.OS, err)
	}
	if changed, err := s.SetMachineOS(ctx, worker.MachineID, db.OSMacOS); err != nil || !changed {
		t.Fatalf("set %v, %v", changed, err)
	}
	if changed, err := s.SetMachineOS(ctx, worker.MachineID, db.OSMacOS); err != nil || changed {
		t.Fatalf("same OS again %v, %v", changed, err)
	}
	if _, err := s.SetMachineOS(ctx, db.LocalMachine, db.OSLinux); err != nil {
		t.Fatal(err)
	}
	ms, err := s.ListMachines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, m := range ms {
		got[m.ID] = m.OS
	}
	if got[db.LocalMachine] != db.OSLinux || got[worker.MachineID] != db.OSMacOS {
		t.Fatalf("listed OS %v", got)
	}
	for _, bad := range []string{"", "darwin", "windows"} {
		if _, err := s.SetMachineOS(ctx, worker.MachineID, bad); !isInvalid(err) {
			t.Fatalf("OS %q: %v", bad, err)
		}
	}
	removeMachine(t, s, ctx, worker.MachineID)
	if changed, err := s.SetMachineOS(ctx, worker.MachineID, db.OSLinux); err != nil || changed {
		t.Fatalf("removed machine %v, %v", changed, err)
	}
	if rs, _ := s.ListRemovedMachines(ctx); len(rs) != 1 || rs[0].OS != db.OSMacOS {
		t.Fatalf("removed listing %+v", rs)
	}
}

// teamsFixture is a claimed installation with members Alice and Bob in the
// default team and in Red.
type teamsFixture struct {
	e                     store.Engine
	s                     *db.Store
	ctx                   context.Context
	team, red, alice, bob int64
}

func newTeamsFixture(t *testing.T, open Factory) teamsFixture {
	t.Helper()
	f := teamsFixture{e: open(t), ctx: t.Context()}
	f.s = db.NewStore(f.e)
	claimTeams(t, f.s)
	f.team = defaultTeam(t, f.s).ID
	f.red = otherTeam(t, f.s)
	f.alice = insertMember(t, f.s, "alice@example.test")
	f.bob = insertMember(t, f.s, "bob@example.test")
	for _, team := range []int64{f.team, f.red} {
		putMembership(t, f.s, team, f.alice, store.TeamMember, store.MembershipActive)
		putMembership(t, f.s, team, f.bob, store.TeamMember, store.MembershipActive)
	}
	return f
}

func (f teamsFixture) scope(team, user int64) db.JoinScope {
	return db.JoinScope{TeamID: team, IssuerUserID: user}
}

func (f teamsFixture) code(t *testing.T, sc db.JoinScope, label string, target *int64) db.Pairing {
	t.Helper()
	p, err := f.s.CreateTeamPairing(f.ctx, sc, label, target)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f teamsFixture) redeem(code, label, fp string) (db.MachineGrant, error) {
	return f.s.RedeemJoin(f.ctx, db.JoinRequest{Code: code, Label: label, Version: "1.2.3", Fingerprint: fp, Shared: true})
}

// join adds or restores a machine with a new Teams code of sc.
func (f teamsFixture) join(t *testing.T, sc db.JoinScope, label, fp string) db.MachineGrant {
	t.Helper()
	g, err := f.redeem(f.code(t, sc, "", nil).Code, label, fp)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func (f teamsFixture) registration(t *testing.T, machine int64) store.Registration {
	t.Helper()
	var g store.Registration
	mustScopes(t, f.e, func(r store.TeamScopes) error {
		var err error
		g, err = r.Registration(f.ctx, machine)
		return err
	})
	return g
}

// noLegacyFingerprint: no machine holds fp in machines.fingerprint.
func (f teamsFixture) noLegacyFingerprint(t *testing.T, fp string) {
	t.Helper()
	err := f.e.Read(f.ctx, func(tx store.Tx) error {
		_, err := tx.Machines().FingerprintOwner(f.ctx, fp)
		return err
	})
	if !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("machines.fingerprint written by a Teams join: %v", err)
	}
}

func (f teamsFixture) machineCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.e.Read(f.ctx, func(tx store.Tx) error {
		ms, err := tx.Machines().List(f.ctx, 0)
		n = len(ms)
		if err != nil {
			return err
		}
		rs, err := tx.Machines().Removed(f.ctx, 0)
		n += len(rs)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func wantRegistration(t *testing.T, g store.Registration, team, owner int64, key string) {
	t.Helper()
	if g.TeamID != team || g.OwnerUserID != owner || g.Origin != store.RegistrationRegistered || g.IdentityKey != key {
		t.Fatalf("registration %+v, want team %d owner %d registered key %q", g, team, owner, key)
	}
}

// One host in two teams is two registrations; neither restores, reveals or
// takes the other's identity.
func caseTeamJoinSameHostTwoTeams(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	home := f.join(t, f.scope(f.team, f.alice), "home-box", fpA)
	away := f.join(t, f.scope(f.red, f.alice), "red-box", fpA)
	if home.Restored || away.Restored || home.MachineID == away.MachineID {
		t.Fatalf("joins %+v, %+v", home, away)
	}
	wantRegistration(t, f.registration(t, home.MachineID), f.team, f.alice, fpA)
	wantRegistration(t, f.registration(t, away.MachineID), f.red, f.alice, fpA)
	f.noLegacyFingerprint(t, fpA)

	// Bob in Red meets Alice's Red registration: refused without its name.
	_, err := f.redeem(f.code(t, f.scope(f.red, f.bob), "", nil).Code, "", fpA)
	if conflictCode(err) != "machine_active" || strings.Contains(err.Error(), "red-box") || strings.Contains(err.Error(), "home-box") {
		t.Fatalf("bob in red: %v", err)
	}

	// Removing the default team's registration: a Red join is still
	// refused by Red's own registration, and a default team join restores
	// only the default team's.
	removeMachine(t, f.s, f.ctx, home.MachineID)
	_, err = f.redeem(f.code(t, f.scope(f.red, f.alice), "", nil).Code, "", fpA)
	if conflictCode(err) != "machine_active" || !strings.Contains(err.Error(), "red-box") {
		t.Fatalf("alice in red: %v", err)
	}
	back := f.join(t, f.scope(f.team, f.alice), "", fpA)
	if !back.Restored || back.MachineID != home.MachineID {
		t.Fatalf("default team rejoin %+v, want %d", back, home.MachineID)
	}
	wantRegistration(t, f.registration(t, away.MachineID), f.red, f.alice, fpA)

	// Removing Red's: a Red join by Bob adds his own; Alice's removed Red
	// registration is neither restored nor revived in the default team.
	removeMachine(t, f.s, f.ctx, away.MachineID)
	bobs := f.join(t, f.scope(f.red, f.bob), "", fpA)
	if bobs.Restored || bobs.MachineID == away.MachineID {
		t.Fatalf("bob in red %+v", bobs)
	}
	if listed(t, f.s, f.ctx, away.MachineID) {
		t.Fatal("alice's red registration came back")
	}
	wantRegistration(t, f.registration(t, home.MachineID), f.team, f.alice, fpA)
}

// A host joined to the team refuses the join (409 machine_active, named
// only to its owner) and leaves the code redeemable.
func caseTeamJoinActiveCollisionKeepsCode(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	first := f.join(t, f.scope(f.team, f.alice), "alice-mac", fpA)
	before := f.machineCount(t)
	p := f.code(t, f.scope(f.team, f.bob), "", nil)
	_, err := f.redeem(p.Code, "", fpA)
	if conflictCode(err) != "machine_active" || strings.Contains(err.Error(), "alice-mac") {
		t.Fatalf("bob's join: %v", err)
	}
	q := f.code(t, f.scope(f.team, f.alice), "", nil)
	if _, err := f.redeem(q.Code, "", fpA); conflictCode(err) != "machine_active" || !strings.Contains(err.Error(), "alice-mac") {
		t.Fatalf("alice's join: %v", err)
	}
	if n := f.machineCount(t); n != before {
		t.Fatalf("machines %d after refusals, want %d", n, before)
	}
	if st, err := f.s.TeamPairingStatus(f.ctx, f.scope(f.team, f.bob), p.ID); err != nil || st.State != "waiting" {
		t.Fatalf("refused code %+v, %v", st, err)
	}
	g, err := f.redeem(p.Code, "", fpB)
	if err != nil || g.MachineID == first.MachineID || g.Restored {
		t.Fatalf("code after refusal %+v, %v", g, err)
	}
	wantRegistration(t, f.registration(t, g.MachineID), f.team, f.bob, fpB)
}

// A removed registration the issuer owns comes back with its id.
func caseTeamJoinRestoresOwnRemoved(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	first := f.join(t, f.scope(f.team, f.alice), "studio", fpA)
	removeMachine(t, f.s, f.ctx, first.MachineID)
	again := f.join(t, f.scope(f.team, f.alice), "hostname", fpA)
	if !again.Restored || again.MachineID != first.MachineID || again.Label != "studio" {
		t.Fatalf("rejoin %+v, want %d named studio", again, first.MachineID)
	}
	wantRegistration(t, f.registration(t, first.MachineID), f.team, f.alice, fpA)
	if !authenticates(f.s, f.ctx, again.Token, first.MachineID) || authenticates(f.s, f.ctx, first.Token, first.MachineID) {
		t.Fatal("tokens after restore")
	}
	f.noLegacyFingerprint(t, fpA)
}

// A removed registration of someone else is never restored: it loses the
// identity to a new registration of the issuer.
func caseTeamJoinRemovedOtherOwnerAddsMachine(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	alices := f.join(t, f.scope(f.team, f.alice), "alice-box", fpA)
	removeMachine(t, f.s, f.ctx, alices.MachineID)
	bobs := f.join(t, f.scope(f.team, f.bob), "bob-box", fpA)
	if bobs.Restored || bobs.MachineID == alices.MachineID || bobs.Label != "bob-box" {
		t.Fatalf("bob's join %+v", bobs)
	}
	wantRegistration(t, f.registration(t, bobs.MachineID), f.team, f.bob, fpA)
	if g := f.registration(t, alices.MachineID); g.IdentityKey != "" || g.OwnerUserID != f.alice {
		t.Fatalf("alice's removed registration %+v", g)
	}
	if listed(t, f.s, f.ctx, alices.MachineID) {
		t.Fatal("alice's machine came back")
	}
	if rs, err := f.s.ListTeamRemovedMachines(f.ctx, f.scope(f.team, f.alice)); err != nil || len(rs) != 1 || rs[0].ID != alices.MachineID {
		t.Fatalf("alice's removed %+v, %v", rs, err)
	}
	if rs, err := f.s.ListTeamRemovedMachines(f.ctx, f.scope(f.team, f.bob)); err != nil || len(rs) != 0 {
		t.Fatalf("bob's removed %+v, %v", rs, err)
	}
}

// A legacy registration (owned by user 1) counts as its creator's: only the
// creator restores it, converting it to a registered registration.
func caseTeamJoinLegacyRemovedRestoredByCreator(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	asAlice := db.WithUser(f.ctx, f.alice)
	one := join(t, f.s, asAlice, "one", fpA)
	two := join(t, f.s, asAlice, "two", fpB)
	if g := f.registration(t, one.MachineID); g.Origin != store.RegistrationLegacy || g.OwnerUserID != db.DefaultUser || g.IdentityKey != fpA {
		t.Fatalf("legacy registration %+v", g)
	}
	removeMachine(t, f.s, f.ctx, one.MachineID)
	removeMachine(t, f.s, f.ctx, two.MachineID)
	bobs := f.join(t, f.scope(f.team, f.bob), "", fpA)
	if bobs.Restored || bobs.MachineID == one.MachineID {
		t.Fatalf("bob restored alice's legacy machine: %+v", bobs)
	}
	if g := f.registration(t, one.MachineID); g.IdentityKey != "" || g.Origin != store.RegistrationLegacy {
		t.Fatalf("alice's legacy registration %+v", g)
	}
	owners := f.join(t, f.scope(f.team, db.DefaultUser), "", fpB)
	if owners.Restored || owners.MachineID == two.MachineID {
		t.Fatalf("user 1 restored alice's legacy machine: %+v", owners)
	}
	removeMachine(t, f.s, f.ctx, owners.MachineID)
	// The identity left Alice's legacy row for user 1's (now removed) one:
	// Alice restores her machine by its re-pairing code instead.
	p := f.code(t, f.scope(f.team, f.alice), "", &two.MachineID)
	back, err := f.redeem(p.Code, "", fpB)
	if err != nil || !back.Restored || back.MachineID != two.MachineID {
		t.Fatalf("alice's re-pair %+v, %v", back, err)
	}
	wantRegistration(t, f.registration(t, two.MachineID), f.team, f.alice, fpB)
	if g := f.registration(t, owners.MachineID); g.IdentityKey != "" {
		t.Fatalf("user 1's removed registration kept the identity: %+v", g)
	}

	// A legacy machine Alice created, removed with its identity, comes back
	// by fingerprint for her.
	three := join(t, f.s, asAlice, "three", strings.Repeat("c", 64))
	removeMachine(t, f.s, f.ctx, three.MachineID)
	got := f.join(t, f.scope(f.team, f.alice), "", strings.Repeat("c", 64))
	if !got.Restored || got.MachineID != three.MachineID {
		t.Fatalf("creator's rejoin %+v, want %d", got, three.MachineID)
	}
	wantRegistration(t, f.registration(t, three.MachineID), f.team, f.alice, strings.Repeat("c", 64))
}

// Used, revoked or wrong codes are ErrInvalidPairing and write nothing.
func caseTeamJoinRejectsStaleCodes(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	sc := f.scope(f.team, f.alice)
	used := f.code(t, sc, "", nil)
	if _, err := f.redeem(used.Code, "", ""); err != nil {
		t.Fatal(err)
	}
	revoked := f.code(t, sc, "", nil)
	if err := f.s.RevokeTeamPairing(f.ctx, sc, revoked.ID); err != nil {
		t.Fatal(err)
	}
	live := f.code(t, sc, "", nil)
	before := f.machineCount(t)
	for name, code := range map[string]string{
		"used":         used.Code,
		"revoked":      revoked.Code,
		"wrong secret": live.Code[:len(live.Code)-1] + flip(live.Code[len(live.Code)-1]),
	} {
		if _, err := f.redeem(code, "", fpA); !errors.Is(err, db.ErrInvalidPairing) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := f.machineCount(t); n != before {
		t.Fatalf("machines %d, want %d", n, before)
	}
}

// An issuer removed from the team (or disabled) before redemption spends
// nothing: the code and key join no machine.
func caseTeamJoinRequiresActiveIssuer(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	sc := f.scope(f.team, f.alice)
	p := f.code(t, sc, "", nil)
	k, err := f.s.CreateTeamEnrollmentKey(f.ctx, sc, db.EnrollmentKeyInput{})
	if err != nil {
		t.Fatal(err)
	}
	putMembership(t, f.s, f.team, f.alice, store.TeamMember, store.MembershipRemoved)
	before := f.machineCount(t)
	if _, err := f.redeem(p.Code, "", fpA); !errors.Is(err, db.ErrInvalidPairing) {
		t.Fatalf("code of a removed issuer: %v", err)
	}
	if _, err := f.s.RedeemJoin(f.ctx, db.JoinRequest{Key: k.Key, Fingerprint: fpA, Shared: true}); !errors.Is(err, db.ErrInvalidEnrollmentKey) {
		t.Fatalf("key of a removed issuer: %v", err)
	}
	if n := f.machineCount(t); n != before {
		t.Fatalf("machines %d, want %d", n, before)
	}
	if st, err := f.s.TeamPairingStatus(f.ctx, sc, p.ID); err != nil || st.State != "waiting" {
		t.Fatalf("code after refusal %+v, %v", st, err)
	}
	if ks, err := f.s.ListTeamEnrollmentKeys(f.ctx, sc); err != nil || len(ks) != 1 || ks[0].Uses != 0 || ks[0].LastUsedAt != nil {
		t.Fatalf("key after refusal %+v, %v", ks, err)
	}
	// A former member cannot issue new ones either.
	var forbidden *db.ForbiddenError
	if _, err := f.s.CreateTeamPairing(f.ctx, sc, "", nil); !errors.As(err, &forbidden) {
		t.Fatalf("code by a removed member: %v", err)
	}
	if _, err := f.s.CreateTeamEnrollmentKey(f.ctx, sc, db.EnrollmentKeyInput{}); !errors.As(err, &forbidden) {
		t.Fatalf("key by a removed member: %v", err)
	}
	// Back in the team, the old code works again.
	putMembership(t, f.s, f.team, f.alice, store.TeamMember, store.MembershipActive)
	if _, err := f.redeem(p.Code, "", fpA); err != nil {
		t.Fatalf("code after readmission: %v", err)
	}
}

// A Teams re-pairing code targets only a removed registration of its team
// the issuer owns; others are not found, and the target is rechecked at
// redemption. The fingerprint moves to the target from the issuer's removed
// registration, never from a joined one.
func caseTeamRepairingTargets(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	alice := f.scope(f.team, f.alice)
	box := f.join(t, alice, "box", fpA)
	if _, err := f.s.CreateTeamPairing(f.ctx, alice, "", &box.MachineID); conflictCode(err) != "machine_active" {
		t.Fatalf("joined target: %v", err)
	}
	if _, err := f.s.CreateTeamPairing(f.ctx, alice, "", ptr(db.LocalMachine)); conflictCode(err) != "local_machine" {
		t.Fatalf("local target: %v", err)
	}
	removeMachine(t, f.s, f.ctx, box.MachineID)
	for name, sc := range map[string]db.JoinScope{"bob": f.scope(f.team, f.bob), "red": f.scope(f.red, f.alice)} {
		if _, err := f.s.CreateTeamPairing(f.ctx, sc, "", &box.MachineID); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("%s's target: %v", name, err)
		}
	}
	if _, err := f.s.CreateTeamPairing(f.ctx, alice, "", ptr(int64(999))); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unknown target: %v", err)
	}

	// The target came back another way: the code no longer redeems.
	stale := f.code(t, alice, "", &box.MachineID)
	if back := f.join(t, alice, "", fpA); back.MachineID != box.MachineID {
		t.Fatalf("fingerprint rejoin %+v", back)
	}
	if _, err := f.redeem(stale.Code, "", ""); !errors.Is(err, db.ErrInvalidPairing) {
		t.Fatalf("re-pair of a joined target: %v", err)
	}

	// The fingerprint of Alice's joined box is refused for another target.
	spare := f.join(t, alice, "spare", "")
	removeMachine(t, f.s, f.ctx, spare.MachineID)
	p := f.code(t, alice, "", &spare.MachineID)
	if _, err := f.redeem(p.Code, "", fpA); conflictCode(err) != "machine_active" {
		t.Fatalf("target with a joined identity: %v", err)
	}
	// Removed, box's identity moves to the target.
	removeMachine(t, f.s, f.ctx, box.MachineID)
	g, err := f.redeem(p.Code, "", fpA)
	if err != nil || !g.Restored || g.MachineID != spare.MachineID || g.Label != "spare" {
		t.Fatalf("re-pair %+v, %v", g, err)
	}
	wantRegistration(t, f.registration(t, spare.MachineID), f.team, f.alice, fpA)
	if reg := f.registration(t, box.MachineID); reg.IdentityKey != "" {
		t.Fatalf("box kept the identity: %+v", reg)
	}
	if st, err := f.s.TeamPairingStatus(f.ctx, alice, p.ID); err != nil || st.State != "joined" || st.MachineID == nil || *st.MachineID != spare.MachineID {
		t.Fatalf("status %+v, %v", st, err)
	}
}

// Concurrent redemptions of one Teams code: exactly one joins.
func caseTeamJoinConcurrentSingleWinner(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	p := f.code(t, f.scope(f.team, f.alice), "", nil)
	before := f.machineCount(t)
	won := 0
	for i, err := range race(8, func(int) error {
		_, err := f.redeem(p.Code, "", fpA)
		return err
	}) {
		switch {
		case err == nil:
			won++
		case errors.Is(err, db.ErrInvalidPairing):
		default:
			t.Errorf("redeem %d: %v", i, err)
		}
	}
	if won != 1 || f.machineCount(t) != before+1 {
		t.Fatalf("won %d, machines %d (before %d)", won, f.machineCount(t), before)
	}
}

// A Teams key rotates the token only of a joined registration of its team
// its issuer owns; others are 409 machine_active.
func caseTeamKeyJoinRotatesOnlyOwned(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	key := func(sc db.JoinScope) string {
		k, err := f.s.CreateTeamEnrollmentKey(f.ctx, sc, db.EnrollmentKeyInput{})
		if err != nil {
			t.Fatal(err)
		}
		return k.Key
	}
	join := func(k, fp string, live ...int64) (db.MachineGrant, error) {
		return f.s.RedeemJoin(f.ctx, db.JoinRequest{Key: k, Label: "pod", Version: "1.2.3", Fingerprint: fp, Shared: true, Live: func(m int64) bool {
			return slices.Contains(live, m)
		}})
	}
	aliceKey, bobKey, redKey := key(f.scope(f.team, f.alice)), key(f.scope(f.team, f.bob)), key(f.scope(f.red, f.alice))
	first, err := join(aliceKey, fpA)
	if err != nil || first.Restored || first.Rotated {
		t.Fatalf("first join %+v, %v", first, err)
	}
	wantRegistration(t, f.registration(t, first.MachineID), f.team, f.alice, fpA)
	f.noLegacyFingerprint(t, fpA)
	if _, err := join(aliceKey, fpA, first.MachineID); conflictCode(err) != "machine_active" {
		t.Fatalf("live worker: %v", err)
	}
	if _, err := join(bobKey, fpA); conflictCode(err) != "machine_active" || strings.Contains(err.Error(), "pod") {
		t.Fatalf("bob's key: %v", err)
	}
	rot, err := join(aliceKey, fpA)
	if err != nil || !rot.Rotated || rot.MachineID != first.MachineID {
		t.Fatalf("rotation %+v, %v", rot, err)
	}
	if authenticates(f.s, f.ctx, first.Token, first.MachineID) || !authenticates(f.s, f.ctx, rot.Token, first.MachineID) {
		t.Fatal("tokens after rotation")
	}
	red, err := join(redKey, fpA)
	if err != nil || red.Rotated || red.Restored || red.MachineID == first.MachineID {
		t.Fatalf("red key %+v, %v", red, err)
	}
	wantRegistration(t, f.registration(t, red.MachineID), f.red, f.alice, fpA)

	// Removed: Bob's key adds his own machine, Alice's restores hers.
	removeMachine(t, f.s, f.ctx, first.MachineID)
	bobs, err := join(bobKey, fpA)
	if err != nil || bobs.Restored || bobs.MachineID == first.MachineID {
		t.Fatalf("bob's key after removal %+v, %v", bobs, err)
	}
	if reg := f.registration(t, first.MachineID); reg.IdentityKey != "" {
		t.Fatalf("alice's removed registration kept the identity: %+v", reg)
	}
	removeMachine(t, f.s, f.ctx, red.MachineID)
	back, err := join(redKey, fpA)
	if err != nil || !back.Restored || back.MachineID != red.MachineID {
		t.Fatalf("red restore %+v, %v", back, err)
	}
}

// Team-scoped code and key reads and writes see only the scope's own.
func caseTeamJoinScopedReads(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	alice, bob, red := f.scope(f.team, f.alice), f.scope(f.team, f.bob), f.scope(f.red, f.alice)
	p := f.code(t, alice, "desk", nil)
	if _, err := f.s.TeamPairingStatus(f.ctx, bob, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("bob's status: %v", err)
	}
	if _, err := f.s.TeamPairingStatus(f.ctx, red, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("red status: %v", err)
	}
	if err := f.s.RevokeTeamPairing(f.ctx, bob, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("bob's revoke: %v", err)
	}
	if st, err := f.s.TeamPairingStatus(f.ctx, alice, p.ID); err != nil || st.State != "waiting" {
		t.Fatalf("alice's status %+v, %v", st, err)
	}
	k, err := f.s.CreateTeamEnrollmentKey(f.ctx, alice, db.EnrollmentKeyInput{Label: "ci"})
	if err != nil || k.CreatedBy != f.alice {
		t.Fatalf("key %+v, %v", k, err)
	}
	if _, err := f.s.CreateTeamEnrollmentKey(f.ctx, bob, db.EnrollmentKeyInput{Label: "bob"}); err != nil {
		t.Fatal(err)
	}
	if ks, err := f.s.ListTeamEnrollmentKeys(f.ctx, alice); err != nil || len(ks) != 1 || ks[0].ID != k.ID {
		t.Fatalf("alice's keys %+v, %v", ks, err)
	}
	if ks, err := f.s.ListTeamEnrollmentKeys(f.ctx, red); err != nil || len(ks) != 0 {
		t.Fatalf("red keys %+v, %v", ks, err)
	}
	for name, sc := range map[string]db.JoinScope{"bob": bob, "red": red} {
		if err := f.s.RevokeTeamEnrollmentKey(f.ctx, sc, k.ID); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("%s's key revoke: %v", name, err)
		}
	}
	if err := f.s.RevokeTeamEnrollmentKey(f.ctx, alice, k.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RevokeTeamPairing(f.ctx, alice, p.ID); err != nil {
		t.Fatal(err)
	}
	// A legacy listing still sees every key.
	if ks, err := f.s.ListEnrollmentKeys(f.ctx); err != nil || len(ks) != 1 {
		t.Fatalf("legacy keys %+v, %v", ks, err)
	}
}

// A legacy code (scoped by its legacy creator to the default team and its
// creator) redeems as a Teams join of that team and creator.
func caseTeamJoinLegacyCodeRedeems(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	p, err := f.s.CreatePairing(f.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := f.redeem(p.Code, "legacy-code", fpA)
	if err != nil || g.Restored {
		t.Fatalf("legacy code %+v, %v", g, err)
	}
	wantRegistration(t, f.registration(t, g.MachineID), f.team, db.ActingUser(f.ctx), fpA)
	f.noLegacyFingerprint(t, fpA)
	if m, err := f.s.GetMachineInfo(f.ctx, g.MachineID); err != nil || m.CreatedBy != db.ActingUser(f.ctx) {
		t.Fatalf("machine %+v, %v", m, err)
	}
}

// Moved instances pair only within one team and owner; a direct retire
// cannot cross them either.
func caseMovedConnectionsStayInTeamAndOwner(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	origin := f.join(t, f.scope(f.team, f.alice), "a", "")
	sameOwner := f.join(t, f.scope(f.team, f.alice), "b", "")
	otherTeam := f.join(t, f.scope(f.red, f.alice), "c", "")
	otherOwner := f.join(t, f.scope(f.team, f.bob), "d", "")
	conn := map[int64]int64{}
	if err := f.e.Write(f.ctx, func(tx store.Tx) error {
		for _, m := range []int64{origin.MachineID, sameOwner.MachineID, otherTeam.MachineID, otherOwner.MachineID} {
			id, err := tx.Connections().Insert(f.ctx, m, "codex", "codex-home", "Codex", true)
			if err != nil {
				return err
			}
			conn[m] = id
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	moves, err := f.s.MovedConnections(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	a, b := conn[origin.MachineID], conn[sameOwner.MachineID]
	want := []db.Move{{Old: min(a, b), New: max(a, b)}, {Old: max(a, b), New: min(a, b)}}
	if !slices.Equal(moves, want) {
		t.Fatalf("moves %+v, want %+v", moves, want)
	}
	for _, m := range []int64{otherTeam.MachineID, otherOwner.MachineID} {
		var conflict *db.ConflictError
		if err := f.s.RetireConnection(f.ctx, a, conn[m]); !errors.As(err, &conflict) {
			t.Fatalf("retire onto machine %d: %v", m, err)
		}
	}
	if err := f.s.RetireConnection(f.ctx, a, b); err != nil {
		t.Fatalf("retire onto the same owner's: %v", err)
	}
}
