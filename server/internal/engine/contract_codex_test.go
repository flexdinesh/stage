package engine_test

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/codex"
	"github.com/flexdinesh/stage/server/internal/codex/codextest"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// The real Codex adapter against a fake daemon, driven by the coordinator
// in process and behind a worker channel.

func codexSetup(t *testing.T, p placement, codexDir string) (*db.Store, *codextest.Server, *engine.Engine, db.Task) {
	t.Helper()
	pool := testDB.Reset(t)
	store := db.NewStore(pool)
	if _, err := pool.ExecContext(t.Context(), "INSERT INTO harness_connections(id,harness,machine_id) VALUES(3,$1,$2)", codex.Kind, p.machine(t, pool)); err != nil {
		t.Fatal(err)
	}
	project, err := store.InsertProject(t.Context(), db.Project{Title: "App", Bindings: []db.ProjectBinding{{ConnectionID: 3, ExternalProjectID: codexDir, Workspace: codexDir}}})
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(t.Context(), db.NewTask{ProjectID: project.ID, ConnectionID: 3, Title: "Fix", Prompt: "Fix it", ExecutionConfig: &execution.Config{Model: "gpt-test", Permission: "auto"}})
	if err != nil {
		t.Fatal(err)
	}
	srv := codextest.New(t)
	srv.Trust(codexDir, "trusted")
	client := codex.NewClient(&codextest.Daemon{Srv: srv, T: t}, "test")
	t.Cleanup(client.Close)
	reg := harness.MustRegistry(t3.Descriptor, codex.Descriptor)
	adapters := map[int64]execution.Adapter{3: codex.New(client, 3, "")}
	if p.remote {
		rig := newContractWorker(t, store, adapters)
		svc := engine.NewForMachines(store, reg, rig.Set(), nil)
		// The worker reads the main server's upcall kinds on attachment.
		rig.StopWorker()
		svc.ServeWorkers(rig.Hub())
		rig.StartWorker()
		return store, srv, svc, task
	}
	svc := engine.NewWithAdapters(store, reg, adapters, nil)
	return store, srv, svc, task
}

// A thread T3 started (its originator, which T3's descriptor wraps) is
// refused with a conflict that says where to track it; Codex declares every
// operation through the coordinator, in process and behind a worker.
func TestContractCodexWrappedThreadRefusedAndOperationsDeclared(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		codexDir := t.TempDir()
		_, srv, svc, _ := codexSetup(t, p, codexDir)
		ctx := t.Context()
		a, err := svc.Connections.Adapter(3)
		if err != nil {
			t.Fatal(err)
		}
		if f, err := a.Features(ctx); err != nil || f.DeclaresOperations() != nil {
			t.Fatal(f.Operations, err, f.DeclaresOperations())
		}
		wrapped := srv.AddThread(codextest.Thread{ID: "019a0000-0000-7000-8000-00000000bbbb", Cwd: codexDir, Originator: t3.OriginOriginator})
		err = svc.Coordinator.RefreshScopedSession(ctx, execution.SessionRef{ConnectionID: 3, ExternalSessionID: wrapped.ID})
		var conflict *db.ConflictError
		if !errors.As(err, &conflict) || conflict.Code != "session_refused" || conflict.Msg != "This Codex session was started by T3. Stage follows it through T3." {
			t.Fatalf("%v", err)
		}
		own := srv.AddThread(codextest.Thread{ID: "019a0000-0000-7000-8000-00000000aaaa", Cwd: codexDir, Originator: "codex-tui"})
		if err := svc.Coordinator.RefreshScopedSession(ctx, execution.SessionRef{ConnectionID: 3, ExternalSessionID: own.ID}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestContractCodexLaunchToDoneWithReplyAndResumeCommand(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		codexDir := t.TempDir()
		store, srv, svc, task := codexSetup(t, p, codexDir)
		ctx := t.Context()
		got, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err != nil || got.State != db.StateRunning || got.Session == nil {
			t.Fatal(got, err)
		}
		id := got.Session.ExternalSessionID
		srv.Wait(id)
		if err := svc.Coordinator.PollTask(ctx, got); err != nil {
			t.Fatal(err)
		}
		if got, _ = store.GetTask(ctx, task.ID); got.State != db.StateNeedsInput {
			t.Fatal("needs input", got.State)
		}
		srv.Finish(id, "completed", "Fixed.")
		if err := svc.Coordinator.PollTask(ctx, got); err != nil {
			t.Fatal(err)
		}
		got, _ = store.GetTask(ctx, task.ID)
		if got.State != db.StateDone {
			t.Fatal("done", got.State)
		}
		o, err := store.Observation(ctx, *got.Session)
		if err != nil || o.Reply == nil || o.Reply.Text != "Fixed." || o.Links.Command != "cd "+codexDir+" && codex resume "+id {
			t.Fatalf("stored observation %+v %v", o, err)
		}
	})
}

func TestContractCodexAnswersTrackedApprovals(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		store, srv, svc, task := codexSetup(t, p, t.TempDir())
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		svc.Observe.PollEvery = 20 * time.Millisecond
		done := make(chan struct{})
		go func() {
			defer close(done)
			svc.Observe.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()
		got, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err != nil || got.Session == nil {
			t.Fatal(got, err)
		}
		id := got.Session.ExternalSessionID
		waitObserver(t, "Stage subscribed to the running turn", func() bool { return srv.Subscribed(id) == 1 })
		cmd := func(item string) int {
			return srv.Request(id, "item/commandExecution/requestApproval", map[string]any{
				"itemId": item, "command": "touch x", "availableDecisions": []string{"accept", "decline"},
			})
		}
		wants := func(item string) {
			t.Helper()
			waitObserver(t, "tracked request "+item, func() bool {
				rs, err := svc.Coordinator.Requests(ctx, task.ID)
				current, taskErr := store.GetTask(ctx, task.ID)
				return err == nil && taskErr == nil && len(rs) == 1 && rs[0].ID == item &&
					rs[0].Preview == "touch x" && current.State == db.StateNeedsInput
			})
		}
		cmd("first")
		wants("first")
		if _, err := svc.Coordinator.Respond(ctx, task.ID, "first", execution.Response{Option: "accept"}, nil); err != nil {
			t.Fatal(err)
		}
		waitObserver(t, "allow result", func() bool {
			as := srv.Answers()
			return len(as) == 1 && string(as[0].Result) == `{"decision":"accept"}`
		})
		requestID := cmd("second")
		wants("second")
		if err := srv.AnswerFromAnotherClient(ctx, id, requestID, map[string]any{"decision": "decline"}); err != nil {
			t.Fatal(err)
		}
		waitObserver(t, "other client removed request", func() bool {
			rs, err := svc.Coordinator.Requests(ctx, task.ID)
			return err == nil && len(rs) == 0
		})
		if _, err := svc.Coordinator.Respond(ctx, task.ID, "second", execution.Response{Option: "accept"}, nil); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("late answer: %v", err)
		}
		srv.Finish(id, "completed", "Done.")
		waitObserver(t, "settled and unsubscribed", func() bool {
			current, err := store.GetTask(ctx, task.ID)
			return err == nil && current.State == db.StateDone && srv.Subscribed(id) == 0
		})
	})
}

func TestContractCodexDeliveryAndActivity(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		store, srv, svc, task := codexSetup(t, p, t.TempDir())
		ctx := t.Context()
		running, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err != nil || running.Session == nil {
			t.Fatal(running, err)
		}
		id := running.Session.ExternalSessionID
		send := func(delivery execution.Delivery, text string) (db.Task, error) {
			t.Helper()
			return svc.Coordinator.Send(ctx, task.ID, execution.Message{Text: text, Delivery: delivery}, nil)
		}
		var conflict *db.ConflictError
		if _, err := send(execution.DeliveryQueue, "later"); !errors.As(err, &conflict) ||
			conflict.Code != "operation_unavailable" || !strings.Contains(conflict.Msg, "Codex's queue API is experimental, so Stage cannot queue messages yet.") {
			t.Fatal(err)
		}
		if _, err := send(execution.DeliverySend, "busy"); !errors.As(err, &conflict) || conflict.Code != "session_busy" {
			t.Fatal(err)
		}
		srv.SetTurnKind(id, "review")
		if _, err := send(execution.DeliverySteer, "review"); !errors.As(err, &conflict) || conflict.Code != "session_busy" ||
			!strings.Contains(conflict.Msg, "can't steer a review or compaction turn") {
			t.Fatal(err)
		}
		srv.SetTurnKind(id, "")
		if _, err := send(execution.DeliverySteer, "Change direction"); err != nil {
			t.Fatal(err)
		}
		srv.AddItems(id, map[string]any{"type": "plan", "id": "plan-1", "text": "- [ ] Test the new direction"})
		activity, err := svc.Coordinator.Activity(ctx, task.ID, nil, execution.ActivityQuery{Limit: 2})
		if err != nil || len(activity.Items) != 2 || activity.Items[0].Kind != "message_user" ||
			activity.Items[0].Text != "Change direction" || !activity.Truncated ||
			len(activity.Plan) != 1 || activity.Plan[0].Text != "Test the new direction" {
			t.Fatalf("activity %+v %v", activity, err)
		}
		srv.Finish(id, "completed", "Done.")
		next, err := send(execution.DeliverySend, "One more")
		if err != nil || next.State != db.StateRunning {
			t.Fatal(next, err)
		}
		if turns := srv.Thread(id).Turns; len(turns) != 2 || turns[1].Prompt != "One more" || turns[1].ClientID == "" {
			t.Fatalf("turns %+v", turns)
		}
		events, err := store.TaskEvents(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		sent, steered := false, false
		for _, ev := range events {
			sent = sent || ev.Detail == "Follow-up sent from Stage"
			steered = steered || ev.Detail == "Steer sent from Stage"
			if strings.Contains(ev.Detail, "Change direction") || strings.Contains(ev.Detail, "One more") {
				t.Fatalf("message text leaked to timeline: %+v", ev)
			}
		}
		if !sent || !steered {
			t.Fatalf("delivery events missing: %+v", events)
		}
	})
}

// A lost turn/start reply leaves the attempt unconfirmed; recovery
// reconciles the same thread and turn, never a second one.
func TestContractCodexLostTurnReplyReconcilesOnce(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		store, srv, svc, task := codexSetup(t, p, t.TempDir())
		ctx := t.Context()
		srv.DropReply("turn/start", 1)
		// The lost reply is waited for until the attempt times out.
		svc.Coordinator.LaunchAttemptTimeout = 2 * time.Second
		got, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err == nil {
			t.Fatal("lost reply confirmed", got)
		}
		clearRetry(t)
		if err := svc.Observe.PollActive(ctx); err != nil {
			t.Fatal(err)
		}
		got, err = store.GetTask(ctx, task.ID)
		if err != nil || got.State != db.StateRunning || got.Session == nil || srv.Calls("turn/start") != 1 || len(srv.Threads()) != 1 {
			t.Fatalf("recovered %+v %v turn/start %d threads %v", got, err, srv.Calls("turn/start"), srv.Threads())
		}
	})
}

func TestContractCodexArchiveInfersCompletion(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		store, srv, svc, task := codexSetup(t, p, t.TempDir())
		ctx := t.Context()
		got, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		srv.Finish(got.Session.ExternalSessionID, "completed", "Saved result")
		srv.Archive(got.Session.ExternalSessionID)
		for range 2 {
			if err = svc.Coordinator.PollTask(ctx, got); err != nil {
				t.Fatal(err)
			}
			got, _ = store.GetTask(ctx, task.ID)
		}
		evidence, err := store.Acceptances(ctx, task.ID)
		if err != nil || len(evidence) != 1 || evidence[0].Provenance != "harness_archived" || *evidence[0].Evidence.Reply != "Saved result" {
			t.Fatalf("archive inference %+v %v", evidence, err)
		}
	})
}

// Status changes reach Stage through the daemon-wide notifications, with
// no polling.
func TestContractCodexPushIngest(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		store, srv, svc, task := codexSetup(t, p, t.TempDir())
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		got, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = svc.Observe.Stream(ctx, 3) }()
		deadline := time.Now().Add(5 * time.Second)
		for i := 0; time.Now().Before(deadline); i++ {
			if i%10 == 0 {
				srv.Finish(got.Session.ExternalSessionID, "completed", "pushed")
			}
			time.Sleep(50 * time.Millisecond)
			if cur, _ := store.GetTask(ctx, task.ID); cur.State == db.StateDone {
				return
			}
		}
		t.Fatal("pushed status never ingested")
	})
}

func TestContractCodexStop(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		store, _, svc, task := codexSetup(t, p, t.TempDir())
		ctx := t.Context()
		got, err := svc.Coordinator.StartTask(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		a, err := svc.Connections.Adapter(3)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Stop(ctx, *got.Session); err != nil {
			t.Fatal(err)
		}
		if err := svc.Coordinator.PollTask(ctx, got); err != nil {
			t.Fatal(err)
		}
		if got, _ = store.GetTask(ctx, task.ID); got.State != db.StateInterrupted {
			t.Fatal("stop", got.State)
		}
	})
}

// Trusting a folder through the real Codex adapter, in process and behind
// a worker: the declared source, the result with its facts, an existing
// folder and a refusal all survive the channel.
func TestContractCodexWorkspaceAddTrustsAFolder(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		_, srv, svc, _ := codexSetup(t, p, t.TempDir())
		ctx := t.Context()
		a, err := svc.Connections.Adapter(3)
		if err != nil {
			t.Fatal(err)
		}
		f, err := a.Features(ctx)
		if err != nil || !f.Operations[execution.OpWorkspaceAdd].Available || len(f.WorkspaceSources) != 1 || f.WorkspaceSources[0].ID != codex.SourceTrust {
			t.Fatalf("declaration %+v %+v %v", f.Operations[execution.OpWorkspaceAdd], f.WorkspaceSources, err)
		}
		adder, ok := execution.As[execution.WorkspaceAdder](a)
		if !ok {
			t.Fatal("WorkspaceAdder hidden")
		}
		req := func(path string) execution.WorkspaceAddRequest {
			return execution.WorkspaceAddRequest{Source: codex.SourceTrust, Input: []byte(`{"path":` + strconv.Quote(path) + `}`), RequestID: "r1", Confirmed: true}
		}
		dir := t.TempDir() + "/v1.2"
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		srv.Override(dir, "", "A managed layer also sets this project")
		got, err := adder.AddWorkspace(ctx, req(dir))
		if err != nil || got.Existing || got.Workspace.ID != dir || got.Message != "Codex trusts this folder now." ||
			len(got.Facts) != 1 || got.Facts[0].Tone != execution.ToneWarn {
			t.Fatalf("added %+v %v", got, err)
		}
		if srv.Project(dir)["trust_level"] != "trusted" {
			t.Fatal("trust not written")
		}
		if got, err = adder.AddWorkspace(ctx, req(dir)); err != nil || !got.Existing {
			t.Fatalf("existing %+v %v", got, err)
		}
		_, err = adder.AddWorkspace(ctx, req(dir+"/missing"))
		var invalid *execution.Invalid
		if !errors.As(err, &invalid) || !strings.Contains(invalid.Reason, "Codex cannot read") {
			t.Fatalf("refusal %T %v", err, err)
		}
	})
}

// Folder browsing reads the same listing and refusal in process and behind
// a worker.
func TestContractCodexBrowsesFolders(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		_, srv, svc, _ := codexSetup(t, p, t.TempDir())
		ctx := t.Context()
		a, err := svc.Connections.Adapter(3)
		if err != nil {
			t.Fatal(err)
		}
		if f, err := a.Features(ctx); err != nil || !f.Operations[execution.OpDirectoryBrowse].Available {
			t.Fatalf("declaration %+v %v", f.Operations[execution.OpDirectoryBrowse], err)
		}
		browser, ok := execution.As[execution.DirectoryBrowser](a)
		if !ok {
			t.Fatal("DirectoryBrowser hidden")
		}
		dir := t.TempDir()
		for _, sub := range []string{"src", ".git"} {
			if err := os.Mkdir(dir+"/"+sub, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		got, err := browser.Browse(ctx, execution.BrowseRequest{Path: dir})
		if err != nil || got.Path != dir || len(got.Entries) != 1 || got.Entries[0] != (execution.DirEntry{Name: "src", Path: dir + "/src"}) {
			t.Fatalf("listing %+v %v", got, err)
		}
		_, err = browser.Browse(ctx, execution.BrowseRequest{Path: dir + "/missing"})
		var invalid *execution.Invalid
		if !errors.As(err, &invalid) || !strings.Contains(invalid.Reason, "Codex cannot read") {
			t.Fatalf("refusal %T %v", err, err)
		}
		srv.Unsupported("fs/readDirectory")
		if _, err := browser.Browse(ctx, execution.BrowseRequest{Path: dir}); err == nil || !strings.Contains(err.Error(), "cannot list folders") {
			t.Fatalf("older Codex %v", err)
		}
	})
}
