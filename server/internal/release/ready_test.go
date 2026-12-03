package release

import (
	"context"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// panicLauncher fails the test if a ready runner launches anything.
type panicLauncher struct{ t *testing.T }

func (l panicLauncher) LaunchTask(context.Context, int64) (db.Task, error) {
	l.t.Fatal("ready-only reconcile launched a task")
	return db.Task{}, nil
}

// A ready runner marks a released member with no harness ready and reports
// it, with no connection; a launching runner with Ready off reports nothing
// (ADR 0019).
func TestReadyRunnerMarksMembersWithoutConnection(t *testing.T) {
	s := db.NewStore(dbtest.Engine(t))
	ctx := t.Context()
	p, err := s.InsertProject(ctx, db.Project{Title: "P"})
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "root"})
	if err != nil {
		t.Fatal(err)
	}
	member, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, Title: "member", Needs: []int64{root.ID}})
	if err != nil {
		t.Fatal(err)
	}
	// A person completes the root (the tree is run by Stage, so an agent
	// would switch it to run by agent before claiming).
	preview, err := s.CompletionPreview(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeAcceptance(ctx, root.ID, db.AcceptanceRequest{RequestID: "r", Revision: preview.Revision, EvidenceVersion: preview.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}

	launching := NewRunner(s, panicLauncher{t}, nil)
	launching.Ready = false
	launching.OnReady = func(context.Context, int64) { t.Fatal("launching runner reported ready") }
	if err := launching.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var ready []int64
	r := NewReadyRunner(s, nil)
	r.OnReady = func(_ context.Context, id int64) { ready = append(ready, id) }
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ready) != 1 || ready[0] != member.ID {
		t.Fatalf("ready = %v, want [%d]", ready, member.ID)
	}
}
