package storetest

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

func init() {
	register("ListTaskPages", caseListTaskPages)
	register("ListTreePages", caseListTreePages)
}

// walkTasks reads every page of f at limit and returns the ids in order,
// checking each page's total.
func walkTasks(t *testing.T, s *db.Store, ctx context.Context, f db.TaskFilter, limit int) []int64 {
	t.Helper()
	ids := []int64{}
	cursor := ""
	total := -1
	for range 100 {
		page, err := s.ListTaskPage(ctx, f, cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Tasks) > limit {
			t.Fatalf("page of %d rows at limit %d", len(page.Tasks), limit)
		}
		if total >= 0 && page.Total != total {
			t.Fatalf("total changed %d -> %d", total, page.Total)
		}
		total = page.Total
		for _, x := range page.Tasks {
			ids = append(ids, x.ID)
		}
		if page.NextCursor == nil {
			if len(ids) != total {
				t.Fatalf("walked %d rows, total %d", len(ids), total)
			}
			return ids
		}
		cursor = *page.NextCursor
	}
	t.Fatal("page walk did not end")
	return nil
}

func walkTrees(t *testing.T, s *db.Store, ctx context.Context, f db.TreeFilter, limit int) []int64 {
	t.Helper()
	ids := []int64{}
	cursor := ""
	for range 100 {
		page, err := s.ListTreePage(ctx, f, cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Trees) > limit {
			t.Fatalf("page of %d rows at limit %d", len(page.Trees), limit)
		}
		for _, x := range page.Trees {
			ids = append(ids, x.ID)
		}
		if page.NextCursor == nil {
			if len(ids) != page.Total {
				t.Fatalf("walked %d rows, total %d", len(ids), page.Total)
			}
			return ids
		}
		cursor = *page.NextCursor
	}
	t.Fatal("page walk did not end")
	return nil
}

func taskIDsOf(ts []db.Task) []int64 {
	out := []int64{}
	for _, x := range ts {
		out = append(out, x.ID)
	}
	return out
}

func treeIDsOf(ts []db.TreeSummary) []int64 {
	out := []int64{}
	for _, x := range ts {
		out = append(out, x.ID)
	}
	return out
}

// completedOrder sorts ids by completion, newest first, then id DESC.
func completedOrder(at map[int64]time.Time, ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b int64) int {
		if c := at[b].Compare(at[a]); c != 0 {
			return c
		}
		return int(b - a)
	})
	return out
}

func caseListTaskPages(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "alpha")
	var loose []int64
	for _, title := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		loose = append(loose, mustTask(t, s, ctx, p.ID, title, nil).ID)
	}
	root := mustTask(t, s, ctx, p.ID, "root", nil)
	member := mustTask(t, s, ctx, p.ID, "member", []int64{root.ID})
	// Completed in the order c, a, b (a then archived); d archived with work left.
	for _, id := range []int64{loose[2], loose[0], loose[1]} {
		setState(t, s, ctx, id, db.StateDone)
		acceptTask(t, s, ctx, id)
	}
	for _, id := range []int64{loose[0], loose[3]} {
		if _, err := s.ArchiveTask(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	completedAt := map[int64]time.Time{}
	for _, id := range loose[:3] {
		task, err := s.GetTask(ctx, id)
		if err != nil || task.CompletedAt == nil {
			t.Fatalf("task %d completion %v: %v", id, task.CompletedAt, err)
		}
		completedAt[id] = *task.CompletedAt
	}

	all := func(f db.TaskFilter) []int64 {
		t.Helper()
		ts, err := s.ListTasks(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return taskIDsOf(ts)
	}
	yes, no := true, false

	// The walk matches the unpaged list, row for row, at every page size.
	for _, f := range []db.TaskFilter{{}, {Finished: "all"}, {Finished: "true"}, {NoTree: true}, {Completed: &no}} {
		want := all(f)
		for _, limit := range []int{1, 2, 3, 50} {
			if got := walkTasks(t, s, ctx, f, limit); !slices.Equal(got, want) {
				t.Fatalf("filter %+v limit %d: walked %v, want %v", f, limit, got, want)
			}
		}
	}
	if got := all(db.TaskFilter{NoTree: true}); slices.Contains(got, root.ID) || slices.Contains(got, member.ID) || len(got) != 3 {
		t.Fatalf("no tree %v", got)
	}
	// Every task is open, finished, or archived with work left (all only).
	if got := all(db.TaskFilter{}); !slices.Equal(got, []int64{member.ID, root.ID, loose[6], loose[5], loose[4]}) {
		t.Fatalf("open %v", got)
	}
	if got := all(db.TaskFilter{Finished: "true"}); !slices.Equal(got, []int64{loose[2], loose[1], loose[0]}) {
		t.Fatalf("finished %v", got)
	}
	if got := all(db.TaskFilter{Finished: "all"}); len(got) != 9 {
		t.Fatalf("all %v", got)
	}
	if got := all(db.TaskFilter{Completed: &no}); slices.ContainsFunc(got, func(id int64) bool { _, ok := completedAt[id]; return ok }) {
		t.Fatalf("uncompleted lists a completed task: %v", got)
	}

	// Completed, newest completion first.
	byCompletion := db.TaskFilter{Finished: "true", Sort: db.SortCompleted}
	want := completedOrder(completedAt, loose[:3])
	if got := walkTasks(t, s, ctx, db.TaskFilter{Completed: &yes, Sort: db.SortCompleted}, 2); !slices.Equal(got, want) {
		t.Fatalf("completed by completion %v, want %v", got, want)
	}
	if got := walkTasks(t, s, ctx, byCompletion, 2); !slices.Equal(got, want) {
		t.Fatalf("by completion %v, want %v", got, want)
	}
	// Completed before the second newest completion.
	edge := completedAt[want[1]]
	before := byCompletion
	before.CompletedBefore = &edge
	var older []int64
	for _, id := range want {
		if completedAt[id].Before(edge) {
			older = append(older, id)
		}
	}
	if got := walkTasks(t, s, ctx, before, 1); !slices.Equal(got, append([]int64{}, older...)) {
		t.Fatalf("completed before %v: %v, want %v", edge, got, older)
	}

	// Bad input.
	first, err := s.ListTaskPage(ctx, db.TaskFilter{}, "", 2)
	if err != nil || first.NextCursor == nil {
		t.Fatalf("first page %+v: %v", first, err)
	}
	for name, call := range map[string]func() error{
		"garbage cursor": func() error { _, err := s.ListTaskPage(ctx, db.TaskFilter{}, "garbage", 2); return err },
		"other filter": func() error {
			_, err := s.ListTaskPage(ctx, db.TaskFilter{Finished: "all"}, *first.NextCursor, 2)
			return err
		},
		"other sort":     func() error { _, err := s.ListTaskPage(ctx, byCompletion, *first.NextCursor, 2); return err },
		"limit 0":        func() error { _, err := s.ListTaskPage(ctx, db.TaskFilter{}, "", 0); return err },
		"limit too big":  func() error { _, err := s.ListTaskPage(ctx, db.TaskFilter{}, "", db.MaxPageLimit+1); return err },
		"sort no filter": func() error { _, err := s.ListTaskPage(ctx, db.TaskFilter{Sort: db.SortCompleted}, "", 2); return err },
	} {
		if err := call(); !isInvalid(err) {
			t.Fatalf("%s: want invalid, got %v", name, err)
		}
	}
}

func caseListTreePages(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "alpha")
	// tree makes a two-task tree; complete accepts both members.
	tree := func(title string, complete bool) int64 {
		t.Helper()
		a := mustTask(t, s, ctx, p.ID, title+"-a", nil)
		b := mustTask(t, s, ctx, p.ID, title+"-b", []int64{a.ID})
		if complete {
			for _, id := range []int64{a.ID, b.ID} {
				setState(t, s, ctx, id, db.StateDone)
				acceptTask(t, s, ctx, id)
			}
		}
		return *b.TreeID
	}
	active := tree("active", false)
	first := tree("first", true)
	marked := tree("marked", false)
	archived := tree("archived", false)
	second := tree("second", true)
	if _, err := s.FinishTree(ctx, marked, db.TreeClosed, db.FinishRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTreeArchived(ctx, archived, true); err != nil {
		t.Fatal(err)
	}

	list := func(f db.TreeFilter) []int64 {
		t.Helper()
		ts, err := s.ListTrees(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return treeIDsOf(ts)
	}
	sorted := func(ids []int64) []int64 { out := slices.Clone(ids); slices.Sort(out); return out }

	if got := sorted(list(db.TreeFilter{View: db.TreeViewFinished})); !slices.Equal(got, sorted([]int64{first, marked, second})) {
		t.Fatalf("finished %v", got)
	}
	if got := list(db.TreeFilter{View: db.TreeViewClosed}); !slices.Equal(got, []int64{marked}) {
		t.Fatalf("closed %v", got)
	}
	if got := sorted(list(db.TreeFilter{View: db.TreeViewCompleted})); !slices.Equal(got, sorted([]int64{first, second})) {
		t.Fatalf("completed %v", got)
	}
	for _, f := range []db.TreeFilter{{View: db.TreeViewAll}, {View: db.TreeViewFinished}, {}} {
		want := list(f)
		for _, limit := range []int{1, 2, 50} {
			if got := walkTrees(t, s, ctx, f, limit); !slices.Equal(got, want) {
				t.Fatalf("view %q limit %d: walked %v, want %v", f.View, limit, got, want)
			}
		}
	}
	if got := list(db.TreeFilter{}); !slices.Equal(got, []int64{active}) {
		t.Fatalf("active %v", got)
	}

	// Archiving a finished tree hides it from completed and closed, not from finished.
	if _, err := s.SetTreeArchived(ctx, marked, true); err != nil {
		t.Fatal(err)
	}
	if got := walkTrees(t, s, ctx, db.TreeFilter{View: db.TreeViewFinished, Sort: db.SortCompleted}, 1); !slices.Equal(got, []int64{marked, second, first}) {
		t.Fatalf("finished by completion %v, want %v", got, []int64{marked, second, first})
	}
	// Dissolved, it has no member left to date it: its own finish does.
	if err := s.DissolveTree(ctx, marked); err != nil {
		t.Fatal(err)
	}
	if got := walkTrees(t, s, ctx, db.TreeFilter{View: db.TreeViewFinished, Sort: db.SortCompleted}, 1); !slices.Equal(got, []int64{marked, second, first}) {
		t.Fatalf("finished with an empty tree %v, want %v", got, []int64{marked, second, first})
	}

	completedAt := map[int64]time.Time{}
	sums, err := s.ListTrees(ctx, db.TreeFilter{View: db.TreeViewCompleted})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range sums {
		if x.CompletedAt == nil {
			t.Fatalf("tree %d has no completion", x.ID)
		}
		completedAt[x.ID] = *x.CompletedAt
	}
	byCompletion := db.TreeFilter{View: db.TreeViewCompleted, Sort: db.SortCompleted}
	want := completedOrder(completedAt, []int64{first, second})
	if got := walkTrees(t, s, ctx, byCompletion, 1); !slices.Equal(got, want) {
		t.Fatalf("by completion %v, want %v", got, want)
	}
	edge := completedAt[want[0]]
	before := byCompletion
	before.CompletedBefore = &edge
	var older []int64
	for _, id := range want {
		if completedAt[id].Before(edge) {
			older = append(older, id)
		}
	}
	if got := walkTrees(t, s, ctx, before, 1); !slices.Equal(got, append([]int64{}, older...)) {
		t.Fatalf("completed before: %v, want %v", got, older)
	}
	if _, err := s.ListTreePage(ctx, db.TreeFilter{}, "garbage", 1); !isInvalid(err) {
		t.Fatalf("garbage cursor: %v", err)
	}
}
