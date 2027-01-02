package storetest

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Shared skills (ADR 0052).

func init() {
	register("SkillsLibrary", caseSkillsLibrary)
	register("SkillsMachineOwner", caseSkillsMachineOwner)
}

func newSkill(name, commit string, pack []byte) db.NewSkill {
	return db.NewSkill{Pack: pack, Skill: db.Skill{Name: name, Description: "what ✓", Repository: "acme/skills", Folder: "a/" + name,
		Branch: "main", Commit: commit, Hash: "hash-" + commit + name, Files: 2, Size: int64(len(pack))}}
}

func skillNames(all []db.Skill) []string {
	var out []string
	for _, s := range all {
		out = append(out, s.Name)
	}
	return out
}

func caseSkillsLibrary(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	// Every byte, so an encoding would show.
	pack := make([]byte, 1000)
	for i := range pack {
		pack[i] = byte(i)
	}
	all, err := s.AddSkills(ctx, db.DefaultUser, []db.NewSkill{newSkill("b", "one", pack), newSkill("a", "one", pack[:1])})
	if err != nil || !slices.Equal(skillNames(all), []string{"a", "b"}) {
		t.Fatalf("added %+v %v", all, err)
	}
	b := all[1]
	if b.Description != "what ✓" || b.Repository != "acme/skills" || b.Folder != "a/b" || b.Branch != "main" || b.Commit != "one" || b.Files != 2 || b.Size != 1000 || b.UpdatedAt.IsZero() {
		t.Fatalf("stored %+v", b)
	}
	// All of them or none.
	if _, err := s.AddSkills(ctx, db.DefaultUser, []db.NewSkill{newSkill("c", "one", pack), newSkill("b", "two", pack)}); conflictCode(err) != db.CodeSkillExists {
		t.Fatalf("a name twice: %v", err)
	}
	if all, err = s.ListSkills(ctx, db.DefaultUser); err != nil || len(all) != 2 {
		t.Fatalf("half an add stayed: %+v %v", all, err)
	}
	if got, err := s.SkillPack(ctx, db.DefaultUser, b.ID); err != nil || !bytes.Equal(got, pack) {
		t.Fatalf("pack: %d bytes, %v", len(got), err)
	}

	// Two updates of the same version: one wins.
	won := 0
	for _, err := range race(2, func(i int) error {
		n := newSkill("b", []string{"two", "three"}[i], pack[:500+i])
		n.ID = b.ID
		_, err := s.UpdateSkill(ctx, db.DefaultUser, n, "one")
		return err
	}) {
		if err == nil {
			won++
		} else if conflictCode(err) != db.CodeSkillChanged {
			t.Fatal(err)
		}
	}
	got, err := s.GetSkill(ctx, db.DefaultUser, b.ID)
	if won != 1 || err != nil || got.Commit == "one" || got.Hash != "hash-"+got.Commit+"b" {
		t.Fatalf("%d updates won: %+v %v", won, got, err)
	}

	m := join(t, s, ctx, "laptop", "")
	if err := s.SetMachineSkill(ctx, db.DefaultUser, m.MachineID, b.ID, true); err != nil {
		t.Fatal(err)
	}
	whole, err := s.SkillPack(ctx, db.DefaultUser, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	var parts []byte
	for {
		part, size, err := s.SkillPart(ctx, m.MachineID, got.Hash, int64(len(parts)), 200)
		if err != nil || size != int64(len(whole)) || len(part) > 200 {
			t.Fatalf("part at %d: %d of %d, %v", len(parts), len(part), size, err)
		}
		if parts = append(parts, part...); len(part) < 200 {
			break
		}
	}
	if !bytes.Equal(parts, whole) {
		t.Fatal("the parts are not the pack")
	}
	// A machine reads only what it uses.
	if _, _, err := s.SkillPart(ctx, m.MachineID, all[0].Hash, 0, 200); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("another skill: %v", err)
	}
	gone, err := s.DeleteSkill(ctx, db.DefaultUser, b.ID)
	if err != nil || len(gone.Machines) != 1 || gone.Machines[0].ID != m.MachineID {
		t.Fatalf("deleted %+v %v", gone, err)
	}
	if ms, err := s.GetMachineSkills(ctx, m.MachineID); err != nil || len(ms.Skills) != 0 {
		t.Fatalf("still on the machine: %+v %v", ms, err)
	}
}

func caseSkillsMachineOwner(t *testing.T, open Factory) {
	e := open(t)
	s := db.NewStore(e)
	ctx := t.Context()
	claimTeams(t, s)
	team := defaultTeam(t, s).ID
	alice, bob := insertMember(t, s, "alice@example.test"), insertMember(t, s, "bob@example.test")
	putMembership(t, s, team, alice, store.TeamMember, store.MembershipActive)
	putMembership(t, s, team, bob, store.TeamMember, store.MembershipActive)
	m := join(t, s, ctx, "laptop", "")
	own := func(user int64) {
		t.Helper()
		mustScopes(t, e, func(r store.TeamScopes) error { return r.SetRegistration(ctx, m.MachineID, team, user) })
	}
	uses := func(label string, want int) db.MachineSkills {
		t.Helper()
		got, err := s.GetMachineSkills(ctx, m.MachineID)
		if err != nil || len(got.Skills) != want {
			t.Fatalf("%s: %+v %v", label, got, err)
		}
		return got
	}
	own(alice)
	hers, err := s.AddSkills(ctx, alice, []db.NewSkill{newSkill("review", "one", []byte("a"))})
	if err != nil {
		t.Fatal(err)
	}
	// The same name in another library is another skill.
	his, err := s.AddSkills(ctx, bob, []db.NewSkill{newSkill("review", "one", []byte("b"))})
	if err != nil {
		t.Fatal(err)
	}
	var forbidden *db.ForbiddenError
	if err := s.SetMachineSkill(ctx, bob, m.MachineID, his[0].ID, true); !errors.As(err, &forbidden) {
		t.Fatalf("not the owner: %v", err)
	}
	if err := s.SetMachineSkill(ctx, alice, m.MachineID, his[0].ID, true); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("someone else's skill: %v", err)
	}
	if _, err := s.SkillPack(ctx, alice, his[0].ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("someone else's files: %v", err)
	}
	if _, err := s.DeleteSkill(ctx, alice, his[0].ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted someone else's: %v", err)
	}
	uses("nothing by itself", 0)
	add := func() {
		t.Helper()
		if err := s.SetMachineSkill(ctx, alice, m.MachineID, hers[0].ID, true); err != nil {
			t.Fatal(err)
		}
	}
	add()
	first := uses("added", 1).Skills[0]
	add()
	if again := uses("added again", 1).Skills[0]; again.Added <= first.Added {
		t.Fatalf("added again: %+v after %+v", again, first)
	}
	own(alice) // joined again by its owner
	uses("the same owner", 1)
	own(bob)
	uses("another owner", 0)
	own(alice)
	uses("and back", 0)

	add()
	if err := s.RemoveMachine(ctx, m.MachineID); err != nil {
		t.Fatal(err)
	}
	if err := e.Write(ctx, func(tx store.Tx) error { _, err := tx.Machines().Restore(ctx, m.MachineID, "", ""); return err }); err != nil {
		t.Fatal(err)
	}
	uses("joined again after a removal", 0)
}
