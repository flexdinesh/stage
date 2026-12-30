package storetest

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Goals (ADR 0037, docs/storage.md "Goals"): ticked by hand, a done goal
// accepts no changes, an agent never undoes a person's tick, and a goal is
// its team's or its private owner's.
func init() {
	register("GoalLifecycle", caseGoalLifecycle)
	register("GoalAgentCannotUndo", caseGoalAgentCannotUndo)
	register("GoalVisibility", caseGoalVisibility)
	register("ConcurrentGoalFinish", caseConcurrentGoalFinish)
}

func mustGoal(t *testing.T, s *db.Store, ctx context.Context, in db.NewGoal) db.Goal {
	t.Helper()
	g, err := s.CreateGoal(ctx, in)
	if err != nil {
		t.Fatalf("create goal %q: %v", in.Title, err)
	}
	return g
}

func goalIDs(t *testing.T, s *db.Store, ctx context.Context, f db.GoalFilter) []int64 {
	t.Helper()
	gs, err := s.ListGoals(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, g := range gs {
		ids = append(ids, g.ID)
	}
	return ids
}

func goalItemTitles(g db.Goal) []string {
	out := []string{}
	for _, it := range g.Items {
		out = append(out, it.Title)
	}
	return out
}

func wantForbidden(t *testing.T, label string, err error) {
	t.Helper()
	var forbidden *db.ForbiddenError
	if !errors.As(err, &forbidden) || forbidden.Code != "reopen_forbidden" {
		t.Fatalf("%s: got %v, want reopen_forbidden", label, err)
	}
}

func wantFinished(t *testing.T, label string, err error) {
	t.Helper()
	if conflictCode(err) != db.CodeFinished {
		t.Fatalf("%s: got %v, want finished", label, err)
	}
}

func caseGoalLifecycle(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "app")
	loose := mustGoal(t, s, ctx, db.NewGoal{Title: "  Loose  "})
	if loose.Title != "Loose" || loose.ProjectID != nil || loose.Items == nil || len(loose.Items) != 0 || loose.DoneAt != nil {
		t.Fatalf("loose goal %+v", loose)
	}
	g := mustGoal(t, s, ctx, db.NewGoal{Title: "Ship", Note: "why", ProjectID: &p.ID, Items: []string{"one", "two"}})
	if g.ProjectTitle == nil || *g.ProjectTitle != p.Title || g.Note != "why" || !slices.Equal(goalItemTitles(g), []string{"one", "two"}) {
		t.Fatalf("project goal %+v", g)
	}
	if _, err := s.CreateGoal(ctx, db.NewGoal{Title: " "}); !isInvalid(err) {
		t.Fatalf("empty title: %v", err)
	}
	if _, err := s.CreateGoal(ctx, db.NewGoal{Title: "x", ProjectID: new(int64(99999))}); !isInvalid(err) {
		t.Fatalf("unknown project: %v", err)
	}

	g, err := s.AddGoalItems(ctx, g.ID, []string{"three"})
	if err != nil || !slices.Equal(goalItemTitles(g), []string{"one", "two", "three"}) {
		t.Fatalf("add item %+v, %v", g, err)
	}
	one, two := g.Items[0].ID, g.Items[1].ID
	if g, err = s.UpdateGoalItem(ctx, g.ID, one, db.GoalItemPatch{Title: some("first"), Done: some(true)}); err != nil ||
		g.Items[0].Title != "first" || g.Items[0].DoneAt == nil || *g.Items[0].DoneBy != db.ByUser || g.DoneAt != nil {
		t.Fatalf("tick item %+v, %v", g, err)
	}
	if _, err := s.UpdateGoalItem(ctx, loose.ID, one, db.GoalItemPatch{Done: some(false)}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("item of another goal: %v", err)
	}
	if g, err = s.DeleteGoalItem(ctx, g.ID, two); err != nil || !slices.Equal(goalItemTitles(g), []string{"first", "three"}) {
		t.Fatalf("delete item %+v, %v", g, err)
	}

	// Done with an open item; then it takes nothing but a reopen.
	done, err := s.UpdateGoal(ctx, g.ID, db.GoalPatch{Done: some(true)})
	if err != nil || done.DoneAt == nil || *done.DoneBy != db.ByUser || done.Items[1].DoneAt != nil {
		t.Fatalf("done %+v, %v", done, err)
	}
	if again, err := s.UpdateGoal(ctx, g.ID, db.GoalPatch{Done: some(true)}); err != nil || !again.DoneAt.Equal(*done.DoneAt) {
		t.Fatalf("done replay %+v, %v", again, err)
	}
	_, err = s.UpdateGoal(ctx, g.ID, db.GoalPatch{Title: some("x")})
	wantFinished(t, "edit done goal", err)
	_, err = s.AddGoalItems(ctx, g.ID, []string{"x"})
	wantFinished(t, "add to done goal", err)
	_, err = s.UpdateGoalItem(ctx, g.ID, one, db.GoalItemPatch{Done: some(false)})
	wantFinished(t, "untick in done goal", err)

	project := db.GoalFilter{Status: db.GoalsAll, ProjectID: &p.ID}
	for label, c := range map[string]struct {
		f    db.GoalFilter
		want []int64
	}{
		"open":    {db.GoalFilter{Status: db.GoalsOpen}, []int64{loose.ID}},
		"done":    {db.GoalFilter{Status: db.GoalsDone}, []int64{g.ID}},
		"all":     {db.GoalFilter{Status: db.GoalsAll}, []int64{loose.ID, g.ID}},
		"project": {project, []int64{g.ID}},
	} {
		if got := goalIDs(t, s, ctx, c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s lists %v, want %v", label, got, c.want)
		}
	}

	// A reopen may edit in the same patch, here out of its project.
	g, err = s.UpdateGoal(ctx, g.ID, db.GoalPatch{Done: some(false), Note: some(""), ProjectID: db.Optional[int64]{Set: true, Null: true}})
	if err != nil || g.DoneAt != nil || g.DoneBy != nil || g.Note != "" || g.ProjectID != nil || g.ProjectTitle != nil || g.Title != "Ship" {
		t.Fatalf("reopened %+v, %v", g, err)
	}
	if err := s.DeleteGoal(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetGoal(ctx, g.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted goal: %v", err)
	}
}

func caseGoalAgentCannotUndo(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	g := mustGoal(t, s, agent, db.NewGoal{Title: "Ship", Items: []string{"person", "agent"}})
	person, bot := g.Items[0].ID, g.Items[1].ID
	if _, err := s.UpdateGoalItem(ctx, g.ID, person, db.GoalItemPatch{Done: some(true)}); err != nil {
		t.Fatal(err)
	}
	// Ticking it again does not make it the agent's.
	if g, err := s.UpdateGoalItem(agent, g.ID, person, db.GoalItemPatch{Done: some(true)}); err != nil || *g.Items[0].DoneBy != db.ByUser {
		t.Fatalf("agent replays a person's tick: %+v, %v", g, err)
	}
	_, err := s.UpdateGoalItem(agent, g.ID, person, db.GoalItemPatch{Done: some(false)})
	wantForbidden(t, "agent unticks a person's item", err)
	_, err = s.UpdateGoalItem(agent, g.ID, person, db.GoalItemPatch{Title: some("x")})
	wantForbidden(t, "agent renames a person's item", err)
	_, err = s.DeleteGoalItem(agent, g.ID, person)
	wantForbidden(t, "agent deletes a person's item", err)
	wantForbidden(t, "agent deletes a goal with a person's item", s.DeleteGoal(agent, g.ID))
	for _, done := range []bool{true, false} {
		if _, err := s.UpdateGoalItem(agent, g.ID, bot, db.GoalItemPatch{Done: some(done)}); err != nil {
			t.Fatalf("agent sets its own item %v: %v", done, err)
		}
	}

	// An agent reopens what an agent finished, never what a person did.
	if got, err := s.UpdateGoal(agent, g.ID, db.GoalPatch{Done: some(true)}); err != nil || *got.DoneBy != db.ByAgent {
		t.Fatalf("agent finishes %+v, %v", got, err)
	}
	if _, err := s.UpdateGoal(agent, g.ID, db.GoalPatch{Done: some(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGoal(ctx, g.ID, db.GoalPatch{Done: some(true)}); err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateGoal(agent, g.ID, db.GoalPatch{Done: some(false)})
	wantForbidden(t, "agent reopens a person's goal", err)
	wantForbidden(t, "agent deletes a person's goal", s.DeleteGoal(agent, g.ID))
}

func caseGoalVisibility(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol, blue := as(w.red, w.alice), as(w.red, w.carol), as(w.blue, w.bob)
	secret := mustGoal(t, s, alice, db.NewGoal{Title: "secret", Items: []string{"i"}, Visibility: db.VisibilityPrivate})
	shared := mustGoal(t, s, carol, db.NewGoal{Title: "shared", ProjectID: &w.redProject})
	if secret.OwnerID == nil || *secret.OwnerID != w.alice || shared.Visibility == nil || *shared.Visibility != db.VisibilityTeam || shared.OwnerID != nil {
		t.Fatalf("scopes %+v, %+v", secret.WorkScopeFields, shared.WorkScopeFields)
	}
	all := db.GoalFilter{Status: db.GoalsAll}
	if got := goalIDs(t, s, alice, all); !has(got, secret.ID) || !has(got, shared.ID) {
		t.Fatalf("owner lists %v", got)
	}
	if got := goalIDs(t, s, carol, all); has(got, secret.ID) || !has(got, shared.ID) {
		t.Fatalf("teammate lists %v", got)
	}
	if got := goalIDs(t, s, blue, all); len(got) != 0 {
		t.Fatalf("other team lists %v", got)
	}
	for label, ctx := range map[string]context.Context{"teammate": carol, "other team": blue} {
		_, err := s.GetGoal(ctx, secret.ID)
		wantNotFound(t, label+" reads private", err)
		_, err = s.UpdateGoal(ctx, secret.ID, db.GoalPatch{Done: some(true)})
		wantNotFound(t, label+" ticks private", err)
		_, err = s.AddGoalItems(ctx, secret.ID, []string{"x"})
		wantNotFound(t, label+" adds to private", err)
		_, err = s.UpdateGoalItem(ctx, secret.ID, secret.Items[0].ID, db.GoalItemPatch{Done: some(true)})
		wantNotFound(t, label+" ticks a private item", err)
		_, err = s.DeleteGoalItem(ctx, secret.ID, secret.Items[0].ID)
		wantNotFound(t, label+" deletes a private item", err)
		wantNotFound(t, label+" deletes private", s.DeleteGoal(ctx, secret.ID))
	}
	placeProject(t, w.e, w.blueProject, w.blue)
	// A teammate edits team goals; another team's project is unknown.
	if _, err := s.UpdateGoal(alice, shared.ID, db.GoalPatch{Title: some("ours")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGoal(alice, shared.ID, db.GoalPatch{ProjectID: some(w.blueProject)}); err == nil {
		t.Fatal("moved into another team's project")
	}
	_, err := s.ListGoals(as(w.red, w.nora), all)
	wantNoScope(t, "non-member lists", err)
}

// Items race a finish: each add lands while the goal is open or is refused.
func caseConcurrentGoalFinish(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	g := mustGoal(t, s, ctx, db.NewGoal{Title: "race"})
	got := make([]db.Goal, racers)
	errs := race(racers, func(i int) error {
		var err error
		if i == racers/2 {
			got[i], err = s.UpdateGoal(ctx, g.ID, db.GoalPatch{Done: some(true)})
			return err
		}
		got[i], err = s.AddGoalItems(ctx, g.ID, []string{"item"})
		return err
	})
	added := 0
	for i, err := range errs {
		switch {
		case i == racers/2:
			if err != nil || got[i].DoneAt == nil {
				t.Fatalf("finish %+v, %v", got[i], err)
			}
		case err == nil:
			added++
			if got[i].DoneAt != nil {
				t.Errorf("item added to a done goal %+v", got[i])
			}
		default:
			wantFinished(t, "late add", err)
		}
	}
	if after, err := s.GetGoal(ctx, g.ID); err != nil || len(after.Items) != added {
		t.Fatalf("%d items, want %d: %v", len(after.Items), added, err)
	}
}
