package serve

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/sampling"
	"github.com/flexdinesh/stage/server/internal/schedule"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

var errNotice = errors.New("inbox insert failed")

// noticeRig is the production wiring of every notification producer with
// nothing running: no push job runs, as if the server died right after each
// commit. While fail is set, every recorder saves its
// entries and then fails.
type noticeRig struct {
	rt      *workRuntime
	store   *db.Store
	system  context.Context
	agent   context.Context
	project db.Project
	outcome string // the state a launch reports
	fail    bool
}

// rigAdapter launches sessions that report the rig's outcome.
type rigAdapter struct {
	*t3.Adapter
	rig *noticeRig
}

func (a rigAdapter) Launch(_ context.Context, in execution.Intent, _ execution.Checkpoint, _ execution.SaveCheckpoint) (execution.Observation, error) {
	return a.rig.observed(in.RequestID, a.rig.outcome, 0), nil
}

func newNoticeRig(t *testing.T) *noticeRig {
	t.Helper()
	ctx := t.Context()
	store := db.NewStore(dbtest.Engine(t))
	rig := &noticeRig{store: store, outcome: string(db.StateRunning),
		system: principal.With(ctx, principal.Actor{Kind: principal.System}),
		agent:  principal.With(ctx, principal.Actor{Kind: principal.Agent})}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rig.rt = composeRuntime(ctx, Options{}, &host{logger: logger}, &accessMode{gate: newWorkGate()}, store)
	rig.rt.wireHooks()
	for _, r := range []*workevent.Recorder{&rig.rt.eng.Coordinator.Recorder, &rig.rt.eng.Observe.Recorder, &rig.rt.ready.Recorder} {
		rig.guard(r)
	}

	fake := t3.NewFake()
	ext := fake.AddProject("p", "/w/p")
	rig.rt.local.Install(dbtest.T3Connection, dbtest.T3Connection, rigAdapter{t3.NewAdapter(fake), rig})
	var err error
	if rig.project, err = store.InsertProject(ctx, db.Project{Title: "p", Bindings: []db.ProjectBinding{
		{ConnectionID: dbtest.T3Connection, ExternalProjectID: ext.ID, Workspace: "/w/p"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefreshWorkspaces(ctx, dbtest.T3Connection, []execution.WorkspaceInfo{{ID: ext.ID, WorkspaceRoot: "/w/p"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetNotifyEvents(ctx, db.NotificationEvents); err != nil {
		t.Fatal(err)
	}
	return rig
}

func (r *noticeRig) guard(rec *workevent.Recorder) {
	record := *rec
	*rec = func(ctx context.Context, tx *db.Store, notices ...workevent.Notice) (func(), error) {
		committed, err := record(ctx, tx, notices...)
		if err == nil && r.fail {
			return nil, errNotice
		}
		return committed, err
	}
}

// observed is session id's sample, seconds into its run.
func (r *noticeRig) observed(id, state string, seconds int) execution.Observation {
	at := time.Now().UTC().Add(-time.Minute + time.Duration(seconds)*time.Second).Truncate(time.Millisecond)
	return execution.Observation{Session: execution.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: id},
		Project: r.project.Bindings[0].ExternalProjectID, Title: "observed", State: state, Active: db.TaskState(state).Active(),
		CreatedAt: at.Add(-time.Hour), UpdatedAt: at, ExecutionID: "run-1"}
}

func (r *noticeRig) task(t *testing.T, title string, needs ...int64) db.Task {
	t.Helper()
	task, err := r.store.CreateTask(r.system, db.NewTask{ConnectionID: dbtest.T3Connection, ProjectID: r.project.ID, Title: title, Prompt: "p", Needs: needs})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// running is a task whose session runs.
func (r *noticeRig) running(t *testing.T, title string, needs ...int64) db.Task {
	t.Helper()
	task := r.task(t, title, needs...)
	ref := r.observed(title, "", 0).Session
	if _, err := r.store.TransitionTask(r.system, db.Transition{TaskID: task.ID, To: db.StateRunning, Session: &ref}); err != nil {
		t.Fatal(err)
	}
	return r.get(t, task.ID)
}

func (r *noticeRig) get(t *testing.T, id int64) db.Task {
	t.Helper()
	task, err := r.store.GetTask(r.system, id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func (r *noticeRig) runByAgent(t *testing.T, tree int64) {
	t.Helper()
	if _, err := r.store.UpdateTree(r.system, tree, db.TreePatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
}

func (r *noticeRig) accept(t *testing.T, id int64) {
	t.Helper()
	if _, err := r.store.TransitionTask(r.system, db.Transition{TaskID: id, To: db.StateDone}); err != nil {
		t.Fatal(err)
	}
	p, err := r.store.CompletionPreview(r.system, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.ChangeAcceptance(r.system, id, db.AcceptanceRequest{RequestID: fmt.Sprintf("accept-%d", id), Revision: p.Revision, EvidenceVersion: p.EvidenceVersion}, false); err != nil {
		t.Fatal(err)
	}
}

func (r *noticeRig) ingest(t *testing.T, o execution.Observation) {
	t.Helper()
	if _, err := r.rt.eng.Observe.Ingest(r.system, o); err != nil {
		t.Fatal(err)
	}
}

func (r *noticeRig) sampled(t *testing.T, id string) string {
	t.Helper()
	o, err := r.store.Observation(r.system, r.observed(id, "", 0).Session)
	if err != nil {
		t.Fatal(err)
	}
	return o.State
}

// inbox lists the saved events, oldest first.
func (r *noticeRig) inbox(t *testing.T) []db.NotificationEvent {
	t.Helper()
	rows, err := r.store.ListNotifications(r.system, 20, nil)
	if err != nil {
		t.Fatal(err)
	}
	events := []db.NotificationEvent{}
	for _, row := range rows {
		events = append(events, row.Event)
	}
	slices.Reverse(events)
	return events
}

func (r *noticeRig) wantInbox(t *testing.T, when string, want ...db.NotificationEvent) {
	t.Helper()
	if got := r.inbox(t); !slices.Equal(got, want) {
		t.Fatalf("%s: inbox %v, want %v", when, got, want)
	}
}

// Every producer commits its inbox entries with its change: a failed entry
// leaves neither, repeating the work then records both, and repeating it once
// more adds nothing. No entry needs its push job, which never runs.
func TestNoticeCommitsWithItsChange(t *testing.T) {
	// Each prepare returns the work and whether its change is committed.
	fire := func(runBy db.RunBy, late time.Duration) func(*testing.T, *noticeRig) (func() error, func() bool) {
		return func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			in := db.NewSchedule{ProjectID: r.project.ID, Title: "nightly", Prompt: "p", Cron: "*/5 * * * *", Tz: "UTC", RunBy: runBy}
			runner := r.rt.newAgentScheduleRunner()
			if runBy == db.RunByStage {
				in.ConnectionID = dbtest.T3Connection
				runner = r.rt.newScheduleRunner(dbtest.T3Connection)
			}
			sc, err := r.store.CreateSchedule(r.system, in)
			if err != nil {
				t.Fatal(err)
			}
			r.guard(&runner.Recorder)
			now := sc.NextRunAt.Add(late)
			runner.Now = func() time.Time { return now }
			return func() error { return runner.Reconcile(r.system) }, func() bool {
				runs, err := r.store.ScheduleRuns(r.system, sc.ID, 10)
				if err != nil {
					t.Fatal(err)
				}
				return len(runs) == 1
			}
		}
	}
	report := func(state db.TaskState, reason string) func(*testing.T, *noticeRig) (func() error, func() bool) {
		return func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			first := r.task(t, "first")
			r.accept(t, first.ID)
			last := r.task(t, "last", first.ID)
			r.runByAgent(t, *last.TreeID)
			if _, err := r.store.ClaimTask(r.agent, last.ID, db.ClaimOptions{Exclusive: true}); err != nil {
				t.Fatal(err)
			}
			return func() error {
				_, err := r.rt.eng.Coordinator.ReportTask(r.agent, last.ID, db.ReportInput{State: state, Summary: "s", Reason: reason, RequestID: "r1"})
				return err
			}, func() bool { return r.get(t, last.ID).State == state }
		}
	}
	for _, c := range []struct {
		name    string
		prepare func(*testing.T, *noticeRig) (run func() error, committed func() bool)
		want    []db.NotificationEvent
	}{
		{"needs completed", func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			first := r.task(t, "first")
			next := r.task(t, "next", first.ID)
			r.runByAgent(t, *next.TreeID)
			r.accept(t, first.ID)
			return func() error { return r.rt.ready.Reconcile(r.system) },
				func() bool { return r.get(t, next.ID).ReadyAt != nil }
		}, []db.NotificationEvent{db.EventReady}},
		{"schedule started", fire(db.RunByStage, time.Second), []db.NotificationEvent{db.EventScheduleStarted}},
		{"schedule missed", fire(db.RunByStage, schedule.Grace+time.Minute), []db.NotificationEvent{db.EventScheduleSkipped}},
		{"agent schedule ready", fire(db.RunByAgent, time.Second), []db.NotificationEvent{db.EventReady}},
		{"agent completes the tree", report(db.StateDone, ""), []db.NotificationEvent{db.EventCompleted, db.EventTreeCompleted}},
		{"agent reports failure", report(db.StateFailed, "broken"), []db.NotificationEvent{db.EventFailed}},
		{"refreshed session failed", func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			task := r.running(t, "work")
			o := r.observed("work", "failed", 1)
			return func() error { return r.rt.eng.Coordinator.Apply(r.system, r.get(t, task.ID), o) },
				func() bool { return r.get(t, task.ID).State == db.StateFailed }
		}, []db.NotificationEvent{db.EventFailed}},
		{"observed session needs input", func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			task := r.running(t, "work")
			o := r.observed("work", "needs_input", 1)
			return func() error { _, err := r.rt.eng.Observe.Ingest(r.system, o); return err },
				func() bool { return r.get(t, task.ID).State == db.StateNeedsInput }
		}, []db.NotificationEvent{db.EventNeedsInput}},
		{"observed closure completes the tree", func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			if _, err := r.store.SetAutoComplete(r.system, dbtest.T3Connection, true); err != nil {
				t.Fatal(err)
			}
			first := r.task(t, "first")
			r.accept(t, first.ID)
			last := r.running(t, "last", first.ID)
			o := r.observed("last", "done", 1)
			o.Closed = &execution.Closure{Signal: execution.ClosedSettled}
			return func() error { _, err := r.rt.eng.Observe.Ingest(r.system, o); return err },
				func() bool { return r.get(t, last.ID).AcceptanceID != nil }
		}, []db.NotificationEvent{db.EventCompleted, db.EventTreeCompleted}},
		{"follow-up on completed work", func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			task := r.running(t, "work")
			r.ingest(t, r.observed("work", "done", 1))
			r.accept(t, task.ID)
			o := r.observed("work", "needs_input", 2)
			o.ExecutionID = "run-2"
			return func() error { _, err := r.rt.eng.Observe.Ingest(r.system, o); return err },
				func() bool { return r.sampled(t, "work") == "needs_input" }
		}, []db.NotificationEvent{db.EventNeedsInput}},
		{"untracked session finished", func(t *testing.T, r *noticeRig) (func() error, func() bool) {
			if err := r.rt.eng.Observe.BindWorkerProducer(r.system, db.LocalMachine, sampling.WatchAck{Producer: "producer"}); err != nil {
				t.Fatal(err)
			}
			attention := func(cursor int64, state string) error {
				o := r.observed("loose", state, int(cursor))
				_, err := r.rt.eng.Observe.CommitBatch(r.system, db.LocalMachine, sampling.Batch{Producer: "producer", Cursor: cursor, Records: []sampling.Record{
					{Cursor: cursor, ConnectionID: dbtest.T3Connection, ExternalSessionID: "loose", ObservedAt: o.UpdatedAt, Observation: &o, Attention: true}}})
				return err
			}
			if err := attention(1, "running"); err != nil {
				t.Fatal(err)
			}
			return func() error { return attention(2, "done") },
				func() bool { return r.sampled(t, "loose") == "done" }
		}, []db.NotificationEvent{db.EventDone}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newNoticeRig(t)
			run, committed := c.prepare(t, r)
			r.wantInbox(t, "before")
			r.fail = true
			if err := run(); !errors.Is(err, errNotice) || committed() {
				t.Fatalf("failed entry: err %v, change committed %v", err, committed())
			}
			r.wantInbox(t, "failed entry")
			r.fail = false
			if err := run(); err != nil || !committed() {
				t.Fatalf("run: err %v, change committed %v", err, committed())
			}
			r.wantInbox(t, "committed", c.want...)
			if err := run(); err != nil {
				t.Fatal(err)
			}
			r.wantInbox(t, "repeated", c.want...)
		})
	}
}

// A launch outcome is recorded with its notification, or without it when only
// the notification fails: the harness already runs the session. Later samples
// of the same state add no second entry. A background dispatch does the same
// after its request has answered.
func TestLaunchOutcomeSurvivesItsNotice(t *testing.T) {
	for _, c := range []struct{ background, fail bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("background %v, notice fails %v", c.background, c.fail), func(t *testing.T) {
			r := newNoticeRig(t)
			r.outcome, r.fail = string(db.StateNeedsInput), c.fail
			task := r.task(t, "work")
			var got db.Task
			var err error
			if c.background {
				request, answered := context.WithCancel(r.system)
				err = r.rt.eng.Coordinator.StartTasks(request, []int64{task.ID})[0].Err
				answered()
				r.rt.eng.Coordinator.WaitDispatches()
				got = r.get(t, task.ID)
			} else {
				got, err = r.rt.eng.Coordinator.StartTask(r.system, task.ID)
			}
			if err != nil || got.State != db.StateNeedsInput || got.Session == nil {
				t.Fatalf("launch: %+v, %v", got, err)
			}
			want := []db.NotificationEvent{db.EventNeedsInput}
			if c.fail {
				want = nil
			}
			r.wantInbox(t, "launched", want...)
			r.fail = false
			o := r.observed(got.Session.ExternalSessionID, r.outcome, 1)
			if err := r.rt.eng.Coordinator.Apply(r.system, got, o); err != nil {
				t.Fatal(err)
			}
			r.ingest(t, o)
			r.wantInbox(t, "observed again", want...)
		})
	}
}

// Production wiring pushes a committed entry at once: a follow-up that needs
// input on completed work, whose task stays done.
func TestCommittedEntryIsPushed(t *testing.T) {
	r := newNoticeRig(t)
	pushed := make(chan string, 1)
	r.rt.notifier.HTTPClient = pushClient(func(q *http.Request) { pushed <- q.URL.String() })
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://push.example/phone"
	if err := r.store.UpsertPushSubscription(r.system, 0, endpoint, base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(make([]byte, 16)), "test"); err != nil {
		t.Fatal(err)
	}
	task := r.running(t, "work")
	r.ingest(t, r.observed("work", "done", 1))
	r.accept(t, task.ID)

	ctx, stop := context.WithCancel(r.system)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		r.rt.jobs.Run(ctx)
	}()
	defer func() { stop(); <-stopped }()
	o := r.observed("work", "needs_input", 2)
	o.ExecutionID = "run-2"
	r.ingest(t, o)
	select {
	case got := <-pushed:
		if got != endpoint {
			t.Fatalf("pushed to %s", got)
		}
	case <-time.After(10 * time.Second): // before the runner's poll
		t.Fatal("no push after the commit")
	}
	r.wantInbox(t, "pushed", db.EventNeedsInput)
}

type pushClient func(*http.Request)

func (f pushClient) Do(q *http.Request) (*http.Response, error) {
	f(q)
	return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
}
