package claudecode_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/execution"
)

const (
	inDesktopReason = "This session continues in Claude Desktop; reply there."
	movingReason    = "Moving to Claude Desktop. Reply there once it opens."
)

// messagesBlocked are the message operations of a session that takes none
// from Stage, with reason.
func messagesBlocked(reason string) map[execution.Op]execution.Availability {
	blocked := execution.Availability{Reason: reason}
	return map[execution.Op]execution.Availability{execution.OpSend: blocked, execution.OpSteer: blocked, execution.OpQueue: blocked}
}

func requireOperations(t *testing.T, what string, o execution.Observation, want map[execution.Op]execution.Availability) {
	t.Helper()
	if !maps.Equal(o.Operations, want) {
		t.Fatalf("%s operations %+v, want %+v", what, o.Operations, want)
	}
}

// requireSendBusy checks that each delivery is refused Busy with reason.
func requireSendBusy(t *testing.T, a *claudecode.Adapter, ref execution.SessionRef, reason string, deliveries ...execution.Delivery) {
	t.Helper()
	for _, d := range deliveries {
		var busy *execution.Busy
		if err := a.Send(t.Context(), ref, execution.Message{Text: "more", Delivery: d}); !errors.As(err, &busy) || busy.Reason != reason {
			t.Fatalf("send %q: %v, want Busy %q", d, err, reason)
		}
	}
}

var allDeliveries = []execution.Delivery{"", execution.DeliverySteer, execution.DeliveryQueue}

// A pending session whose first turn runs takes steer and queue as before
// (no session operations); once it is open in Claude Desktop its
// observation refuses every message with the reason, and Send agrees.
func TestDesktopOpenSessionTakesNoMessages(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, desktopIntent(f, "req-ops-open"))
	requireOperations(t, "pending, running", observe(t, a, ref), nil)

	f.Reply(id, "Done.", true)
	f.SetState(id, "done", "idle", "")
	awaitHandoff(t, f, a, ref)
	requireOperations(t, "open", observe(t, a, ref), messagesBlocked(inDesktopReason))
	requireSendBusy(t, a, ref, inDesktopReason, allDeliveries...)
	if n := len(resumes(f)); n != 0 {
		t.Fatalf("%d resumes in Claude Desktop", n)
	}
}

// A parked session is moving to Claude Desktop: its observation refuses
// every message, and Send refuses each delivery with the same reason.
func TestDesktopParkedSessionTakesNoMessages(t *testing.T) {
	f := claudetest.New(t)
	a := parkAdapter(f, f.Hooks(), 0)
	ref, id := launchWith(t, a, desktopIntent(f, "req-ops-park"))
	call := ask(f, id, loadHook(t, "permission-request.json"))
	awaitPark(t, a, ref, call)
	requireOperations(t, "parked", observe(t, a, ref), messagesBlocked(movingReason))
	requireSendBusy(t, a, ref, movingReason, allDeliveries...)
}

// While a handoff or Move now runs, the session is moving: no messages.
// Once it ends, a session still in the CLI takes them again.
func TestDesktopHandingOffSessionTakesNoMessages(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, desktopIntent(f, "req-ops-moving"))
	release := a.HoldMove(id)
	requireOperations(t, "moving", observe(t, a, ref), messagesBlocked(movingReason))
	requireSendBusy(t, a, ref, movingReason, execution.DeliverySteer, execution.DeliveryQueue)
	release()
	requireOperations(t, "pending, running", observe(t, a, ref), nil)
}

// The claim a park check takes on every look at a pending session whose
// first turn runs is not a move: steer and queue still go through.
func TestDesktopParkCheckLeavesMessages(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, desktopIntent(f, "req-ops-check"))
	release, ok := a.HoldHandoff(id)
	if !ok {
		t.Fatal("a handoff already runs")
	}
	defer release()
	requireOperations(t, "pending, checked", observe(t, a, ref), nil)
	for _, d := range []execution.Delivery{execution.DeliverySteer, execution.DeliveryQueue} {
		var busy *execution.Busy
		if err := a.Send(t.Context(), ref, execution.Message{Text: "more", Delivery: d}); errors.As(err, &busy) && (busy.Reason == movingReason || busy.Reason == inDesktopReason) {
			t.Fatalf("send %q refused as a move: %v", d, err)
		}
	}
}

// A pending session whose turn is over is about to move: Send refuses it
// rather than racing the handoff, and its observation says it moves.
func TestDesktopPendingTurnOverTakesNoMessages(t *testing.T) {
	f := claudetest.New(t)
	a := claudecode.New(desktopOptions(f))
	ref, id := launchWith(t, a, desktopIntent(f, "req-ops-pending"))
	f.Reply(id, "Done.", true)
	f.SetState(id, "done", "idle", "")
	requireSendBusy(t, a, ref, movingReason, "")
	if n := len(resumes(f)); n != 0 {
		t.Fatalf("%d resumes racing the handoff", n)
	}
	o := observe(t, a, ref)
	if !maps.Equal(o.Operations, messagesBlocked(movingReason)) && !maps.Equal(o.Operations, messagesBlocked(inDesktopReason)) {
		t.Fatalf("pending, turn over operations %+v", o.Operations)
	}
	awaitHandoff(t, f, a, ref)
}
