package storetest

import (
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Shared instructions (ADR 0052).

func init() {
	register("InstructionsRevisions", caseInstructionsRevisions)
	register("InstructionsMachineOwner", caseInstructionsMachineOwner)
}

func caseInstructionsRevisions(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	in, err := s.GetInstructions(ctx, db.DefaultUser)
	if err != nil || in != (db.Instructions{}) {
		t.Fatalf("before any: %+v %v", in, err)
	}
	// Two first saves, then two of revision 1: one of each wins.
	for revision := range int64(2) {
		won := 0
		for _, err := range race(2, func(i int) error {
			_, err := s.SaveInstructions(ctx, db.DefaultUser, strings.Repeat("x", int(revision)*2+i+1), revision)
			return err
		}) {
			if err == nil {
				won++
			} else if conflictCode(err) != db.CodeInstructionsChanged {
				t.Fatal(err)
			}
		}
		if won != 1 {
			t.Fatalf("revision %d: %d saves won", revision, won)
		}
	}
	in, err = s.SaveInstructions(ctx, db.DefaultUser, "# Mine ✓\r\n\r\ntext\n\n", 2)
	if err != nil || in.Text != "# Mine ✓\n\ntext" || in.Revision != 3 || in.UpdatedAt == nil {
		t.Fatalf("saved %+v %v", in, err)
	}
	if again, err := s.SaveInstructions(ctx, db.DefaultUser, in.Text, 3); err != nil || again.Revision != 3 {
		t.Fatalf("same text: %+v %v", again, err)
	}
	for _, bad := range []string{strings.Repeat("é", db.MaxInstructions/2) + "x", "a\x00b", "\xff"} {
		var invalid *db.InvalidError
		if _, err := s.SaveInstructions(ctx, db.DefaultUser, bad, 3); !errors.As(err, &invalid) {
			t.Fatalf("accepted %.10q: %v", bad, err)
		}
	}
}

func caseInstructionsMachineOwner(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	team := defaultTeam(t, s).ID
	alice, bob := insertMember(t, s, "alice@example.test"), insertMember(t, s, "bob@example.test")
	m := join(t, s, ctx, "laptop", "")
	own := func(user int64) {
		t.Helper()
		mustScopes(t, e, func(r store.TeamScopes) error { return r.SetRegistration(ctx, m.MachineID, team, user) })
	}
	want := func(label string, on bool, extra, text string, owner int64) {
		t.Helper()
		got, err := s.GetMachineInstructions(ctx, m.MachineID)
		if err != nil || got.On != on || got.Extra != extra || got.Text != text || got.OwnerUserID != owner {
			t.Fatalf("%s: %+v %v", label, got, err)
		}
	}
	putMembership(t, s, team, alice, store.TeamMember, store.MembershipActive)
	putMembership(t, s, team, bob, store.TeamMember, store.MembershipActive)
	yes := db.MachineInstructionsPatch{On: some(true)}
	own(alice)
	if _, err := s.SaveInstructions(ctx, alice, "alice's", 0); err != nil {
		t.Fatal(err)
	}
	want("off by default", false, "", "alice's", alice)
	var forbidden *db.ForbiddenError
	if _, err := s.SetMachineInstructions(ctx, bob, m.MachineID, yes); !errors.As(err, &forbidden) {
		t.Fatalf("not the owner: %v", err)
	}
	if _, err := s.SetMachineInstructions(ctx, alice, m.MachineID, yes); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetMachineInstructions(ctx, alice, m.MachineID, db.MachineInstructionsPatch{Extra: some("here\n")}); err != nil {
		t.Fatal(err)
	}
	own(alice) // joined again by its owner
	want("on", true, "here", "alice's", alice)

	own(bob)
	want("another owner", false, "", "", bob)
	own(alice)
	want("and back", false, "", "alice's", alice)

	if _, err := s.SetMachineInstructions(ctx, alice, m.MachineID, yes); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMachine(ctx, m.MachineID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetMachineInstructions(ctx, m.MachineID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("removed: %v", err)
	}
	if err := e.Write(ctx, func(tx store.Tx) error { _, err := tx.Machines().Restore(ctx, m.MachineID, "", ""); return err }); err != nil {
		t.Fatal(err)
	}
	want("joined again after a removal", false, "", "alice's", alice)
}
