package storetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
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
