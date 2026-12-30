package storetest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// Notes (ADR 0043, docs/storage.md "Notes"): markdown for a project, a task or
// neither. A write that would overwrite newer text is refused, and a note is
// its team's or its private owner's.
func init() {
	register("NoteLifecycle", caseNoteLifecycle)
	register("NoteText", caseNoteText)
	register("NoteTask", caseNoteTask)
	register("NoteVisibility", caseNoteVisibility)
	register("ConcurrentNoteAppend", caseConcurrentNoteAppend)
}

func mustNote(t *testing.T, s *db.Store, ctx context.Context, in db.NewNote) db.Note {
	t.Helper()
	n, err := s.CreateNote(ctx, in)
	if err != nil {
		t.Fatalf("create note %q: %v", in.Title, err)
	}
	return n
}

func noteIDs(t *testing.T, s *db.Store, ctx context.Context, f db.NoteFilter) []int64 {
	t.Helper()
	ns, err := s.ListNotes(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, n := range ns {
		ids = append(ids, n.ID)
	}
	return ids
}

func wantNoteChanged(t *testing.T, label string, err error) {
	t.Helper()
	if conflictCode(err) != db.CodeNoteChanged {
		t.Fatalf("%s: got %v, want note_changed", label, err)
	}
}

func caseNoteLifecycle(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "app")
	loose := mustNote(t, s, ctx, db.NewNote{Title: "  Loose \n idea "})
	if loose.Title != "Loose idea" || loose.ProjectID != nil || loose.TaskID != nil || loose.Items == nil || loose.ArchivedAt != nil ||
		loose.Revision != 1 || loose.UpdatedBy != db.ByUser {
		t.Fatalf("loose note %+v", loose)
	}
	n := mustNote(t, s, asAgent(ctx, nil), db.NewNote{Title: "Ship 100%", Body: "Why\r\n\r\n- [ ] one\n- [x] two\n", ProjectID: &p.ID})
	if n.ProjectTitle == nil || *n.ProjectTitle != p.Title || n.Body != "Why\n\n- [ ] one\n- [x] two" || n.UpdatedBy != db.ByAgent ||
		len(n.Items) != 2 || n.Items[0].Line != 3 || n.Items[0].Text != "one" || !n.Items[1].Done || n.Unticked != 1 {
		t.Fatalf("project note %+v", n)
	}
	for label, in := range map[string]db.NewNote{
		"empty title":     {Title: " "},
		"long title":      {Title: strings.Repeat("x", 501)},
		"long body":       {Title: "x", Body: strings.Repeat("x", 64*1024+1)},
		"unknown project": {Title: "x", ProjectID: new(int64(99999))},
		"unknown task":    {Title: "x", TaskID: new(int64(99999))},
	} {
		if _, err := s.CreateNote(ctx, in); !isInvalid(err) {
			t.Errorf("%s: %v", label, err)
		}
	}

	// Pinning and archiving count no revision and keep the edit time.
	if got, err := s.UpdateNote(ctx, loose.ID, db.NotePatch{Pinned: some(true)}); err != nil || !got.Pinned || got.Revision != 1 || !got.UpdatedAt.Equal(loose.UpdatedAt) {
		t.Fatalf("pin %+v, %v", got, err)
	}
	for label, c := range map[string]struct {
		f    db.NoteFilter
		want []int64
	}{
		"open, pinned first": {db.NoteFilter{}, []int64{loose.ID, n.ID}},
		"project":            {db.NoteFilter{ProjectID: &p.ID}, []int64{n.ID}},
		"unticked":           {db.NoteFilter{Unticked: true}, []int64{n.ID}},
		"text in the body":   {db.NoteFilter{Query: "] ONE"}, []int64{n.ID}},
		"literal title text": {db.NoteFilter{Query: "100%"}, []int64{n.ID}},
		"no match":           {db.NoteFilter{Query: "10_%"}, []int64{}},
		"archived":           {db.NoteFilter{Status: db.NotesArchived}, []int64{}},
	} {
		if got := noteIDs(t, s, ctx, c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s lists %v, want %v", label, got, c.want)
		}
	}
	archived, err := s.UpdateNote(ctx, n.ID, db.NotePatch{Archived: some(true)})
	if err != nil || archived.ArchivedAt == nil || archived.Revision != 1 {
		t.Fatalf("archive %+v, %v", archived, err)
	}
	if again, err := s.UpdateNote(ctx, n.ID, db.NotePatch{Archived: some(true)}); err != nil || !again.ArchivedAt.Equal(*archived.ArchivedAt) {
		t.Fatalf("archive replay %+v, %v", again, err)
	}
	if got := noteIDs(t, s, ctx, db.NoteFilter{}); !slices.Equal(got, []int64{loose.ID}) {
		t.Fatalf("open lists %v", got)
	}
	if got := noteIDs(t, s, ctx, db.NoteFilter{Status: db.NotesAll}); len(got) != 2 {
		t.Fatalf("all lists %v", got)
	}
	n, err = s.UpdateNote(ctx, n.ID, db.NotePatch{Archived: some(false), ProjectID: db.Optional[int64]{Set: true, Null: true}})
	if err != nil || n.ArchivedAt != nil || n.ProjectID != nil || n.ProjectTitle != nil || n.Revision != 2 || n.UpdatedBy != db.ByUser {
		t.Fatalf("restored %+v, %v", n, err)
	}
	if err := s.DeleteNote(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetNote(ctx, n.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted note: %v", err)
	}
}

func caseNoteText(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	agent := asAgent(ctx, nil)
	n := mustNote(t, s, ctx, db.NewNote{Title: "Steps", Body: "- [ ] one\n- [ ] two\n- [ ] three"})
	read := n.Revision

	n, err := s.TickNote(ctx, n.ID, db.NoteTick{Items: []int{1, 3}, Done: true, Revision: &read})
	if err != nil || n.Body != "- [x] one\n- [ ] two\n- [x] three" || n.Unticked != 1 || n.Revision != read+1 {
		t.Fatalf("tick %+v, %v", n, err)
	}
	if again, err := s.TickNote(agent, n.ID, db.NoteTick{Items: []int{1}, Done: true}); err != nil || again.Revision != n.Revision || again.UpdatedBy != db.ByUser {
		t.Fatalf("tick replay %+v, %v", again, err)
	}
	if _, err := s.TickNote(ctx, n.ID, db.NoteTick{Items: []int{4}, Done: true}); !isInvalid(err) {
		t.Fatalf("missing item: %v", err)
	}

	// Text read before the tick cannot replace it.
	_, err = s.UpdateNote(agent, n.ID, db.NotePatch{Body: some("mine"), Revision: &read})
	wantNoteChanged(t, "stale body", err)
	_, err = s.TickNote(agent, n.ID, db.NoteTick{Items: []int{2}, Done: true, Revision: &read})
	wantNoteChanged(t, "stale tick", err)
	for label, p := range map[string]db.NotePatch{
		"body without a revision": {Body: some("mine")},
		"body and append":         {Body: some("mine"), Append: "x", Revision: &n.Revision},
		"missing passage":         {Title: some("Changed"), Edits: []db.NoteEdit{{Old: "one", New: "1"}, {Old: "four", New: "4"}}},
		"passage found twice":     {Edits: []db.NoteEdit{{Old: "- [x]", New: "-"}}},
	} {
		if _, err := s.UpdateNote(agent, n.ID, p); !isInvalid(err) {
			t.Errorf("%s: %v", label, err)
		}
	}
	if got, err := s.GetNote(ctx, n.ID); err != nil || got.Body != n.Body || got.Title != "Steps" || got.Revision != n.Revision {
		t.Fatalf("refused writes changed %+v, %v", got, err)
	}

	n, err = s.UpdateNote(agent, n.ID, db.NotePatch{Edits: []db.NoteEdit{{Old: "two", New: "2"}, {Old: "- [x] three", New: "- [x] 3"}}, Append: "- [ ] 4"})
	if err != nil || n.Body != "- [x] one\n- [ ] 2\n- [x] 3\n- [ ] 4" || n.UpdatedBy != db.ByAgent || n.Revision != read+2 {
		t.Fatalf("edits %+v, %v", n, err)
	}
	if n, err = s.UpdateNote(ctx, n.ID, db.NotePatch{Body: some(""), Revision: &n.Revision}); err != nil || n.Body != "" || len(n.Items) != 0 {
		t.Fatalf("cleared %+v, %v", n, err)
	}
}

func caseNoteTask(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "app")
	task := mustTask(t, s, ctx, p.ID, "Task", nil)
	n := mustNote(t, s, ctx, db.NewNote{Title: "Do by hand", Body: "- [ ] dns", TaskID: &task.ID})
	if n.TaskID == nil || *n.TaskID != task.ID || *n.TaskTitle != "Task" || n.ProjectID == nil || *n.ProjectID != p.ID {
		t.Fatalf("task note %+v", n)
	}
	mustNote(t, s, ctx, db.NewNote{Title: "Other"})
	if got := noteIDs(t, s, ctx, db.NoteFilter{TaskID: &task.ID}); !slices.Equal(got, []int64{n.ID}) {
		t.Fatalf("task lists %v", got)
	}
	// The note outlives its task.
	if err := s.DeleteTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetNote(ctx, n.ID); err != nil || got.TaskID != nil || got.TaskTitle != nil || got.Body != n.Body {
		t.Fatalf("after the task: %+v, %v", got, err)
	}
}

func caseNoteVisibility(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol, blue := as(w.red, w.alice), as(w.red, w.carol), as(w.blue, w.bob)
	secret := mustNote(t, s, alice, db.NewNote{Title: "secret", Body: "- [ ] i", Visibility: db.VisibilityPrivate})
	shared := mustNote(t, s, carol, db.NewNote{Title: "shared", ProjectID: &w.redProject})
	if secret.OwnerID == nil || *secret.OwnerID != w.alice || shared.Visibility == nil || *shared.Visibility != db.VisibilityTeam || shared.OwnerID != nil {
		t.Fatalf("scopes %+v, %+v", secret.WorkScopeFields, shared.WorkScopeFields)
	}
	all := db.NoteFilter{Status: db.NotesAll}
	if got := noteIDs(t, s, alice, all); !has(got, secret.ID) || !has(got, shared.ID) {
		t.Fatalf("owner lists %v", got)
	}
	if got := noteIDs(t, s, carol, all); has(got, secret.ID) || !has(got, shared.ID) {
		t.Fatalf("teammate lists %v", got)
	}
	if got := noteIDs(t, s, blue, all); len(got) != 0 {
		t.Fatalf("other team lists %v", got)
	}
	for label, ctx := range map[string]context.Context{"teammate": carol, "other team": blue} {
		_, err := s.GetNote(ctx, secret.ID)
		wantNotFound(t, label+" reads private", err)
		_, err = s.UpdateNote(ctx, secret.ID, db.NotePatch{Append: "x"})
		wantNotFound(t, label+" edits private", err)
		_, err = s.TickNote(ctx, secret.ID, db.NoteTick{Items: []int{1}, Done: true})
		wantNotFound(t, label+" ticks private", err)
		wantNotFound(t, label+" deletes private", s.DeleteNote(ctx, secret.ID))
	}
	placeProject(t, w.e, w.blueProject, w.blue)
	// A teammate edits team notes; another team's project is unknown.
	if _, err := s.UpdateNote(alice, shared.ID, db.NotePatch{Title: some("ours")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateNote(alice, shared.ID, db.NotePatch{ProjectID: some(w.blueProject)}); err == nil {
		t.Fatal("moved into another team's project")
	}

	// A team note on a private task names it to its owner only.
	task, err := s.CreateTask(alice, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: w.redProject, Title: "hidden", Prompt: "p", Visibility: db.VisibilityPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateNote(carol, shared.ID, db.NotePatch{TaskID: some(task.ID)}); !isInvalid(err) {
		t.Fatalf("teammate links a private task: %v", err)
	}
	if n, err := s.UpdateNote(alice, shared.ID, db.NotePatch{TaskID: some(task.ID)}); err != nil || n.TaskTitle == nil || *n.TaskTitle != "hidden" {
		t.Fatalf("owner links %+v, %v", n, err)
	}
	if n, err := s.GetNote(carol, shared.ID); err != nil || n.TaskID != nil || n.TaskTitle != nil {
		t.Fatalf("teammate sees the private task: %+v, %v", n, err)
	}
	if got := noteIDs(t, s, carol, db.NoteFilter{TaskID: &task.ID}); len(got) != 0 {
		t.Fatalf("teammate filters by the private task: %v", got)
	}
	_, err = s.ListNotes(as(w.red, w.nora), all)
	wantNoScope(t, "non-member lists", err)
}

// Appends race: each lands, none overwrites another.
func caseConcurrentNoteAppend(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	n := mustNote(t, s, ctx, db.NewNote{Title: "race"})
	for _, err := range race(racers, func(int) error {
		_, err := s.UpdateNote(ctx, n.ID, db.NotePatch{Append: "- [ ] item"})
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if after, err := s.GetNote(ctx, n.ID); err != nil || len(after.Items) != racers || after.Revision != n.Revision+racers {
		t.Fatalf("%d items at revision %d, want %d: %v", len(after.Items), after.Revision, racers, err)
	}
}
