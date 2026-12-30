package claudecode_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Park copy (desktop.go).
const (
	parkFact        = "Moving to Claude Desktop"
	parkResult      = "Moving to Claude Desktop. Claude ends its turn and restates what it needs; answer it there."
	parkReason      = "Moving to Claude Desktop once Claude ends its turn."
	answeredFirst   = "The prompt was answered first. The session moves to Claude Desktop when the turn ends."
	parkTimeoutWarn = "Couldn't move to Claude Desktop: Claude didn't end its turn when asked. Move session to Claude Desktop now interrupts it."
)

// parkAdapter is a Desktop-ready adapter with the receiver h (nil: none);
// timeout 0 keeps the default park timeout.
func parkAdapter(f *claudetest.Fake, h *claudecode.Hooks, timeout time.Duration) *claudecode.Adapter {
	o := desktopOptions(f)
	if h != nil {
		o.Hooks = h
	}
	o.DesktopParkTimeout = timeout
	return claudecode.New(o)
}

func launchWith(t *testing.T, a *claudecode.Adapter, in execution.Intent) (execution.SessionRef, string) {
	t.Helper()
	o, err := a.Launch(t.Context(), in, execution.Checkpoint{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return o.Session, o.Session.ExternalSessionID
}

// awaitHeld waits until Stage holds the session's prompt.
func awaitHeld(t *testing.T, a *claudecode.Adapter, ref execution.SessionRef) execution.Request {
	t.Helper()
	var rs []execution.Request
	waitFor(t, "the held prompt", func() bool {
		rs = requests(t, a, ref)
		return len(rs) > 0
	})
	return rs[0]
}

// requireParked checks that call was answered with the park denial.
func requireParked(t *testing.T, call *claudetest.HookCall) {
	t.Helper()
	call.Wait(t, 5*time.Second)
	d := decisionOf(t, call)
	jsonEqual(t, d["behavior"], `"deny"`)
	var msg string
	if err := json.Unmarshal(d["message"], &msg); err != nil || msg != claudecode.ParkMessage {
		t.Fatalf("park message %q (%v)", msg, err)
	}
}

// awaitPark observes the session until its held prompt is answered.
func awaitPark(t *testing.T, a *claudecode.Adapter, ref execution.SessionRef, call *claudetest.HookCall) {
	t.Helper()
	waitFor(t, "the park", func() bool {
		observe(t, a, ref)
		return call.Answered()
	})
	requireParked(t, call)
}

// endTurn ends the session's turn with a reply that restates the prompt.
func endTurn(f *claudetest.Fake, id string) {
	f.Reply(id, "I need to run touch stage.txt. Reply yes to allow it.", true)
	f.SetState(id, "done", "idle", "")
}

// awaitHandoff waits for the handoff after the turn ends: exactly one
// `claude --desktop`.
func awaitHandoff(t *testing.T, f *claudetest.Fake, a *claudecode.Adapter, ref execution.SessionRef) {
	t.Helper()
	waitFor(t, "the handoff", func() bool {
		fact, ok := continueFact(observe(t, a, ref))
		return ok && fact.Value == "Claude Desktop"
	})
	time.Sleep(50 * time.Millisecond)
	if n := len(desktopCalls(f)); n != 1 {
		t.Fatalf("%d desktop calls", n)
	}
}

func openDesktop(t *testing.T, a *claudecode.Adapter, ref execution.SessionRef) (execution.ActionResult, error) {
	t.Helper()
	return a.Act(t.Context(), execution.ActionRequest{ID: claudecode.ActionOpenDesktop, Target: execution.TargetSession, Session: &ref})
}

// A Desktop launch whose first turn stops on a held permission prompt or
// question is parked: Stage denies it with the park message, reads
// running with "Moving to Claude Desktop" meanwhile and lists no request,
// and hands the session off once Claude ends the turn.
func TestDesktopParksFirstPrompt(t *testing.T) {
	for _, fixture := range []string{"permission-request.json", "ask-user-question.json"} {
		t.Run(fixture, func(t *testing.T) {
			f := claudetest.New(t)
			a := parkAdapter(f, f.Hooks(), 0)
			ref, id := launchWith(t, a, desktopIntent(f, "req-park"))
			call := ask(f, id, loadHook(t, fixture))
			awaitPark(t, a, ref, call)

			got := observe(t, a, ref)
			if got.State != "running" {
				t.Fatalf("parked state %s", got.State)
			}
			if fact, ok := continueFact(got); !ok || fact.Value != parkFact {
				t.Fatalf("parked fact %+v", got.Facts)
			}
			if st, ok := openState(got); !ok || st.Available || st.Reason != parkReason {
				t.Fatalf("parked action state %+v", got.Actions)
			}
			if rs := requests(t, a, ref); len(rs) != 0 {
				t.Fatalf("parked request listed: %+v", rs)
			}
			if n := len(desktopCalls(f)); n != 0 {
				t.Fatalf("handed off before the turn ended: %d calls", n)
			}
			// A reply that asks ends the turn blocked with no waitingFor
			// (ADR 0005 E12, E13); a plain one ends it done.
			f.Reply(id, "Should I run touch stage.txt?", true)
			if fixture == "ask-user-question.json" {
				f.SetState(id, "blocked", "idle", "")
			} else {
				f.SetState(id, "done", "idle", "")
			}
			awaitHandoff(t, f, a, ref)
		})
	}
}

// Move session to Claude Desktop on a session waiting on a held prompt is
// available; it parks the session and the handoff completes when the turn
// ends.
func TestOpenDesktopActionParks(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), 0)
	ref, id := launchWith(t, a, cliIntent(f, "req-act-park"))
	call := ask(f, id, loadHook(t, "permission-request.json"))
	awaitHeld(t, a, ref)
	waiting := observe(t, a, ref)
	if call.Answered() {
		t.Fatal("a CLI launch was parked without the action")
	}
	if st, ok := openState(waiting); ok {
		t.Fatalf("action unavailable while held: %+v", st)
	}
	res, err := openDesktop(t, a, ref)
	if err != nil || res.Message != parkResult {
		t.Fatalf("act: %+v %v", res, err)
	}
	requireParked(t, call)
	if fact, ok := continueFact(observe(t, a, ref)); !ok || fact.Value != parkFact {
		t.Fatalf("fact after act: %+v", fact)
	}
	var busy *execution.Busy
	if _, err := openDesktop(t, a, ref); !errors.As(err, &busy) || busy.Reason != parkReason {
		t.Fatalf("act while parked: %v", err)
	}
	endTurn(f, id)
	awaitHandoff(t, f, a, ref)
}

// A session parks once: when Claude asks again, the prompt stays
// answerable in Stage, the action says to answer it, and the session
// moves once that turn ends.
func TestDesktopParksOnce(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), 0)
	ref, id := launchWith(t, a, desktopIntent(f, "req-once"))
	awaitPark(t, a, ref, ask(f, id, loadHook(t, "permission-request.json")))

	again := ask(f, id, loadHook(t, "permission-request.json"))
	req := awaitHeld(t, a, ref)
	for range 5 {
		observe(t, a, ref)
	}
	if again.Answered() {
		t.Fatalf("parked twice: %q", again.Body)
	}
	got := observe(t, a, ref)
	if got.State != "needs_input" {
		t.Fatalf("asked again state %s", got.State)
	}
	// Asked again, the action moves it now (interrupting, confirmed).
	if st, ok := openState(got); !ok || !st.Available || st.Confirm != moveConfirm {
		t.Fatalf("asked again action state %+v", got.Actions)
	}
	var invalid *execution.Invalid
	if _, err := openDesktop(t, a, ref); !errors.As(err, &invalid) {
		t.Fatalf("unconfirmed act when asked again: %v", err)
	}
	if err := a.Respond(t.Context(), ref, req.ID, execution.Response{Option: "allow"}); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, decisionOf(t, again.Wait(t, 5*time.Second))["behavior"], `"allow"`)
	f.SetState(id, "working", "busy", "")
	endTurn(f, id)
	awaitHandoff(t, f, a, ref)
}

// A prompt answered first, in Stage or in Claude, is not parked: the
// session keeps its pending handoff.
func TestDesktopParkAnsweredFirst(t *testing.T) {
	t.Run("in stage", func(t *testing.T) {
		f := claudetest.New(t)
		a := parkAdapter(f, f.Hooks(), 0)
		ref, id := launchWith(t, a, desktopIntent(f, "req-stage-first"))
		call := ask(f, id, loadHook(t, "permission-request.json"))
		req := awaitHeld(t, a, ref)
		if err := a.Respond(t.Context(), ref, req.ID, execution.Response{Option: "allow"}); err != nil {
			t.Fatal(err)
		}
		jsonEqual(t, decisionOf(t, call.Wait(t, 5*time.Second))["behavior"], `"allow"`)
		if fact, ok := continueFact(observe(t, a, ref)); !ok || fact.Value != "Claude Desktop after this turn" {
			t.Fatalf("fact %+v", fact)
		}
	})
	t.Run("in claude", func(t *testing.T) {
		f := claudetest.New(t)
		a := parkAdapter(f, f.Hooks(), 0)
		ref, id := launchWith(t, a, desktopIntent(f, "req-claude-first"))
		call := ask(f, id, loadHook(t, "permission-request.json"))
		awaitHeld(t, a, ref)
		f.SetState(id, "working", "busy", "")
		for range 5 {
			observe(t, a, ref)
		}
		if call.Answered() && call.Status == 200 {
			t.Fatalf("parked after Claude's answer: %q", call.Body)
		}
		if fact, ok := continueFact(observe(t, a, ref)); !ok || fact.Value != "Claude Desktop after this turn" {
			t.Fatalf("fact %+v", fact)
		}
	})
}

// Without a held prompt (no receiver: Stage restarted, an adopted session
// or hooks off) a waiting session is not parked: the action offers to
// move it now, which interrupts it and needs a confirmation.
func TestDesktopNoHeldPromptOffersMoveNow(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, nil, 0)
	ref, id := launchWith(t, a, desktopIntent(f, "req-unheld"))
	f.SetState(id, "blocked", "waiting", "permission prompt")
	got := observe(t, a, ref)
	if got.State != "needs_input" {
		t.Fatalf("state %s", got.State)
	}
	if fact, ok := continueFact(got); !ok || fact.Value != "Claude Desktop after this turn" {
		t.Fatalf("fact %+v", fact)
	}
	if st, ok := openState(got); !ok || !st.Available || st.Confirm != moveConfirm {
		t.Fatalf("action state %+v", got.Actions)
	}
	var invalid *execution.Invalid
	if _, err := openDesktop(t, a, ref); !errors.As(err, &invalid) {
		t.Fatalf("unconfirmed act: %v", err)
	}
	if n := len(stopCalls(f)); n != 0 {
		t.Fatalf("%d stops without a confirmation", n)
	}
}

// A park whose turn doesn't end within the timeout fails with the reason
// and is not handed off; the action works once the turn ends.
func TestDesktopParkTimeout(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), 50*time.Millisecond)
	ref, id := launchWith(t, a, desktopIntent(f, "req-timeout"))
	awaitPark(t, a, ref, ask(f, id, loadHook(t, "permission-request.json")))
	f.SetState(id, "working", "busy", "")
	time.Sleep(100 * time.Millisecond)
	observe(t, a, ref)
	got := observe(t, a, ref)
	if fact, ok := continueFact(got); !ok || fact.Tone != execution.ToneWarn || fact.Value != parkTimeoutWarn {
		t.Fatalf("timed out fact %+v", got.Facts)
	}
	endTurn(f, id)
	done := observe(t, a, ref)
	time.Sleep(50 * time.Millisecond)
	if n := len(desktopCalls(f)); n != 0 {
		t.Fatalf("handed off after the timeout: %d calls", n)
	}
	if st, ok := openState(done); ok {
		t.Fatalf("action unavailable after the turn: %+v", st)
	}
}

// When Claude asks again after a park the clock stops: the session stays
// parked past the timeout and moves once the turn ends.
func TestDesktopParkReaskStopsClock(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), time.Second)
	ref, id := launchWith(t, a, desktopIntent(f, "req-reask"))
	awaitPark(t, a, ref, ask(f, id, loadHook(t, "permission-request.json")))
	again := ask(f, id, loadHook(t, "ask-user-question.json"))
	req := awaitHeld(t, a, ref)
	observe(t, a, ref)
	time.Sleep(1200 * time.Millisecond)
	got := observe(t, a, ref)
	if fact, ok := continueFact(got); !ok || fact.Value != parkFact {
		t.Fatalf("fact past the timeout %+v", got.Facts)
	}
	if err := a.Respond(t.Context(), ref, req.ID, execution.Response{Answers: map[string][]string{"0": {"Yes"}}}); err != nil {
		t.Fatal(err)
	}
	again.Wait(t, 5*time.Second)
	f.SetState(id, "working", "busy", "")
	time.Sleep(1200 * time.Millisecond)
	if fact, ok := continueFact(observe(t, a, ref)); !ok || fact.Value != parkFact {
		t.Fatalf("fact while the answered turn runs %+v", fact)
	}
	endTurn(f, id)
	awaitHandoff(t, f, a, ref)
}

// The park survives a Stage restart: the new adapter reads it, never parks
// the session again, and hands it off when the turn ends.
func TestDesktopParkSurvivesRestart(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), 0)
	ref, id := launchWith(t, a, desktopIntent(f, "req-restart"))
	awaitPark(t, a, ref, ask(f, id, loadHook(t, "permission-request.json")))

	b := parkAdapter(f, f.Hooks(), 0)
	if fact, ok := continueFact(observe(t, b, ref)); !ok || fact.Value != parkFact {
		t.Fatalf("fact after restart %+v", fact)
	}
	again := ask(f, id, loadHook(t, "permission-request.json"))
	req := awaitHeld(t, b, ref)
	for range 5 {
		observe(t, b, ref)
	}
	if again.Answered() {
		t.Fatalf("parked again after restart: %q", again.Body)
	}
	if err := b.Respond(t.Context(), ref, req.ID, execution.Response{Option: "allow"}); err != nil {
		t.Fatal(err)
	}
	f.SetState(id, "working", "busy", "")
	endTurn(f, id)
	awaitHandoff(t, f, b, ref)
}

// A prompt answered in Stage while a park runs is not parked: the
// action says so, an automatic park stays pending, and both move once the
// turn ends.
func TestDesktopParkRace(t *testing.T) {
	for _, viaAction := range []bool{false, true} {
		name := "auto"
		if viaAction {
			name = "action"
		}
		t.Run(name, func(t *testing.T) {
			f := claudetest.New(t)
			a := parkAdapter(f, f.Hooks(), 0)
			in := desktopIntent(f, "req-race-"+name)
			if viaAction {
				in = cliIntent(f, "req-race-"+name)
			}
			ref, id := launchWith(t, a, in)
			call := ask(f, id, loadHook(t, "permission-request.json"))
			req := awaitHeld(t, a, ref)
			a.BeforePark(func() {
				if err := a.Respond(t.Context(), ref, req.ID, execution.Response{Option: "allow"}); err != nil {
					t.Errorf("respond: %v", err)
				}
			})
			if viaAction {
				res, err := openDesktop(t, a, ref)
				if err != nil || res.Message != answeredFirst {
					t.Fatalf("act: %+v %v", res, err)
				}
			} else {
				observe(t, a, ref)
			}
			jsonEqual(t, decisionOf(t, call.Wait(t, 5*time.Second))["behavior"], `"allow"`)
			if fact, ok := continueFact(observe(t, a, ref)); !ok || fact.Value != "Claude Desktop after this turn" {
				t.Fatalf("fact %+v", fact)
			}
			f.SetState(id, "working", "busy", "")
			endTurn(f, id)
			awaitHandoff(t, f, a, ref)
		})
	}
}

// The hook push alone parks: the PermissionRequest's nudge reads a
// session whose prompt is already held, parks it and pushes running (no
// needs-input push for a prompt the user never answers); the Stop push
// hands it off.
func TestDesktopParkFromHookPush(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), 0)
	ref, id := launchWith(t, a, desktopIntent(f, "req-push"))
	ch, _, _ := pushes(t, a)
	call := ask(f, id, loadHook(t, "permission-request.json"))
	requireParked(t, call)
	o := next(t, ch)
	if fact, ok := continueFact(o); o.State != "running" || !ok || fact.Value != parkFact {
		t.Fatalf("pushed after the prompt: %s %+v", o.State, o.Facts)
	}
	f.Reply(id, "Should I run touch stage.txt?", true)
	f.SetState(id, "blocked", "idle", "")
	f.Hook(id, "Stop", nil)
	// The fake records the open before the handoff writes its marker.
	waitFor(t, "the handoff", func() bool {
		fact, ok := continueFact(observe(t, a, ref))
		return ok && fact.Value == "Claude Desktop"
	})
	if got := f.Read().Desktop; len(got) != 1 {
		t.Fatalf("opened in Desktop: %v", got)
	}
}
