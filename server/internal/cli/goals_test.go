package cli_test

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// A goal says whether a person or an agent ticked it, on a personal server
// too, where both send the same plain requests.
func TestGoalCommandsRecordWhoTicked(t *testing.T) {
	h := newHarness(t)
	agent := map[string]string{"T3CODE_THREAD_ID": "th-1"}
	goal := func(env map[string]string, args ...string) contract.Goal {
		t.Helper()
		h.env = env
		code, out, stderr := h.run("", append([]string{"goal"}, append(args, "--json")...)...)
		if code != 0 {
			t.Fatalf("goal %v: %d %s", args, code, stderr)
		}
		return decode[contract.Goal](t, out)
	}
	g := goal(nil, "add", "--title", "Checkout verified", "--item", "Card payment, live", "--item", "Invoice payment")
	if len(g.Items) != 2 || g.Items[0].Title != "Card payment, live" {
		t.Fatalf("items %+v", g.Items)
	}
	g = goal(agent, "item", "done", "1", "1")
	if by := g.Items[0].DoneBy; by == nil || *by != contract.ByAgent {
		t.Fatalf("agent's tick recorded as %v", by)
	}
	g = goal(nil, "done", "1")
	if g.DoneBy == nil || *g.DoneBy != contract.ByUser {
		t.Fatalf("person's tick recorded as %v", g.DoneBy)
	}
	h.env = agent
	if code, _, stderr := h.run("", "goal", "reopen", "1"); code != 1 || !strings.Contains(stderr, "only a person") {
		t.Fatalf("agent reopened a person's goal: %d %s", code, stderr)
	}
	if g = goal(nil, "reopen", "1"); g.DoneAt != nil {
		t.Fatalf("person could not reopen: %+v", g)
	}
}
