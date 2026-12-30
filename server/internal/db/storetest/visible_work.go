package storetest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Visible work (ADR 0033 "Visibility", docs/storage.md "Visible work",
// #896): Team work is visible to and editable by every member of its team,
// private work only by its owner and the owner's agents, under the work
// viewer a Teams request binds. Without a viewer nothing changes.

func init() {
	register("VisibleWorkReadsAndEdits", caseVisibleWorkReadsAndEdits)
	register("VisibleWorkMembership", caseVisibleWorkMembership)
	register("VisibleWorkReadyAndClaims", caseVisibleWorkReadyAndClaims)
	register("VisibleWorkTrees", caseVisibleWorkTrees)
	register("VisibleWorkSchedules", caseVisibleWorkSchedules)
}

// visibleWorld is the two-team seed: Red (the default team) and Blue.
// Alice and Carol own work in Red; Bob is in both; Tara is Red's team
// admin; Ivan is instance admin in no team; Nora is in no team.
type visibleWorld struct {
	s                                   *db.Store
	e                                   store.Engine
	red, blue                           int64
	alice, carol, bob, tara, ivan, nora int64
	redProject, blueProject             int64
}

func newVisibleWorld(t *testing.T, open Factory) visibleWorld {
	t.Helper()
	e := open(t)
	s := db.NewStore(e)
	claimTeams(t, s)
	w := visibleWorld{s: s, e: e, red: defaultTeam(t, s).ID}
	w.blue = insertTeam(t, s, "Blue")
	member := func(email string, teams ...int64) int64 {
		id := insertMember(t, s, email)
		for _, team := range teams {
			putMembership(t, s, team, id, store.TeamMember, store.MembershipActive)
		}
		return id
	}
	w.alice = member("alice@example.test", w.red)
	w.carol = member("carol@example.test", w.red)
	w.bob = member("bob@example.test", w.red, w.blue)
	w.tara = member("tara@example.test")
	putMembership(t, s, w.red, w.tara, store.TeamAdmin, store.MembershipActive)
	w.ivan = member("ivan@example.test")
	if err := s.WriteAccess(t.Context(), func(r store.Access) error {
		return r.SetAccountRole(t.Context(), w.ivan, store.AccountRole("admin"))
	}); err != nil {
		t.Fatal(err)
	}
	w.nora = member("nora@example.test")
	ctx := t.Context()
	red, err := s.InsertProject(ctx, db.Project{Title: "red"})
	if err != nil {
		t.Fatal(err)
	}
	blue, err := s.InsertProject(ctx, db.Project{Title: "blue"})
	if err != nil {
		t.Fatal(err)
	}
	w.redProject, w.blueProject = red.ID, blue.ID
	return w
}

// as is ctx bound to account's view of team.
func as(team, account int64) context.Context {
	return db.WithWorkViewer(context.Background(), db.WorkViewer{TeamID: team, AccountID: account})
}

func (w visibleWorld) task(t *testing.T, ctx context.Context, title string, v db.Visibility, mod ...func(*db.NewTask)) db.Task {
	t.Helper()
	in := db.NewTask{ProjectID: w.redProject, Title: title, Prompt: "p", Visibility: v}
	for _, m := range mod {
		m(&in)
	}
	task, err := w.s.CreateTask(ctx, in)
	if err != nil {
		t.Fatalf("create %q: %v", title, err)
	}
	return task
}

func byAgent(in *db.NewTask) { in.RunBy = db.RunByAgent }

func wantNotFound(t *testing.T, label string, err error) {
	t.Helper()
	if !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("%s: got %v, want not found", label, err)
	}
}

func wantNoScope(t *testing.T, label string, err error) {
	t.Helper()
	if !errors.Is(err, db.ErrNoTeamScope) {
		t.Fatalf("%s: got %v, want no team scope", label, err)
	}
}

func has(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// Shared Team work, private denial to every other account and role,
// wrong-team IDs, short and trigram search, totals, cursors bound to their
// viewer, guarded edits and lifecycle, and the unrestricted legacy path.
func caseVisibleWorkReadsAndEdits(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol := as(w.red, w.alice), as(w.red, w.carol)
	secret := w.task(t, alice, "secret alpha", db.VisibilityPrivate)
	shared := w.task(t, carol, "shared alpha", "")
	if secret.Visibility == nil || *secret.Visibility != db.VisibilityPrivate || secret.OwnerID == nil || *secret.OwnerID != w.alice {
		t.Fatalf("private task scope = %+v", secret.WorkScopeFields)
	}
	if shared.Visibility == nil || *shared.Visibility != db.VisibilityTeam || shared.OwnerID != nil {
		t.Fatalf("team task scope = %+v", shared.WorkScopeFields)
	}

	// Direct reads.
	if _, err := s.GetTask(alice, secret.ID); err != nil {
		t.Fatalf("owner reads private: %v", err)
	}
	for label, ctx := range map[string]context.Context{
		"other owner": carol, "dual member in Red": as(w.red, w.bob), "team admin": as(w.red, w.tara),
		"dual member in Blue": as(w.blue, w.bob),
	} {
		_, err := s.GetTask(ctx, secret.ID)
		wantNotFound(t, label+" reads private", err)
		if _, err := s.VisibleWork(ctx, db.WorkTask, secret.ID); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("%s VisibleWork: %v", label, err)
		}
	}
	_, err := s.GetTask(as(w.blue, w.bob), shared.ID)
	wantNotFound(t, "Red team work read in Blue", err)
	for label, ctx := range map[string]context.Context{"instance admin": as(w.red, w.ivan), "outsider": as(w.red, w.nora), "no viewer team": as(0, w.alice)} {
		_, err := s.GetTask(ctx, shared.ID)
		wantNoScope(t, label, err)
	}
	if _, err := s.VisibleWork(context.Background(), db.WorkTask, shared.ID); !errors.Is(err, db.ErrNoTeamScope) {
		t.Fatalf("VisibleWork without a viewer: %v", err)
	}
	if got, err := s.VisibleWork(alice, db.WorkTask, secret.ID); err != nil || got.TeamID != w.red || got.Visibility != db.VisibilityPrivate || *got.OwnerUserID != w.alice {
		t.Fatalf("VisibleWork for the owner = %+v %v", got, err)
	}
	// The legacy path (no viewer) is unrestricted.
	if _, err := s.GetTask(context.Background(), secret.ID); err != nil {
		t.Fatalf("legacy read: %v", err)
	}
	// Legacy writes keep the migrated default: Team work in the project's team.
	legacy, err := s.CreateTask(context.Background(), db.NewTask{ProjectID: w.redProject, Title: "legacy", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if got := workScope(t, w.e, store.WorkTask, legacy.ID); got.TeamID != w.red || got.Visibility != store.VisibilityTeam || got.OwnerUserID != nil {
		t.Fatalf("legacy task scope = %+v", got)
	}

	// Lists, counts and search.
	all := db.TaskFilter{Finished: "all"}
	list := func(ctx context.Context, f db.TaskFilter) []int64 {
		t.Helper()
		tasks, err := s.ListTasks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return taskIDs(tasks)
	}
	if got := list(carol, all); has(got, secret.ID) || !has(got, shared.ID) {
		t.Fatalf("carol lists %v", got)
	}
	if got := list(alice, all); !has(got, secret.ID) || !has(got, shared.ID) {
		t.Fatalf("alice lists %v", got)
	}
	if got := list(as(w.blue, w.bob), all); len(got) != 0 {
		t.Fatalf("Blue lists %v", got)
	}
	for _, q := range []string{"al", "alpha", "secret"} {
		f := all
		f.Q = q
		if got := list(carol, f); has(got, secret.ID) {
			t.Fatalf("carol searching %q finds private: %v", q, got)
		}
		if q != "secret" && !has(list(carol, f), shared.ID) {
			t.Fatalf("carol searching %q misses team work", q)
		}
		if got := list(alice, f); !has(got, secret.ID) {
			t.Fatalf("alice searching %q misses her private task: %v", q, got)
		}
	}
	page, err := s.ListTaskPage(carol, all, "", 1)
	if err != nil || page.Total != 2 || len(page.Tasks) != 1 || page.NextCursor == nil {
		t.Fatalf("carol page = %+v %v", page, err)
	}
	page, err = s.ListTaskPage(alice, all, "", 1)
	if err != nil || page.Total != 3 || page.NextCursor == nil {
		t.Fatalf("alice page = %+v %v", page, err)
	}
	var invalid *db.InvalidError
	if _, err := s.ListTaskPage(carol, all, *page.NextCursor, 1); !errors.As(err, &invalid) {
		t.Fatalf("carol reuses alice's cursor: %v", err)
	}
	if _, err := s.ListTaskPage(alice, all, *page.NextCursor, 1); err != nil {
		t.Fatalf("alice continues her cursor: %v", err)
	}

	// Visibility grants editing; private stays the owner's.
	if _, err := s.UpdateTask(carol, shared.ID, db.TaskPatch{Title: db.Optional[string]{Set: true, V: "edited by carol"}}); err != nil {
		t.Fatalf("member edits team work: %v", err)
	}
	if _, err := s.UpdateTask(alice, shared.ID, db.TaskPatch{Title: db.Optional[string]{Set: true, V: "edited by alice"}}); err != nil {
		t.Fatalf("another member edits team work: %v", err)
	}
	for label, try := range map[string]func() error{
		"update": func() error {
			_, err := s.UpdateTask(carol, secret.ID, db.TaskPatch{Title: db.Optional[string]{Set: true, V: "x"}})
			return err
		},
		"delete":    func() error { return s.DeleteTask(carol, secret.ID) },
		"archive":   func() error { _, err := s.ArchiveTask(carol, secret.ID, true); return err },
		"duplicate": func() error { _, err := s.DuplicateTask(carol, secret.ID); return err },
		"close":     func() error { _, err := s.CloseTask(carol, secret.ID, db.CloseRequest{RequestID: "c1"}); return err },
		"reopen": func() error {
			_, err := s.ReopenTask(carol, secret.ID, db.AcceptanceRequest{RequestID: "r1"})
			return err
		},
		"complete": func() error {
			_, err := s.ChangeAcceptance(carol, secret.ID, db.AcceptanceRequest{RequestID: "a1"}, false)
			return err
		},
		"events":      func() error { _, err := s.TaskEvents(carol, secret.ID); return err },
		"acceptances": func() error { _, err := s.Acceptances(carol, secret.ID); return err },
	} {
		wantNotFound(t, "carol "+label+" private", try())
	}
	if got, err := s.GetTask(alice, secret.ID); err != nil || got.Title != "secret alpha" || got.ArchivedAt != nil || got.ClosedAt != nil {
		t.Fatalf("private task after refusals = %+v %v", got, err)
	}
	// The owner's duplicate keeps her scope.
	dup, err := s.DuplicateTask(alice, secret.ID)
	if err != nil || dup.Visibility == nil || *dup.Visibility != db.VisibilityPrivate || *dup.OwnerID != w.alice {
		t.Fatalf("owner's duplicate = %+v %v", dup.WorkScopeFields, err)
	}
	if _, err := s.ArchiveTask(alice, secret.ID, true); err != nil {
		t.Fatalf("owner archives: %v", err)
	}
	if _, err := s.ArchiveTask(alice, secret.ID, false); err != nil {
		t.Fatalf("owner unarchives: %v", err)
	}
	if _, err := s.CloseTask(alice, secret.ID, db.CloseRequest{RequestID: "close"}); err != nil {
		t.Fatalf("owner closes: %v", err)
	}
	if _, err := s.ReopenTask(alice, secret.ID, db.AcceptanceRequest{RequestID: "reopen"}); err != nil {
		t.Fatalf("owner reopens: %v", err)
	}

	// Creation: the project is in the viewer's team; private needs a person.
	placeProject(t, w.e, w.blueProject, w.blue)
	_, err = s.CreateTask(alice, db.NewTask{ProjectID: w.blueProject, Title: "x", Prompt: "p"})
	wantNotFound(t, "Red viewer creates in a Blue project", err)
	if _, err := s.CreateTask(as(w.blue, w.bob), db.NewTask{ProjectID: w.blueProject, Title: "blue", Prompt: "p"}); err != nil {
		t.Fatalf("Blue member creates in Blue: %v", err)
	}
	machine := db.WithWorkViewer(context.Background(), db.WorkViewer{TeamID: w.red})
	for label, ctx := range map[string]context.Context{"machine agent": machine, "legacy": context.Background()} {
		var invalid *db.InvalidError
		if _, err := s.CreateTask(ctx, db.NewTask{ProjectID: w.redProject, Title: "x", Prompt: "p", Visibility: db.VisibilityPrivate}); !errors.As(err, &invalid) {
			t.Fatalf("%s creates private work: %v", label, err)
		}
	}
	// A machine agent sees Team work only.
	if _, err := s.GetTask(machine, shared.ID); err != nil {
		t.Fatalf("machine agent reads team work: %v", err)
	}
	_, err = s.GetTask(machine, secret.ID)
	wantNotFound(t, "machine agent reads private", err)

	// Project activity counts only visible work.
	if err := s.TouchTask(context.Background(), secret.ID); err != nil {
		t.Fatal(err)
	}
	activity := func(ctx context.Context) *time.Time {
		t.Helper()
		p, err := s.GetProject(ctx, w.redProject)
		if err != nil {
			t.Fatal(err)
		}
		return p.LastActivityAt
	}
	if a, c := activity(alice), activity(carol); a == nil || c == nil || !c.Before(*a) && !c.Equal(*a) {
		t.Fatalf("project activity alice %v carol %v", a, c)
	}
}

func placeProject(t *testing.T, e store.Engine, project, team int64) {
	t.Helper()
	mustScopes(t, e, func(r store.TeamScopes) error { return r.PlaceProject(t.Context(), project, team) })
}

// The viewer's current access is rechecked in the acting transaction: a
// removed membership and an agent credential bound to an earlier membership
// generation deny; the owner's current agent sees her private work.
func caseVisibleWorkMembership(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	secret := w.task(t, as(w.red, w.alice), "secret", db.VisibilityPrivate)
	m := putMembership(t, s, w.red, w.alice, store.TeamMember, store.MembershipActive)
	agent := func(gen int64) context.Context {
		return db.WithWorkViewer(context.Background(), db.WorkViewer{TeamID: w.red, AccountID: w.alice, Agent: true, Generation: &gen})
	}
	if _, err := s.GetTask(agent(m.Generation), secret.ID); err != nil {
		t.Fatalf("owner's agent reads private: %v", err)
	}
	_, err := s.GetTask(agent(m.Generation+1), secret.ID)
	wantNoScope(t, "agent bound to another generation", err)
	putMembership(t, s, w.red, w.alice, store.TeamMember, store.MembershipRemoved)
	_, err = s.GetTask(as(w.red, w.alice), secret.ID)
	wantNoScope(t, "removed owner", err)
	_, err = s.GetTask(agent(m.Generation), secret.ID)
	wantNoScope(t, "removed owner's agent", err)
	// Lists filter by the bound viewer; the request scope (api withTeam)
	// rechecks membership before binding it.
}

// Ready work and claims see only visible work: 25 hidden ready rows never
// crowd out a visible one; a hidden task cannot be claimed, released or
// reported, and a report's replay is not disclosed.
func caseVisibleWorkReadyAndClaims(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol := as(w.red, w.alice), as(w.red, w.carol)
	var hidden []int64
	for i := range 25 {
		hidden = append(hidden, w.task(t, alice, fmt.Sprintf("hidden %d", i), db.VisibilityPrivate, byAgent).ID)
	}
	visible := w.task(t, carol, "visible", "", byAgent)
	ready, err := s.ReadyTasks(carol, db.ReadyFilter{Limit: 25})
	if err != nil || len(ready) != 1 || ready[0].ID != visible.ID {
		t.Fatalf("carol's ready work = %v %v", taskIDs(ready), err)
	}
	if ready, err := s.ReadyTasks(alice, db.ReadyFilter{Limit: 30}); err != nil || len(ready) != 26 {
		t.Fatalf("alice's ready work = %d %v", len(ready), err)
	}
	carolSession, aliceSession := session("carol-agent"), session("alice-agent")
	carolAgent, aliceAgent := asAgent(carol, &carolSession), asAgent(alice, &aliceSession)
	if r, err := s.ClaimTask(carolAgent, visible.ID, db.ClaimOptions{Exclusive: true, Next: true}); err != nil || !r.Created {
		t.Fatalf("carol claims visible ready work: %v", err)
	}
	_, err = s.ClaimTask(carolAgent, hidden[0], db.ClaimOptions{Exclusive: true})
	wantNotFound(t, "carol claims private", err)
	if _, err := s.ClaimTask(aliceAgent, hidden[0], db.ClaimOptions{Exclusive: true}); err != nil {
		t.Fatalf("alice claims her private task: %v", err)
	}
	_, _, err = s.ReleaseTask(carolAgent, hidden[0])
	wantNotFound(t, "carol releases private", err)
	_, err = s.AttachSession(carolAgent, hidden[0], nil)
	wantNotFound(t, "carol attaches to private", err)
	report := done("done", "r-private")
	if _, err := s.ReportTask(aliceAgent, hidden[0], report); err != nil {
		t.Fatalf("alice reports: %v", err)
	}
	_, err = s.ReportTask(carolAgent, hidden[0], report)
	wantNotFound(t, "carol replays alice's report", err)
	if got, err := s.GetTask(alice, hidden[0]); err != nil || got.AcceptanceID == nil {
		t.Fatalf("alice's task after carol's replay = %v %v", got.Status, err)
	}
}

// One tree has one visibility and owner: members inherit it, an implicit
// tree forms only from compatible needs, and conflicting membership, moves
// and edges are refused atomically without disclosing hidden work.
func caseVisibleWorkTrees(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol := as(w.red, w.alice), as(w.red, w.carol)
	a := w.task(t, alice, "a", db.VisibilityPrivate)
	b := w.task(t, alice, "b", db.VisibilityPrivate)
	team := w.task(t, carol, "team", "")
	private, err := s.CreateTree(alice, db.NewTree{Title: "Private", Visibility: db.VisibilityPrivate,
		Tasks: []db.TreeMember{{TaskID: a.ID}, {TaskID: b.ID, Needs: []int64{a.ID}}}})
	if err != nil {
		t.Fatal(err)
	}
	if private.Visibility == nil || *private.Visibility != db.VisibilityPrivate || *private.OwnerID != w.alice {
		t.Fatalf("private tree scope = %+v", private.WorkScopeFields)
	}
	teamTree, err := s.CreateTree(carol, db.NewTree{Title: "Team", Tasks: []db.TreeMember{{TaskID: team.ID}}})
	if err != nil {
		t.Fatal(err)
	}

	// Reads.
	_, err = s.GetTree(carol, private.ID)
	wantNotFound(t, "carol reads private tree", err)
	trees, err := s.ListTrees(carol, db.TreeFilter{View: db.TreeViewAll})
	if err != nil || len(trees) != 1 || trees[0].ID != teamTree.ID {
		t.Fatalf("carol's trees = %d %v", len(trees), err)
	}
	if page, err := s.ListTreePage(carol, db.TreeFilter{View: db.TreeViewAll}, "", 10); err != nil || page.Total != 1 {
		t.Fatalf("carol's tree page = %+v %v", page, err)
	}
	if trees, err := s.ListTrees(alice, db.TreeFilter{View: db.TreeViewAll}); err != nil || len(trees) != 2 {
		t.Fatalf("alice's trees = %d %v", len(trees), err)
	}

	// Members inherit the tree's scope.
	joined, err := s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "joins", Prompt: "p", TreeID: &private.ID})
	if err != nil || joined.Visibility == nil || *joined.Visibility != db.VisibilityPrivate || *joined.OwnerID != w.alice {
		t.Fatalf("member joining the private tree = %+v %v", joined.WorkScopeFields, err)
	}
	needing, err := s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "needs b", Prompt: "p", Needs: []int64{b.ID}})
	if err != nil || *needing.Visibility != db.VisibilityPrivate || needing.TreeID == nil || *needing.TreeID != private.ID {
		t.Fatalf("task needing a private member = %+v tree %v %v", needing.WorkScopeFields, needing.TreeID, err)
	}
	// An implicit tree forms from compatible needs and takes their scope.
	c := w.task(t, alice, "c", db.VisibilityPrivate)
	implicit, err := s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "needs c", Prompt: "p", Needs: []int64{c.ID}})
	if err != nil || implicit.TreeID == nil {
		t.Fatalf("implicit tree: %v", err)
	}
	if tree, err := s.GetTree(alice, *implicit.TreeID); err != nil || *tree.Visibility != db.VisibilityPrivate || *tree.OwnerID != w.alice {
		t.Fatalf("implicit tree scope = %+v %v", tree.WorkScopeFields, err)
	}
	_, err = s.GetTree(carol, *implicit.TreeID)
	wantNotFound(t, "carol reads the implicit private tree", err)

	trees0, _ := s.ListTrees(alice, db.TreeFilter{View: db.TreeViewAll})
	tasks0, _ := s.ListTasks(alice, db.TaskFilter{Finished: "all"})
	journal0 := treeJournalLen(t, s, alice, private.ID)
	// Conflicts are refused atomically.
	d := w.task(t, alice, "d", db.VisibilityPrivate)
	tasks0 = append(tasks0, d)
	for label, try := range map[string]func() error{
		"team tree with a private member": func() error {
			_, err := s.CreateTree(alice, db.NewTree{Title: "mixed", Tasks: []db.TreeMember{{TaskID: team.ID}, {TaskID: d.ID}}})
			return err
		},
		"private task moves into a team tree": func() error { _, err := s.AddToTree(alice, teamTree.ID, a.ID, nil); return err },
		"team task with a private need": func() error {
			_, err := s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "mixed", Prompt: "p", Visibility: db.VisibilityTeam, Needs: []int64{d.ID}})
			return err
		},
		"team task joins a private tree": func() error {
			_, err := s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "mixed", Prompt: "p", Visibility: db.VisibilityTeam, TreeID: &private.ID})
			return err
		},
		"implicit tree from mixed needs": func() error {
			_, err := s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "mixed", Prompt: "p", Needs: []int64{d.ID, team.ID}})
			return err
		},
	} {
		if err := try(); err == nil {
			t.Fatalf("%s: want a conflict", label)
		} else {
			wantConflict(t, err, "share one visibility")
		}
	}
	if trees, _ := s.ListTrees(alice, db.TreeFilter{View: db.TreeViewAll}); len(trees) != len(trees0) {
		t.Fatalf("refusals left trees: %d, want %d", len(trees), len(trees0))
	}
	if tasks, _ := s.ListTasks(alice, db.TaskFilter{Finished: "all"}); len(tasks) != len(tasks0) {
		t.Fatalf("refusals left tasks: %d, want %d", len(tasks), len(tasks0))
	}
	if got, err := s.GetTask(alice, a.ID); err != nil || got.TreeID == nil || *got.TreeID != private.ID {
		t.Fatalf("refused move changed membership: %v %v", got.TreeID, err)
	}
	if n := treeJournalLen(t, s, alice, private.ID); n != journal0 {
		t.Fatalf("refusals journaled: %d entries, want %d", n, journal0)
	}

	// Hidden work reads as absent in every tree operation.
	for label, try := range map[string]func() error{
		"add hidden task": func() error { _, err := s.AddToTree(carol, teamTree.ID, d.ID, nil); return err },
		"add to hidden":   func() error { _, err := s.AddToTree(carol, private.ID, team.ID, nil); return err },
		"hidden need":     func() error { _, err := s.SetNeeds(carol, team.ID, []int64{a.ID}); return err },
		"remove from":     func() error { return s.RemoveFromTree(carol, private.ID, a.ID) },
		"update": func() error {
			_, err := s.UpdateTree(carol, private.ID, db.TreePatch{Title: db.Optional[string]{Set: true, V: "x"}})
			return err
		},
		"dissolve": func() error { return s.DissolveTree(carol, private.ID) },
		"delete":   func() error { return s.DeleteTree(carol, private.ID) },
		"archive":  func() error { _, err := s.SetTreeArchived(carol, private.ID, true); return err },
		"close": func() error {
			_, err := s.FinishTree(carol, private.ID, db.TreeClosed, db.FinishRequest{Reason: "x"})
			return err
		},
		"reopen":    func() error { _, err := s.ReopenTree(carol, private.ID); return err },
		"startable": func() error { _, err := s.StartableInTree(carol, private.ID); return err },
		"needs via a need": func() error {
			_, err := s.CreateTask(carol, db.NewTask{ProjectID: w.redProject, Title: "x", Prompt: "p", Needs: []int64{a.ID}})
			return err
		},
		"join hidden tree": func() error {
			_, err := s.CreateTask(carol, db.NewTask{ProjectID: w.redProject, Title: "x", Prompt: "p", TreeID: &private.ID})
			return err
		},
	} {
		wantNotFound(t, "carol: "+label, try())
	}

	// Lifecycle by the owner; detaching keeps each member's scope.
	if _, err := s.FinishTree(alice, private.ID, db.TreeClosed, db.FinishRequest{Reason: "done"}); err != nil {
		t.Fatalf("owner closes the tree: %v", err)
	}
	if _, err := s.ReopenTree(alice, private.ID); err != nil {
		t.Fatalf("owner reopens the tree: %v", err)
	}
	if err := s.RemoveFromTree(alice, private.ID, joined.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetTask(alice, joined.ID); err != nil || got.TreeID != nil || *got.Visibility != db.VisibilityPrivate {
		t.Fatalf("removed member = tree %v %+v %v", got.TreeID, got.WorkScopeFields, err)
	}
	if err := s.DissolveTree(alice, private.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a.ID, b.ID} {
		got, err := s.GetTask(alice, id)
		if err != nil || got.TreeID != nil || *got.Visibility != db.VisibilityPrivate || *got.OwnerID != w.alice {
			t.Fatalf("dissolved member %d = %+v %v", id, got.WorkScopeFields, err)
		}
		_, err = s.GetTask(carol, id)
		wantNotFound(t, "carol reads a dissolved private member", err)
	}
}

func treeJournalLen(t *testing.T, s *db.Store, ctx context.Context, tree int64) int {
	t.Helper()
	page, err := s.ReadJournal(ctx, db.JournalOwner{TreeID: &tree}, db.JournalQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return len(page.Entries)
}

// A schedule keeps its visibility and owner: every fire spawns a task of
// the same scope, and hidden schedules read,
// change and run as absent.
func caseVisibleWorkSchedules(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol := as(w.red, w.alice), as(w.red, w.carol)
	newSchedule := func(ctx context.Context, title string, v db.Visibility) db.Schedule {
		t.Helper()
		sc, err := s.CreateSchedule(ctx, db.NewSchedule{ProjectID: w.redProject, Title: title, Prompt: "p", Cron: "*/5 * * * *", Tz: "UTC",
			RunBy: db.RunByAgent, Visibility: v})
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	private := newSchedule(alice, "private", db.VisibilityPrivate)
	team := newSchedule(carol, "team", "")
	if private.Visibility == nil || *private.Visibility != db.VisibilityPrivate || *private.OwnerID != w.alice {
		t.Fatalf("private schedule scope = %+v", private.WorkScopeFields)
	}
	_, err := s.GetSchedule(carol, private.ID)
	wantNotFound(t, "carol reads private schedule", err)
	if list, err := s.ListSchedules(carol, db.ScheduleFilter{}); err != nil || len(list) != 1 || list[0].ID != team.ID {
		t.Fatalf("carol's schedules = %d %v", len(list), err)
	}
	for label, try := range map[string]func() error{
		"update": func() error {
			_, err := s.UpdateSchedule(carol, private.ID, db.SchedulePatch{Title: db.Optional[string]{Set: true, V: "x"}})
			return err
		},
		"runs":   func() error { _, err := s.ScheduleRuns(carol, private.ID, 10); return err },
		"run":    func() error { _, err := s.RunScheduleNow(carol, private.ID); return err },
		"delete": func() error { return s.DeleteSchedule(carol, private.ID) },
	} {
		wantNotFound(t, "carol "+label+" private schedule", try())
	}
	if runs, err := s.ScheduleRuns(alice, private.ID, 10); err != nil || len(runs) != 0 {
		t.Fatalf("refused run recorded runs: %d %v", len(runs), err)
	}

	wantScope := func(label string, task db.Task, v db.Visibility, owner *int64) {
		t.Helper()
		if task.Visibility == nil || *task.Visibility != v || !equalOwner(task.OwnerID, owner) || task.ScheduleID == nil {
			t.Fatalf("%s spawned %+v (schedule %v)", label, task.WorkScopeFields, task.ScheduleID)
		}
	}
	manual, err := s.RunScheduleNow(alice, private.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantScope("manual run", manual, db.VisibilityPrivate, &w.alice)
	_, err = s.GetTask(carol, manual.ID)
	wantNotFound(t, "carol reads a private spawn", err)
	// A cron fire runs with no viewer and keeps the stored scope.
	for _, sc := range []db.Schedule{private, team} {
		res, err := s.FireSchedule(context.Background(), sc.ID, *sc.NextRunAt, time.Hour)
		if err != nil || res.TaskID == nil {
			if sc.ID == private.ID && err == nil && res.TaskID == nil {
				// The manual run's task is still pending: the fire skips.
				continue
			}
			t.Fatalf("fire %d: %+v %v", sc.ID, res, err)
		}
		task, err := s.GetTask(context.Background(), *res.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if sc.ID == team.ID {
			wantScope("team fire", task, db.VisibilityTeam, nil)
		} else {
			wantScope("private fire", task, db.VisibilityPrivate, &w.alice)
		}
	}
}

func equalOwner(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
