package claudecode_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest/fakestate"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Move now copy (desktop.go).
const (
	moveConfirm = "Claude is mid-turn. Moving it to Claude Desktop stops the turn now, like Esc: the running tool call or open prompt is dropped. Reply in Claude Desktop to continue."
	moveResult  = "Interrupted the turn and moved the session to Claude Desktop. Reply there to continue; Stage keeps following it."
	openResult  = "The session is in Claude Desktop. Reply there; Stage keeps following it."
)

// stopCalls are the fake's `claude stop` calls.
func stopCalls(f *claudetest.Fake) []fakestate.Call {
	var out []fakestate.Call
	for _, c := range f.Read().Calls {
		if len(c.Args) > 0 && c.Args[0] == "stop" {
			out = append(out, c)
		}
	}
	return out
}

func actDesktop(t *testing.T, a *claudecode.Adapter, ref execution.SessionRef, confirmed bool) (execution.ActionResult, error) {
	t.Helper()
	return a.Act(t.Context(), execution.ActionRequest{ID: claudecode.ActionOpenDesktop, Target: execution.TargetSession, Session: &ref, Confirmed: confirmed})
}

// requireMoved checks a confirmed move: `claude stop` before
// `claude --desktop --resume`, the session open in Claude Desktop, and the
// observation reading it there with the turn interrupted.
func requireMoved(t *testing.T, f *claudetest.Fake, a *claudecode.Adapter, ref execution.SessionRef, short string) {
	t.Helper()
	id := ref.ExternalSessionID
	calls := f.Read().Calls
	stopAt := slices.IndexFunc(calls, func(c fakestate.Call) bool { return slices.Equal(c.Args, []string{"stop", short}) })
	openAt := slices.IndexFunc(calls, func(c fakestate.Call) bool { return slices.Equal(c.Args, []string{"--desktop", "--resume", id}) })
	if stopAt < 0 || openAt < stopAt {
		t.Fatalf("stop at %d, desktop at %d", stopAt, openAt)
	}
	if got := f.Read().Desktop; !slices.Equal(got, []string{id}) {
		t.Fatalf("opened in Desktop: %v", got)
	}
	o := observe(t, a, ref)
	if fact, ok := continueFact(o); !ok || fact.Value != "Claude Desktop" {
		t.Fatalf("fact %+v", o.Facts)
	}
	if o.State != "interrupted" || o.Links.Command != "claude --desktop --resume "+id {
		t.Fatalf("state %s links %+v", o.State, o.Links)
	}
	if _, ok := openState(o); ok {
		t.Fatalf("action state after the move %+v", o.Actions)
	}
}

// A working background session can be moved now: the action needs a
// confirmation naming the interrupt, refuses without one (nothing
// stopped), and confirmed stops the turn and opens it in Claude Desktop.
func TestDesktopMoveNowWhileWorking(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, cliIntent(f, "req-move-working"))
	if st, ok := openState(observe(t, a, ref)); !ok || !st.Available || st.Confirm != moveConfirm {
		t.Fatalf("working action state %+v", st)
	}
	var invalid *execution.Invalid
	if _, err := actDesktop(t, a, ref, false); !errors.As(err, &invalid) || invalid.Reason != "Confirm before running Move session to Claude Desktop: "+moveConfirm {
		t.Fatalf("unconfirmed: %v", err)
	}
	if n := len(stopCalls(f)) + len(desktopCalls(f)); n != 0 {
		t.Fatalf("%d calls without a confirmation", n)
	}
	short := f.Session(id).ID
	res, err := actDesktop(t, a, ref, true)
	if err != nil || res.Message != moveResult {
		t.Fatalf("move: %+v %v", res, err)
	}
	requireMoved(t, f, a, ref, short)
}

// A session waiting on a prompt Stage doesn't hold (no receiver) moves
// the same way: the pending prompt is dropped.
func TestDesktopMoveNowWhileWaitingWithoutHook(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, nil, 0)
	ref, id := launchWith(t, a, cliIntent(f, "req-move-waiting"))
	f.SetState(id, "blocked", "waiting", "permission prompt")
	if st, ok := openState(observe(t, a, ref)); !ok || !st.Available || st.Confirm != moveConfirm {
		t.Fatalf("waiting action state %+v", st)
	}
	short := f.Session(id).ID
	res, err := actDesktop(t, a, ref, true)
	if err != nil || res.Message != moveResult {
		t.Fatalf("move: %+v %v", res, err)
	}
	requireMoved(t, f, a, ref, short)
}

// A pending Desktop launch is never interrupted by Stage; the user can
// move it now, and the automatic handoff doesn't open it again.
func TestDesktopMoveNowPendingLaunch(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, desktopIntent(f, "req-move-pending"))
	for range 5 {
		observe(t, a, ref)
	}
	if n := len(stopCalls(f)) + len(desktopCalls(f)); n != 0 {
		t.Fatalf("Stage interrupted a pending launch: %d calls", n)
	}
	short := f.Session(id).ID
	if _, err := actDesktop(t, a, ref, true); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		observe(t, a, ref)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(desktopCalls(f)); n != 1 {
		t.Fatalf("%d desktop calls", n)
	}
	requireMoved(t, f, a, ref, short)
}

// Claude Desktop failing after the stop leaves the session stopped and
// resumable: failed with the reason, the resume command kept, no
// automatic retry, and the user's retry opens it with no confirmation.
func TestDesktopMoveNowFailsAfterStop(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, cliIntent(f, "req-move-fail"))
	f.Update(func(s *fakestate.State) { s.DesktopFail = "Couldn't open Claude Desktop" })
	_, err := actDesktop(t, a, ref, true)
	if !errors.Is(err, execution.ErrUnavailable) || !strings.Contains(err.Error(), "Stopped the turn, but Claude Desktop didn't open: ") ||
		!strings.Contains(err.Error(), "Couldn't open Claude Desktop") || !strings.Contains(err.Error(), "try again") {
		t.Fatalf("move: %v", err)
	}
	if e := f.Session(id); e.PID != 0 || e.State != "stopped" {
		t.Fatalf("session after the stop: pid %d state %s", e.PID, e.State)
	}
	got := observe(t, a, ref)
	if fact, ok := continueFact(got); !ok || fact.Tone != execution.ToneWarn ||
		!strings.HasPrefix(fact.Value, "Couldn't move to Claude Desktop: ") || !strings.Contains(fact.Value, "Couldn't open Claude Desktop") {
		t.Fatalf("fact %+v", got.Facts)
	}
	if !strings.HasPrefix(got.Links.Command, "claude attach ") {
		t.Fatalf("links %+v", got.Links)
	}
	if st, ok := openState(got); ok {
		t.Fatalf("retry blocked: %+v", st)
	}
	for range 5 {
		observe(t, a, ref)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(desktopCalls(f)); n != 1 {
		t.Fatalf("retried on its own: %d desktop calls", n)
	}

	f.Update(func(s *fakestate.State) { s.DesktopFail = "" })
	res, err := actDesktop(t, a, ref, false)
	if err != nil || res.Message != openResult {
		t.Fatalf("retry: %+v %v", res, err)
	}
	if fact, ok := continueFact(observe(t, a, ref)); !ok || fact.Value != "Claude Desktop" {
		t.Fatalf("fact after retry %+v", fact)
	}
	if got := f.Read().Desktop; !slices.Equal(got, []string{id}) {
		t.Fatalf("opened in Desktop: %v", got)
	}
}

// A stop that fails moves nothing and records nothing.
func TestDesktopMoveNowStopFails(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, cliIntent(f, "req-move-stop"))
	f.Update(func(s *fakestate.State) { s.FailStop = true })
	if _, err := actDesktop(t, a, ref, true); !errors.Is(err, execution.ErrUnavailable) || !strings.Contains(err.Error(), "Couldn't stop the turn: ") {
		t.Fatalf("move: %v", err)
	}
	if n := len(desktopCalls(f)); n != 0 {
		t.Fatalf("%d desktop calls after a failed stop", n)
	}
	if _, ok := continueFact(observe(t, a, ref)); ok {
		t.Fatal("a failed stop recorded a handoff")
	}
	if e := f.Session(id); e.PID == 0 {
		t.Fatal("the session stopped")
	}
}

// While Claude takes a park's denial the action stays Busy (the session
// is already moving); once Claude asks again it moves now.
func TestDesktopMoveNowAfterReask(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), 0)
	ref, id := launchWith(t, a, desktopIntent(f, "req-move-reask"))
	awaitPark(t, a, ref, ask(f, id, loadHook(t, "permission-request.json")))
	parking := observe(t, a, ref)
	if st, ok := openState(parking); !ok || st.Available || st.Reason != parkReason {
		t.Fatalf("parking action state %+v", parking.Actions)
	}
	var busy *execution.Busy
	if _, err := actDesktop(t, a, ref, true); !errors.As(err, &busy) || busy.Reason != parkReason {
		t.Fatalf("act while parking: %v", err)
	}

	ask(f, id, loadHook(t, "permission-request.json"))
	awaitHeld(t, a, ref)
	if st, ok := openState(observe(t, a, ref)); !ok || !st.Available || st.Confirm != moveConfirm {
		t.Fatalf("asked again action state %+v", st)
	}
	short := f.Session(id).ID
	res, err := actDesktop(t, a, ref, true)
	if err != nil || res.Message != moveResult {
		t.Fatalf("move: %+v %v", res, err)
	}
	requireMoved(t, f, a, ref, short)
}

// A terminal or other app's session stays unavailable with today's reason.
func TestDesktopMoveNowRefusesInteractive(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	id := "22222222-2222-4222-8222-222222222222"
	f.AddInteractive(id, f.Workspace, "cli", "hello")
	ref := execution.SessionRef{ConnectionID: conn, ExternalSessionID: id}
	const reason = "This Claude session runs in a terminal or another app."
	if st, ok := openState(observe(t, a, ref)); !ok || st.Available || st.Reason != reason {
		t.Fatalf("action state %+v", st)
	}
	var busy *execution.Busy
	if _, err := actDesktop(t, a, ref, true); !errors.As(err, &busy) || busy.Reason != reason {
		t.Fatalf("act: %v", err)
	}
	if n := len(stopCalls(f)) + len(desktopCalls(f)); n != 0 {
		t.Fatalf("%d calls on an interactive session", n)
	}
}
