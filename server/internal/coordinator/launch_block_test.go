package coordinator_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/release"
)

// Blocked automatic starts (docs/execution.md): a launch that fails before
// its claim leaves the task in backlog with the reason and backs off.

// blockedRelease is a released dependent of e.task with config, and a
// release runner whose clock the test moves.
func (e *authEnv) blockedRelease(t *testing.T, config execution.Config) (db.Task, *release.Runner, *time.Time) {
	t.Helper()
	ctx := t.Context()
	follow, err := e.store.CreateTask(ctx, db.NewTask{ProjectID: e.task.ProjectID, ConnectionID: e.conn, BindingID: e.task.BindingID,
		Title: "follow-up", Prompt: "p", ExecutionConfig: &config, Needs: []int64{e.task.ID}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.store.CompletionPreview(ctx, e.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ChangeAcceptance(ctx, e.task.ID, db.AcceptanceRequest{RequestID: "accept", Revision: p.Revision, EvidenceVersion: p.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r := release.NewRunner(e.store, e.eng.Coordinator, nil)
	r.Now = func() time.Time { return now }
	return follow, r, &now
}

func reconciled(t *testing.T, r interface{ Reconcile(context.Context) error }) {
	t.Helper()
	if err := r.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (e *authEnv) blockEvents(t *testing.T, id int64) (n int) {
	t.Helper()
	events, err := e.store.TaskEvents(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if strings.HasPrefix(ev.Detail, "Automatic start blocked: ") {
			n++
		}
	}
	return n
}

func wantBlock(t *testing.T, task db.Task, code string) db.LaunchBlock {
	t.Helper()
	if b := task.LaunchBlock; task.State == db.StateBacklog && task.LaunchAttempt == 0 && b != nil && b.Code == code && b.Reason != "" {
		return *b
	}
	t.Fatalf("task #%d %s attempt %d, block %+v; want backlog blocked by %s", task.ID, task.State, task.LaunchAttempt, task.LaunchBlock, code)
	return db.LaunchBlock{}
}

// A dependent whose model is gone is blocked once, tried on its backoff
// (also by a restarted runner) and launches as soon as its config is fixed.
func TestReleaseBlocksInvalidConfigUntilEdited(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	follow, r, now := e.blockedRelease(t, execution.Config{Model: "retired-model"})
	for range 3 {
		reconciled(t, r)
	}
	b := wantBlock(t, e.getTask(t, follow.ID), db.BlockInvalidConfig)
	if n := e.fake.n("Features"); n != 1 || b.RetryAt == nil {
		t.Fatalf("%d tries in three passes, want 1 (block %+v)", n, b)
	}
	restarted := release.NewRunner(e.store, e.eng.Coordinator, nil)
	restarted.Now = r.Now
	reconciled(t, restarted)
	if n := e.fake.n("Features"); n != 1 {
		t.Fatalf("a restart retried early: %d tries", n)
	}
	*now = *b.RetryAt
	reconciled(t, restarted)
	again := wantBlock(t, e.getTask(t, follow.ID), db.BlockInvalidConfig)
	if n := e.fake.n("Features"); n != 2 || !again.Since.Equal(b.Since) || !again.RetryAt.After(*b.RetryAt) {
		t.Fatalf("%d tries, block %+v after %+v; want a second try and a later retry", n, again, b)
	}
	if n := e.blockEvents(t, follow.ID); n != 1 {
		t.Fatalf("%d block events, want 1", n)
	}

	if _, err := e.store.UpdateTask(t.Context(), follow.ID, db.TaskPatch{ExecutionConfig: db.Optional[execution.Config]{Set: true}}); err != nil {
		t.Fatal(err)
	}
	reconciled(t, restarted)
	if task := e.getTask(t, follow.ID); task.LaunchAttempt != 1 || task.LaunchBlock != nil || e.fake.effectCount() != 1 {
		t.Fatalf("fixed task %s attempt %d, block %+v, %d effects; want launched", task.State, task.LaunchAttempt, task.LaunchBlock, e.fake.effectCount())
	}
}

// An outage recovers by itself on the first pass that finds the connection
// answering, without waiting out the backoff.
func TestReleaseRecoversFromOutage(t *testing.T) {
	e := newAuthEnv(t, authKind, false, false)
	follow, r, _ := e.blockedRelease(t, execution.Config{})
	e.fake.down.Store(true)
	reconciled(t, r)
	reconciled(t, r)
	wantBlock(t, e.getTask(t, follow.ID), db.BlockConnectionUnavailable)
	e.fake.down.Store(false)
	reconciled(t, r)
	if task := e.getTask(t, follow.ID); task.LaunchAttempt != 1 || task.LaunchBlock != nil {
		t.Fatalf("task %s attempt %d, block %+v; want launched", task.State, task.LaunchAttempt, task.LaunchBlock)
	}
	if n := e.blockEvents(t, follow.ID); n != 1 {
		t.Fatalf("%d block events, want 1", n)
	}
}

// A scheduled run someone has to repair is held at once; a failed read is
// retried and held only once it is an hour old. Neither starts by surprise.
func TestScheduleHoldsOrRetriesBlockedRun(t *testing.T) {
	for name, tc := range map[string]struct {
		config execution.Config
		broken bool // reading the harness's settings fails
		code   string
	}{
		"invalid config is held":       {config: execution.Config{Model: "retired-model"}, code: db.BlockInvalidConfig},
		"failed settings read retries": {broken: true, code: db.BlockHarnessError},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAuthEnv(t, authKind, false, false)
			e.fake.failFeatures.Store(tc.broken)
			if _, err := e.store.RefreshWorkspaces(t.Context(), e.conn, []execution.WorkspaceInfo{{ID: authProject, Title: "Repo", WorkspaceRoot: authRoot}}); err != nil {
				t.Fatal(err)
			}
			sc, err := e.store.CreateSchedule(t.Context(), db.NewSchedule{ProjectID: e.task.ProjectID, ConnectionID: e.conn, BindingID: e.task.BindingID,
				Title: "Nightly", Prompt: "p", Cron: "0 0 1 1 *", Tz: "UTC", ExecutionConfig: &tc.config})
			if err != nil {
				t.Fatal(err)
			}
			at := sc.NextRunAt.Add(time.Second)
			reconciled(t, e.scheduleRunner(at))
			b := wantBlock(t, e.spawned(t, sc.ID), tc.code)
			if tc.broken {
				if b.RetryAt == nil {
					t.Fatalf("block %+v, want a retry", b)
				}
				reconciled(t, e.scheduleRunner(at.Add(time.Hour)))
				b = wantBlock(t, e.spawned(t, sc.ID), tc.code)
			}
			if b.RetryAt != nil {
				t.Fatalf("block %+v, want held", b)
			}
			// Repaired later: a held run still waits for a person.
			e.fake.failFeatures.Store(false)
			reconciled(t, e.scheduleRunner(at.Add(2*time.Hour)))
			if n := e.fake.effectCount(); n != 0 {
				t.Fatalf("held run launched: %d effects", n)
			}
		})
	}
}
