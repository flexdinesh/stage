package storetest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Launch blocks (docs/execution.md "Blocked automatic starts").
func init() {
	register("LaunchBlockBackoffAndEvents", caseLaunchBlockBackoff)
	register("LaunchBlockEndsWithEligibility", caseLaunchBlockEnds)
	register("LaunchBlockAfterRejection", caseLaunchBlockRejected)
	register("LaunchBlockHoldsScheduledRun", caseLaunchBlockHolds)
	register("LaunchBlockRestrictedViewer", caseLaunchBlockRestricted)
}

func launchBlocked(task db.Task, code, reason string) *db.LaunchBlocked {
	return &db.LaunchBlocked{Code: code, Reason: reason, Task: task, Err: errors.New(reason)}
}

// blockEvents are the task's launch block events, oldest first.
func blockEvents(t *testing.T, s *db.Store, ctx context.Context, id int64) []string {
	t.Helper()
	events, err := s.TaskEvents(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range events {
		if strings.HasPrefix(e.Detail, "Automatic start blocked: ") {
			out = append(out, e.Detail)
		}
	}
	return out
}

// releasedMember is a dependent Stage would launch now, and its tree.
func releasedMember(t *testing.T, s *db.Store, ctx context.Context) db.Task {
	t.Helper()
	p := mustProject(t, s, ctx, "proj")
	root := mustTask(t, s, ctx, p.ID, "root", nil)
	member := mustTask(t, s, ctx, p.ID, "member", []int64{root.ID})
	acceptTask(t, s, ctx, root.ID)
	return getTask(t, s, ctx, member.ID)
}

// A blocked launch keeps the task in backlog with one row and one event per
// reason, retries at doubling intervals up to the cap, and an edit of what
// the launch reads makes it due at once.
func caseLaunchBlockBackoff(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	task := releasedMember(t, s, ctx)
	start := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	now := start
	block := func(code, reason string) *db.LaunchBlock {
		t.Helper()
		b, err := s.BlockLaunch(ctx, launchBlocked(task, code, reason), now)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	due := func(want bool) {
		t.Helper()
		ids, waiting, err := s.DueLaunches(ctx, []int64{task.ID}, now)
		if err != nil || (len(ids) == 1) != want || (len(waiting) == 1) == want {
			t.Fatalf("due at %v = %v waiting %+v %v, want due %v", now, ids, waiting, err, want)
		}
	}
	due(true)
	for i, wait := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute} {
		b := block(db.BlockInvalidConfig, "Unknown model")
		if b == nil || b.RetryAt == nil || !b.RetryAt.Equal(now.Add(wait)) || !b.Since.Equal(start) {
			t.Fatalf("failure %d at %v: %+v, want a retry after %v", i+1, now, b, wait)
		}
		now = b.RetryAt.Add(-time.Second)
		due(false)
		// A second failure inside the backoff does not extend it.
		if again := block(db.BlockInvalidConfig, "Unknown model"); again == nil || again.RetryAt == nil || !again.RetryAt.Equal(*b.RetryAt) {
			t.Fatalf("early failure moved the retry: %+v, want %v", again, b.RetryAt)
		}
		now = *b.RetryAt
		due(true)
	}
	got := getTask(t, s, ctx, task.ID)
	if b := got.LaunchBlock; got.State != db.StateBacklog || got.LastError != nil || b == nil || b.Code != db.BlockInvalidConfig || b.Reason != "Unknown model" || !b.Since.Equal(start) {
		t.Fatalf("blocked task = %+v (block %+v)", got, got.LaunchBlock)
	}
	if e := blockEvents(t, s, ctx, task.ID); len(e) != 1 {
		t.Fatalf("events after repeated failures = %q, want one", e)
	}
	block("operation_unavailable", "Launch unavailable")
	if e := blockEvents(t, s, ctx, task.ID); len(e) != 2 || e[1] != "Automatic start blocked: Launch unavailable. Stage will try again." {
		t.Fatalf("events after a new reason = %q", e)
	}
	due(false)

	edited, err := s.UpdateTask(ctx, task.ID, db.TaskPatch{ExecutionConfig: some(execution.Config{Model: "next"})})
	if err != nil || edited.LaunchBlock != nil {
		t.Fatalf("edited task = %+v %v, want no block", edited.LaunchBlock, err)
	}
	due(true)
	// A launch that read the task before the edit records nothing.
	if b := block(db.BlockInvalidConfig, "Unknown model"); b != nil {
		t.Fatalf("stale launch recorded %+v", b)
	}
	due(true)
}

// The block goes when Stage would no longer start the task, and with a
// launch claim, which it never refuses.
func caseLaunchBlockEnds(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	task := releasedMember(t, s, ctx)
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	block := func() {
		t.Helper()
		if b, err := s.BlockLaunch(ctx, launchBlocked(task, db.BlockInternal, "Broken"), now); err != nil || b == nil {
			t.Fatalf("block = %+v %v", b, err)
		}
	}
	runBy := func(v db.RunBy) *db.LaunchBlock {
		t.Helper()
		if _, err := s.UpdateTree(ctx, *task.TreeID, db.TreePatch{RunBy: some(v)}); err != nil {
			t.Fatal(err)
		}
		return getTask(t, s, ctx, task.ID).LaunchBlock
	}
	block()
	if b := runBy(db.RunByAgent); b != nil {
		t.Fatalf("a task run by an agent reads blocked: %+v", b)
	}
	if b, err := s.BlockLaunch(ctx, launchBlocked(task, db.BlockInternal, "Late"), now.Add(time.Hour)); err != nil || b != nil {
		t.Fatalf("recorded on a task Stage does not start: %+v %v", b, err)
	}
	if _, err := s.MarkReady(ctx); err != nil {
		t.Fatal(err)
	}
	if b := runBy(db.RunByStage); b != nil {
		t.Fatalf("an old block came back: %+v", b)
	}
	block()
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if b := getTask(t, s, ctx, task.ID).LaunchBlock; b != nil {
		t.Fatalf("a launched task reads blocked: %+v", b)
	}
	if b, err := s.BlockLaunch(ctx, launchBlocked(task, db.BlockInternal, "Late"), now); err != nil || b != nil {
		t.Fatalf("recorded on a launched task: %+v %v", b, err)
	}
}

// A refused automatic attempt blocks its task and continues the backoff of
// the tries before it, through the sweep while it was launching; a confirmed
// or manual launch ends the block.
func caseLaunchBlockRejected(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	task := releasedMember(t, s, ctx)
	claim := func(automatic bool) db.Attempt {
		t.Helper()
		r, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, BeginAttempt: true, RequireAuto: automatic, Automation: automatic})
		if err != nil || !r.Changed {
			t.Fatalf("claim = %+v %v", r, err)
		}
		if _, err := s.MarkReady(ctx); err != nil {
			t.Fatal(err)
		}
		a, err := s.Attempt(ctx, task.ID, r.Attempt)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	reject := func(a db.Attempt, wait time.Duration) {
		t.Helper()
		before := time.Now().Add(-time.Second)
		if err := s.RejectAttempt(ctx, a, "No."); err != nil {
			t.Fatal(err)
		}
		got := getTask(t, s, ctx, task.ID)
		b := got.LaunchBlock
		if got.State != db.StateBacklog || b == nil || b.Code != db.BlockLaunchRejected || b.Reason != "No." || b.RetryAt == nil ||
			b.RetryAt.Before(before.Add(wait)) || b.RetryAt.After(time.Now().Add(wait+time.Second)) {
			t.Fatalf("rejected task %s, block %+v, want a retry in %v", got.State, b, wait)
		}
	}
	// Two failed tries long ago: the next one is the third.
	past := time.Now().Add(-time.Hour)
	for range 2 {
		b, err := s.BlockLaunch(ctx, launchBlocked(task, db.BlockInternal, "Broken"), past)
		if err != nil || b == nil {
			t.Fatalf("block = %+v %v", b, err)
		}
		past = *b.RetryAt
	}
	reject(claim(true), 2*time.Minute)
	if e := blockEvents(t, s, ctx, task.ID); len(e) != 2 || e[1] != "Automatic start blocked: No. Stage will try again." {
		t.Fatalf("events = %q, want one per reason", e)
	}
	// A person's start begins again.
	reject(claim(false), 30*time.Second)
	claim(true)
	if b := getTask(t, s, ctx, task.ID).LaunchBlock; b != nil {
		t.Fatalf("a launching task reads blocked: %+v", b)
	}
}

// A held scheduled run keeps its block, with no retry, through an edit:
// only a start ends it.
func caseLaunchBlockHolds(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj")
	sc := mustSchedule(t, s, ctx, p.ID, "*/5 * * * *")
	now := sc.NextRunAt.Add(time.Second)
	res := mustFire(t, s, ctx, sc.ID, now)
	if res.TaskID == nil {
		t.Fatalf("fire = %+v", res)
	}
	task := getTask(t, s, ctx, *res.TaskID)
	if b, err := s.BlockLaunch(ctx, launchBlocked(task, db.BlockInternal, "Broken"), now); err != nil || b == nil || b.RetryAt == nil {
		t.Fatalf("block = %+v %v", b, err)
	}
	for range 2 {
		if err := s.HoldScheduled(ctx, launchBlocked(task, db.BlockInternal, "Broken"), now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	held := func() {
		t.Helper()
		got := getTask(t, s, ctx, task.ID)
		if b := got.LaunchBlock; b == nil || b.RetryAt != nil || !b.Since.Equal(now) || got.LastError == nil || *got.LastError != "Broken" {
			t.Fatalf("held task = %+v (block %+v)", got, b)
		}
	}
	held()
	if e := blockEvents(t, s, ctx, task.ID); len(e) != 2 || !strings.HasSuffix(e[1], "Start it manually after repairing it.") {
		t.Fatalf("events = %q, want blocked then held", e)
	}
	if _, err := s.UpdateTask(ctx, task.ID, db.TaskPatch{Prompt: some("changed")}); err != nil {
		t.Fatal(err)
	}
	held()
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if b := getTask(t, s, ctx, task.ID).LaunchBlock; b != nil {
		t.Fatalf("a started run reads blocked: %+v", b)
	}
}

// On a shared server a viewer who may not use the task's destination reads
// that it is blocked, not why; the task event names no reason either.
func caseLaunchBlockRestricted(t *testing.T, open Factory) {
	const secret = "/src/repo is gone from laptop"
	w := newStartWorld(t, open)
	dave, erin := w.by(w.dave), w.by(w.erin)
	create := func(title string) db.Task {
		t.Helper()
		task, err := w.s.CreateTask(dave, db.NewTask{ProjectID: w.project, ConnectionID: w.laptopConn,
			WorkspaceID: db.WorkspaceID(w.laptopConn, "repo", "/src/repo"), Title: title, Prompt: "p"})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	up, follow := create("upstream"), create("follow-up")
	if _, err := w.s.CreateTree(dave, db.NewTree{Title: "plan", Tasks: []db.TreeMember{{TaskID: up.ID}, {TaskID: follow.ID, Needs: []int64{up.ID}}}}); err != nil {
		t.Fatal(err)
	}
	acceptTask(t, w.s, dave, up.ID)
	task := getTask(t, w.s, context.Background(), follow.ID)
	if b, err := w.s.BlockLaunch(context.Background(), launchBlocked(task, "destination_unavailable", secret), time.Now()); err != nil || b == nil {
		t.Fatalf("block = %+v %v", b, err)
	}
	if b := getTask(t, w.s, dave, follow.ID).LaunchBlock; b == nil || b.Reason != secret {
		t.Fatalf("dave reads %+v, want the reason", b)
	}
	if b := getTask(t, w.s, erin, follow.ID).LaunchBlock; b == nil || b.Code != db.BlockRestricted || strings.Contains(b.Reason, secret) || b.RetryAt == nil {
		t.Fatalf("erin reads %+v, want it restricted", b)
	}
	if e := blockEvents(t, w.s, erin, follow.ID); len(e) != 1 || strings.Contains(e[0], secret) {
		t.Fatalf("events = %q, want one naming no reason", e)
	}
}
