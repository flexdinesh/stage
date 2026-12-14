package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Scoped evidence (ADR 0033 "Evidence", docs/storage.md "Scoped evidence",
// #897): journals, images, accepted results and handoffs follow the
// visibility of the task or tree they belong to, on Alice's private tree
// against Carol (same team), Bob (both teams), guessed IDs and legacy rows.

func init() {
	register("ScopedEvidenceJournal", caseScopedEvidenceJournal)
	register("ScopedEvidenceAttachments", caseScopedEvidenceAttachments)
	register("ScopedEvidenceHandoffs", caseScopedEvidenceHandoffs)
}

func wantInvalid(t *testing.T, label string, err error) {
	t.Helper()
	var invalid *db.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("%s: got %v, want invalid", label, err)
	}
}

func setScope(t *testing.T, e store.Engine, kind store.WorkKind, id int64, v store.Visibility, owner *int64) {
	t.Helper()
	mustScopes(t, e, func(r store.TeamScopes) error { return r.SetWorkScope(t.Context(), kind, id, v, owner) })
}

func caseScopedEvidenceJournal(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol, bobBlue := as(w.red, w.alice), as(w.red, w.carol), as(w.blue, w.bob)
	a := w.task(t, alice, "a secret", db.VisibilityPrivate)
	b := w.task(t, alice, "b secret", db.VisibilityPrivate)
	team := w.task(t, carol, "team", "")
	private, err := s.CreateTree(alice, db.NewTree{Title: "Private", Visibility: db.VisibilityPrivate,
		Tasks: []db.TreeMember{{TaskID: a.ID}, {TaskID: b.ID, Needs: []int64{a.ID}}}})
	if err != nil {
		t.Fatal(err)
	}
	note := func(ctx context.Context, o db.JournalOwner, in db.AppendNoteInput) (db.JournalEntry, error) {
		if in.Text == "" {
			in.Text = "note"
		}
		return s.AppendNote(ctx, o, in)
	}
	onA := db.JournalOwner{TaskID: &a.ID}
	first, err := note(alice, onA, db.AppendNoteInput{RequestID: "a-1", Text: "alpha secret"})
	if err != nil {
		t.Fatal(err)
	}
	// Writes: authorized before replay or any session identity.
	_, err = note(carol, onA, db.AppendNoteInput{RequestID: "a-1", Text: "alpha secret"})
	wantNotFound(t, "carol replays alice's request", err)
	_, err = note(carol, onA, db.AppendNoteInput{RequestID: "c-1", SourceSession: &db.SessionRef{ConnectionID: 1, ExternalSessionID: "probe"}})
	wantNotFound(t, "carol writes on a private task", err)
	_, err = note(bobBlue, db.JournalOwner{TaskID: &team.ID}, db.AppendNoteInput{RequestID: "b-1"})
	wantNotFound(t, "Red team task from Blue", err)
	// Source references: never wider than their source's audience.
	_, err = note(alice, db.JournalOwner{TaskID: &team.ID}, db.AppendNoteInput{RequestID: "a-2", SourceTaskID: &a.ID})
	wantConflict(t, err, "narrower audience")
	if _, err := note(alice, onA, db.AppendNoteInput{RequestID: "a-3", SourceTaskID: &team.ID}); err != nil {
		t.Fatalf("private note cites team work: %v", err)
	}
	_, err = note(carol, db.JournalOwner{TaskID: &team.ID}, db.AppendNoteInput{RequestID: "c-2", SourceTaskID: &a.ID})
	wantNotFound(t, "carol cites a private task", err)
	// An authorized exact retry survives a move; a new note rechecks membership.
	onTree := db.JournalOwner{TreeID: &private.ID}
	cited, err := note(alice, onTree, db.AppendNoteInput{RequestID: "a-4", SourceTaskID: &b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveFromTree(alice, private.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if again, err := note(alice, onTree, db.AppendNoteInput{RequestID: "a-4", SourceTaskID: &b.ID}); err != nil || again.ID != cited.ID {
		t.Fatalf("exact retry after a move = %d %v, want %d", again.ID, err, cited.ID)
	}
	_, err = note(alice, onTree, db.AppendNoteInput{RequestID: "a-5", SourceTaskID: &b.ID})
	wantConflict(t, err, "no longer a member")

	// Reads.
	for label, ctx := range map[string]context.Context{"carol": carol, "bob in Red": as(w.red, w.bob), "bob in Blue": bobBlue} {
		_, err := s.GetJournalEntry(ctx, first.ID)
		wantNotFound(t, label+" gets a private entry", err)
		_, err = s.ReadJournal(ctx, onA, db.JournalQuery{})
		wantNotFound(t, label+" reads a private task journal", err)
		_, err = s.ReadJournal(ctx, onTree, db.JournalQuery{})
		wantNotFound(t, label+" reads a private tree journal", err)
	}
	_, err = s.GetJournalEntry(as(w.red, w.nora), first.ID)
	wantNoScope(t, "outsider", err)
	if got, err := s.GetJournalEntry(alice, first.ID); err != nil || got.Text != "alpha secret" {
		t.Fatalf("owner entry = %q %v", got.Text, err)
	}

	// Historical tree events about work now hidden: filtered before search
	// and paging. A legacy Team tree had member x, which left and became
	// private (a pre-Teams row reconciled later).
	bg := context.Background()
	m, err := s.CreateTask(bg, db.NewTask{ProjectID: w.redProject, Title: "member", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	x, err := s.CreateTask(bg, db.NewTask{ProjectID: w.redProject, Title: "hidden zeta", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := s.CreateTree(bg, db.NewTree{Title: "Legacy", Tasks: []db.TreeMember{{TaskID: m.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddToTree(bg, legacy.ID, x.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveFromTree(bg, legacy.ID, x.ID); err != nil {
		t.Fatal(err)
	}
	setScope(t, w.e, store.WorkTask, x.ID, store.VisibilityPrivate, &w.alice)
	onLegacy := db.JournalOwner{TreeID: &legacy.ID}
	events := func(ctx context.Context, q db.JournalQuery) []db.JournalEntry {
		t.Helper()
		q.Kind = "all"
		page, err := s.ReadJournal(ctx, onLegacy, q)
		if err != nil {
			t.Fatal(err)
		}
		return page.Entries
	}
	cites := func(entries []db.JournalEntry, id int64) (db.JournalEntry, bool) {
		for _, e := range entries {
			if e.SourceTaskID != nil && *e.SourceTaskID == id || e.TaskID != nil && *e.TaskID == id {
				return e, true
			}
		}
		return db.JournalEntry{}, false
	}
	moved, ok := cites(events(alice, db.JournalQuery{Limit: 100}), x.ID)
	if !ok {
		t.Fatal("alice misses the moved events")
	}
	if _, ok := cites(events(carol, db.JournalQuery{Limit: 100}), x.ID); ok {
		t.Fatal("carol reads events of a hidden task")
	}
	if got := events(carol, db.JournalQuery{Limit: 100, Q: "zeta"}); len(got) != 0 {
		t.Fatalf("carol finds the hidden title: %d entries", len(got))
	}
	if got := events(legacyCtx(), db.JournalQuery{Limit: 100, Q: "zeta"}); len(got) == 0 {
		t.Fatal("legacy reads lost the history")
	}
	_, err = s.GetJournalEntry(carol, moved.ID)
	wantNotFound(t, "carol gets a hidden task's tree event", err)
	if _, err := s.GetJournalEntry(alice, moved.ID); err != nil {
		t.Fatalf("alice gets the event: %v", err)
	}
	// Paging: a cursor is bound to the viewer it was issued for.
	page, err := s.ReadJournal(alice, onLegacy, db.JournalQuery{Kind: "all", Limit: 1})
	if err != nil || page.NextCursor == nil {
		t.Fatalf("alice's first page: %v", err)
	}
	_, err = s.ReadJournal(carol, onLegacy, db.JournalQuery{Kind: "all", Limit: 1, Cursor: *page.NextCursor})
	wantInvalid(t, "carol reuses alice's cursor", err)
	// A deleted task's tree history stays.
	if err := s.DeleteTask(alice, x.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := cites(events(carol, db.JournalQuery{Limit: 100}), x.ID); !ok {
		t.Fatal("a deleted member's tree history disappeared")
	}
	// Journal text is never rewritten.
	if got, err := s.GetJournalEntry(alice, first.ID); err != nil || got.Text != first.Text || !got.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("entry changed: %+v %v", got, err)
	}
}

func legacyCtx() context.Context { return context.Background() }

func caseScopedEvidenceAttachments(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol := as(w.red, w.alice), as(w.red, w.carol)
	png := []byte("\x89PNG\r\n\x1a\nalice-secret-bytes")
	upload := func(ctx context.Context) db.Attachment {
		t.Helper()
		a, err := s.CreateAttachment(ctx, "secret.png", "image/png", png)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	staged := upload(alice)
	if got, err := s.GetAttachment(alice, staged.ID); err != nil || string(got.Data) != string(png) {
		t.Fatalf("uploader reads her staged image: %v", err)
	}
	for label, ctx := range map[string]context.Context{"carol": carol, "bob in Red": as(w.red, w.bob), "bob in Blue": as(w.blue, w.bob), "machine agent": as(w.red, 0)} {
		got, err := s.GetAttachment(ctx, staged.ID)
		wantNotFound(t, label+" reads alice's staged image", err)
		if got.MimeType != "" || got.SizeBytes != 0 || len(got.Data) != 0 {
			t.Fatalf("%s: refusal carried %+v", label, got.Attachment)
		}
		wantNotFound(t, label+" deletes it", s.DeleteAttachment(ctx, staged.ID))
	}
	_, err := s.CreateAttachment(as(w.red, 0), "m.png", "image/png", png)
	wantInvalid(t, "machine agent upload", err)

	// A mixed batch is refused whole: nothing is attached.
	mine := upload(carol)
	_, err = s.CreateTask(carol, db.NewTask{ProjectID: w.redProject, Title: "x", Prompt: "p", AttachmentIDs: []int64{mine.ID, staged.ID}})
	wantInvalid(t, "carol attaches alice's upload", err)
	if _, err := s.StagedAttachments(carol, []int64{mine.ID}); err != nil {
		t.Fatalf("carol's own upload left staged: %v", err)
	}
	_, err = s.StagedAttachments(carol, []int64{mine.ID, staged.ID})
	wantInvalid(t, "carol loads alice's upload for a follow-up", err)
	wantInvalid(t, "carol deletes alice's staged upload as sent", s.DeleteStagedAttachments(carol, []int64{staged.ID}))

	// Attached: the image follows its task.
	task, err := s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "with image", Prompt: "p", Visibility: db.VisibilityPrivate, AttachmentIDs: []int64{staged.ID}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.GetAttachment(carol, staged.ID)
	wantNotFound(t, "carol reads a private task's image", err)
	_, err = s.TaskAttachments(carol, task.ID)
	wantNotFound(t, "carol lists a private task's images", err)
	if _, err := s.GetAttachment(alice, staged.ID); err != nil {
		t.Fatalf("owner reads her task's image: %v", err)
	}
	// Duplicating copies the images into the copy's (same) scope.
	dup, err := s.DuplicateTask(alice, task.ID)
	if err != nil || len(dup.Attachments) != 1 {
		t.Fatalf("duplicate = %d images %v", len(dup.Attachments), err)
	}
	_, err = s.GetAttachment(carol, dup.Attachments[0].ID)
	wantNotFound(t, "carol reads the copy", err)
	// Schedule images (no task state) follow the schedule.
	sImage := upload(alice)
	sc, err := s.CreateSchedule(alice, db.NewSchedule{ProjectID: w.redProject, Title: "s", Prompt: "p", Cron: "*/5 * * * *", Tz: "UTC",
		RunBy: db.RunByAgent, Visibility: db.VisibilityPrivate, AttachmentIDs: []int64{sImage.ID}})
	if err != nil {
		t.Fatal(err)
	}
	_ = sc
	_, err = s.GetAttachment(carol, sImage.ID)
	wantNotFound(t, "carol reads a private schedule's image", err)
	wantNotFound(t, "carol deletes a private schedule's image", s.DeleteAttachment(carol, sImage.ID))

	// Unattributed (legacy) staged uploads are no one's on Teams.
	legacy, err := s.CreateAttachment(context.Background(), "old.png", "image/png", png)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.GetAttachment(alice, legacy.ID)
	wantNotFound(t, "legacy staged upload on Teams", err)
	_, err = s.CreateTask(alice, db.NewTask{ProjectID: w.redProject, Title: "x", Prompt: "p", AttachmentIDs: []int64{legacy.ID}})
	wantInvalid(t, "attach a legacy staged upload on Teams", err)
	if _, err := s.GetAttachment(context.Background(), legacy.ID); err != nil {
		t.Fatalf("legacy read: %v", err)
	}

	// After removal, the uploader's own staged image is closed too.
	again := upload(alice)
	putMembership(t, s, w.red, w.alice, store.TeamMember, store.MembershipRemoved)
	got, err := s.GetAttachment(alice, again.ID)
	wantNoScope(t, "removed uploader", err)
	if got.MimeType != "" || len(got.Data) != 0 {
		t.Fatalf("removed uploader's refusal carried %+v", got.Attachment)
	}
}

func caseScopedEvidenceHandoffs(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	alice, carol := as(w.red, w.alice), as(w.red, w.carol)
	bg := context.Background()

	// A valid same-owner private handoff and its Team equivalent.
	pa := w.task(t, alice, "private source", db.VisibilityPrivate)
	pb := w.task(t, alice, "private dependent", db.VisibilityPrivate, func(in *db.NewTask) { in.Needs = []int64{pa.ID} })
	ta := w.task(t, carol, "team source", "")
	tb := w.task(t, carol, "team dependent", "", func(in *db.NewTask) { in.Needs = []int64{ta.ID} })
	acceptTask(t, s, alice, pa.ID)
	acceptTask(t, s, carol, ta.ID)
	for label, c := range map[string]struct {
		ctx       context.Context
		dependent int64
	}{"alice private": {alice, pb.ID}, "alice team": {alice, tb.ID}, "carol team": {carol, tb.ID}, "background private": {bg, pb.ID}} {
		got, err := s.NeedAcceptances(c.ctx, c.dependent)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s need acceptances = %d %v", label, len(got), err)
		}
	}
	_, err := s.NeedAcceptances(carol, pb.ID)
	wantNotFound(t, "carol reads a private dependent's brief", err)
	_, err = s.Acceptances(carol, pa.ID)
	wantNotFound(t, "carol reads a private result", err)
	if err := s.RecordHandoff(bg, pb.ID, db.Handoff{Attempt: 1, Status: db.HandoffSent, SourceTaskID: &pa.ID, SourceTitle: pa.Title, Text: "block"}); err != nil {
		t.Fatalf("same-owner handoff: %v", err)
	}
	if got, err := s.LaunchHandoffs(bg, pb.ID, 1); err != nil || len(got) != 1 || got[0].Text != "block" {
		t.Fatalf("same-owner launch handoffs = %v %v", got, err)
	}
	_, err = s.GetHandoffs(carol, pb.ID, 1)
	wantNotFound(t, "carol reads private handoffs", err)

	// Conflicting fan-in: a legacy Team dependent whose need became private
	// (a pre-Teams row reconciled later). Briefs and launches abort before
	// anything is composed, naming no source.
	src, err := s.CreateTask(bg, db.NewTask{ProjectID: w.redProject, Title: "secret fan-in source", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	dep, err := s.CreateTask(bg, db.NewTask{ProjectID: w.redProject, Title: "dependent", Prompt: "p", Needs: []int64{src.ID}})
	if err != nil {
		t.Fatal(err)
	}
	acceptTask(t, s, bg, src.ID)
	if err := s.RecordHandoff(bg, dep.ID, db.Handoff{Attempt: 1, Status: db.HandoffSent, SourceTaskID: &src.ID, SourceTitle: src.Title, Text: "cached"}); err != nil {
		t.Fatal(err)
	}
	setScope(t, w.e, store.WorkTask, src.ID, store.VisibilityPrivate, &w.alice)
	for label, ctx := range map[string]context.Context{"background": bg, "alice": alice, "carol": carol} {
		_, err := s.NeedAcceptances(ctx, dep.ID)
		wantConflict(t, err, "outside this task's audience")
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "#") {
			t.Fatalf("%s: conflict names its source: %v", label, err)
		}
		_, err = s.LaunchHandoffs(ctx, dep.ID, 1)
		wantConflict(t, err, "outside this task's audience")
		if got, err := s.GetHandoffs(ctx, dep.ID, 1); err != nil || len(got) != 0 {
			t.Fatalf("%s display handoffs = %v %v", label, got, err)
		}
	}
	err = s.RecordHandoff(bg, dep.ID, db.Handoff{Attempt: 2, Status: db.HandoffSent, SourceTaskID: &src.ID, Text: "new"})
	wantConflict(t, err, "outside this task's audience")

	// A historical acceptance: the projection never carries its session URL
	// or raw local path, even with no harness behind it; the stored snapshot
	// stays byte for byte.
	hist := w.task(t, alice, "historical", db.VisibilityPrivate)
	link, path, reply, reporterURL := "http://127.0.0.1:3773/thread/secret-session", "/home/alice/worktrees/secret", "observed secret reply", "https://harness.example/secret-run"
	evidence := store.AcceptedEvidence{
		Session: &store.SessionRef{ConnectionID: 999, ExternalSessionID: "gone-session"}, TaskID: hist.ID, Title: hist.Title, ProjectID: w.redProject,
		ExternalSessionID: &[]string{"gone-session"}[0], SessionLink: &link, WorktreePath: &path, Reply: &reply,
		Branch: &[]string{"feat/x"}[0], Reporter: &store.Reporter{Label: "agent", Harness: "codex", URL: reporterURL},
	}
	var acceptance int64
	if err := w.e.Write(bg, func(tx store.Tx) error {
		var err error
		if acceptance, err = tx.Acceptances().Insert(bg, hist.ID, "user", evidence, "", nil, store.Attribution{}); err != nil {
			return err
		}
		return tx.Acceptances().SetCurrent(bg, hist.ID, 1, &acceptance)
	}); err != nil {
		t.Fatal(err)
	}
	var projected db.ResultEvidence
	if err := s.ScopedEvidence(alice, db.WorkTask, hist.ID, func(e db.ScopedEvidence) error {
		a, err := e.Current(alice)
		if err != nil || a == nil {
			t.Fatalf("current = %v %v", a, err)
		}
		projected = db.ProjectResult(*a)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(projected)
	for _, leak := range []string{link, path, reply, reporterURL, "gone-session", "secret"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("projection leaks %q: %s", leak, raw)
		}
	}
	// #901: an observed reply, the branch and the reporter are not shared;
	// with nothing reported the result is absent, not invented.
	if projected.Result != nil || strings.Contains(string(raw), "feat/x") || strings.Contains(string(raw), "codex") || projected.Title != hist.Title {
		t.Fatalf("projection = %s", raw)
	}
	err = s.ScopedEvidence(carol, db.WorkTask, hist.ID, func(db.ScopedEvidence) error { return nil })
	wantNotFound(t, "carol opens private evidence", err)
	list, err := s.Acceptances(alice, hist.ID)
	if err != nil || len(list) != 1 || list[0].Evidence.SessionLink == nil || *list[0].Evidence.SessionLink != link || *list[0].Evidence.WorktreePath != path {
		t.Fatalf("stored snapshot changed: %+v %v", list, err)
	}
}
