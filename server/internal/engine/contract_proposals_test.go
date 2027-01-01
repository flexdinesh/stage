package engine_test

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Use each adapter's native read protocol, not an approval stream or the
// isolated launcher. A prior observation must not hide a finished session.
func TestSecretProposalSessions(t *testing.T) {
	check := func(t *testing.T, svc *engine.Engine, task db.Task, finish func(string)) {
		t.Helper()
		ctx := t.Context()
		run, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err != nil || run.Session == nil {
			t.Fatal("launch", err)
		}
		ref := *run.Session
		checkProposalSession(t, svc, ref, true)
		finish(ref.ExternalSessionID)
		checkProposalSession(t, svc, ref, false)
	}
	t.Run("codex", func(t *testing.T) {
		_, srv, svc, task := codexSetup(t, placement{}, t.TempDir())
		check(t, svc, task, func(id string) { srv.Finish(id, "completed", "done") })
	})
	t.Run("claude", func(t *testing.T) {
		f := claudetest.New(t)
		_, svc, task, _ := claudeSetup(t, placement{}, f)
		check(t, svc, task, func(id string) { f.SetState(id, "done", "idle", "") })
	})
}

func checkProposalSession(t *testing.T, svc *engine.Engine, ref execution.SessionRef, want bool) {
	t.Helper()
	ctx := t.Context()
	if _, ok := svc.Connections.ProposalSession(ctx, db.LocalMachine, ref); ok != want {
		t.Fatalf("proposal support = %t, want %t", ok, want)
	}
	if _, ok := svc.Connections.ProposalSession(ctx, remoteMachine, ref); ok {
		t.Fatal("local proposal crossed machine boundary")
	}
}
