package coordinator_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/machine"
)

// pauseFake is a session that runs numbered turns: Stop interrupts the running
// one, Send starts another.
type pauseFake struct {
	*authFake
	mu      sync.Mutex
	turn    int
	state   string
	sent    []string
	stopErr error
}

func (f *pauseFake) Features(ctx context.Context) (execution.Capabilities, error) {
	caps, err := f.authFake.Features(ctx)
	caps.Operations[execution.OpStop] = execution.Availability{Available: true}
	caps.Operations[execution.OpSend] = execution.Availability{Available: true}
	return caps, err
}

func (f *pauseFake) Observe(_ context.Context, ref execution.SessionRef) (execution.Observation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.observation(ref)
	o.State, o.Active, o.ExecutionID = f.state, f.state == "running", "turn-"+string(rune('0'+f.turn))
	return o, nil
}

func (f *pauseFake) Stop(context.Context, execution.SessionRef) error {
	f.count("Stop")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopErr != nil {
		return f.stopErr
	}
	f.state = "interrupted"
	return nil
}

func (f *pauseFake) Requests(context.Context, execution.SessionRef) ([]execution.Request, error) {
	return nil, nil
}

func (f *pauseFake) Respond(context.Context, execution.SessionRef, string, execution.Response) error {
	return nil
}

func (f *pauseFake) Send(_ context.Context, _ execution.SessionRef, m execution.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m.Text)
	f.turn, f.state = f.turn+1, "running"
	return nil
}

func (f *pauseFake) set(turn int, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.turn, f.state = turn, state
}

func newPauseEnv(t *testing.T, claimed bool) (*authEnv, *pauseFake) {
	t.Helper()
	e := newAuthEnv(t, authKind, claimed, true)
	f := &pauseFake{authFake: e.fake, turn: 1, state: "running"}
	machineID, err := e.store.ConnectionMachine(e.conn)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := e.eng.Connections.Machines().Get(machineID)
	local, isLocal := m.(*machine.Local)
	if !ok || !isLocal {
		t.Fatal("connection has no local machine")
	}
	local.Install(e.conn, e.conn, f)
	return e, f
}

func wantStatus(t *testing.T, label string, got db.Task, err error, want db.TaskStatus) {
	t.Helper()
	if err != nil || got.Status != want {
		t.Fatalf("%s: %s, pause %+v, %v; want %s", label, got.Status, got.Pause, err, want)
	}
}

// Pausing now interrupts the run once and resuming continues the same session
// with one message, in personal mode and for the initiator on a shared server.
func TestPauseNowAndResume(t *testing.T) {
	for name, claimed := range map[string]bool{"personal": false, "shared": true} {
		t.Run(name, func(t *testing.T) {
			e, f := newPauseEnv(t, claimed)
			ctx := t.Context()
			if claimed {
				ctx = e.as(ctx, e.bob, false)
			}
			co := e.eng.Coordinator
			started, err := co.StartTask(ctx, e.task.ID)
			wantStatus(t, "start", started, err, db.StatusRunning)
			for range 2 {
				out, err := co.PauseTask(ctx, e.task.ID, db.PauseNow, false)
				wantStatus(t, "pause", out.Task, err, db.StatusPaused)
			}
			if f.n("Stop") != 1 {
				t.Fatalf("%d stops", f.n("Stop"))
			}
			resumed, err := co.ResumeTask(ctx, e.task.ID)
			wantStatus(t, "resume", resumed, err, db.StatusRunning)
			if len(f.sent) != 1 || f.sent[0] != coordinator.ResumeMessage || resumed.LaunchAttempt != started.LaunchAttempt || *resumed.Session != *started.Session {
				t.Fatalf("sent %q, attempt %d, session %+v", f.sent, resumed.LaunchAttempt, resumed.Session)
			}
			var conflict *db.ConflictError
			if _, err := co.ResumeTask(ctx, e.task.ID); !errors.As(err, &conflict) || conflict.Code != db.CodeNotPaused {
				t.Fatalf("second resume: %v", err)
			}
			// It can be paused again: the first stop fences nothing.
			out, err := co.PauseTask(ctx, e.task.ID, db.PauseNow, false)
			wantStatus(t, "pause again", out.Task, err, db.StatusPaused)
			resumed, err = co.Send(ctx, e.task.ID, execution.Message{Text: "do this instead"}, nil)
			wantStatus(t, "a message resumes", resumed, err, db.StatusRunning)
		})
	}
}

// A pause after the turn covers a turn the harness started right behind it.
func TestPauseAfterTurnInterruptsAQueuedTurn(t *testing.T) {
	for name, gap := range map[string]bool{"unseen gap": false, "seen gap": true} {
		t.Run(name, func(t *testing.T) {
			e, f := newPauseEnv(t, false)
			ctx := t.Context()
			co := e.eng.Coordinator
			if _, err := co.StartTask(ctx, e.task.ID); err != nil {
				t.Fatal(err)
			}
			out, err := co.PauseTask(ctx, e.task.ID, db.PauseTurn, false)
			wantStatus(t, "pause", out.Task, err, db.StatusRunning)
			if gap {
				f.set(1, "done")
				e.poll(t)
			}
			f.set(2, "running")
			e.poll(t)
			e.sendStops(t, true)
			e.poll(t)
			got, err := e.store.GetTask(ctx, e.task.ID)
			wantStatus(t, "after the queued turn", got, err, db.StatusPaused)
			if f.n("Stop") != 1 {
				t.Fatalf("%d stops", f.n("Stop"))
			}
			resumed, err := co.ResumeTask(ctx, e.task.ID)
			wantStatus(t, "resume", resumed, err, db.StatusRunning)
			time.Sleep(10 * time.Millisecond)
			e.poll(t)
			if got, err = e.store.GetTask(ctx, e.task.ID); err != nil || got.Status != db.StatusRunning || got.Pause != nil {
				t.Fatalf("resumed turn paused again: %s %+v %v", got.Status, got.Pause, err)
			}
		})
	}
}

// A refused interrupt leaves no pause behind.
func TestRefusedPauseIsWithdrawn(t *testing.T) {
	e, f := newPauseEnv(t, false)
	if _, err := e.eng.Coordinator.StartTask(t.Context(), e.task.ID); err != nil {
		t.Fatal(err)
	}
	f.stopErr = errors.New("no")
	if _, err := e.eng.Coordinator.PauseTask(t.Context(), e.task.ID, db.PauseNow, false); err == nil {
		t.Fatal("the harness's refusal is reported")
	}
	if got, err := e.store.GetTask(t.Context(), e.task.ID); err != nil || got.Status != db.StatusRunning || got.Pause != nil {
		t.Fatalf("%s %+v %v", got.Status, got.Pause, err)
	}
}

// On a shared server the machine's owner stopping someone's run ends it: the
// initiator cannot resume it there.
func TestOwnerStopIsNotAPause(t *testing.T) {
	e, _ := newPauseEnv(t, true)
	bob, owner := e.as(t.Context(), e.bob, false), e.as(t.Context(), e.owner, false)
	co := e.eng.Coordinator
	if _, err := co.StartTask(bob, e.task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := co.PauseTask(bob, e.task.ID, db.PauseTurn, false); err != nil {
		t.Fatal(err)
	}
	if _, err := co.StopTask(owner, e.task.ID); err != nil {
		t.Fatal(err)
	}
	e.poll(t)
	got, err := e.store.GetTask(bob, e.task.ID)
	wantStatus(t, "owner stop", got, err, db.StatusFailed)
	var conflict *db.ConflictError
	if _, err := co.ResumeTask(bob, e.task.ID); !errors.As(err, &conflict) || conflict.Code != db.CodeNotPaused {
		t.Fatalf("resume after the owner's stop: %v", err)
	}
	if _, err := co.Send(bob, e.task.ID, execution.Message{Text: "go on"}, nil); !errors.Is(err, db.ErrRunStopRequested) {
		t.Fatalf("message after the owner's stop: %v", err)
	}
}

// Resuming a tree continues what its pause interrupted.
func TestPauseTreeNowAndResume(t *testing.T) {
	e, f := newPauseEnv(t, false)
	ctx := t.Context()
	tree, err := e.store.CreateTree(ctx, db.NewTree{Title: "T", RunBy: db.RunByStage, Tasks: []db.TreeMember{{TaskID: e.task.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	co := e.eng.Coordinator
	if _, err := co.StartTask(ctx, e.task.ID); err != nil {
		t.Fatal(err)
	}
	res, err := co.PauseTree(ctx, tree.ID, true)
	if err != nil || len(res) != 1 || res[0].Err != nil || res[0].Task.Status != db.StatusPaused {
		t.Fatalf("pause %+v %v", res, err)
	}
	var conflict *db.ConflictError
	if _, err := co.ResumeTask(ctx, e.task.ID); !errors.As(err, &conflict) || conflict.Code != db.CodeTreePaused {
		t.Fatalf("resume a member of a paused tree: %v", err)
	}
	res, err = co.ResumeTree(ctx, tree.ID)
	if err != nil || len(res) != 1 || res[0].Err != nil || res[0].Task.Status != db.StatusRunning || len(f.sent) != 1 {
		t.Fatalf("resume %+v %v, sent %q", res, err, f.sent)
	}
}
