package cli_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// TestReviewFlags: --review on task add|edit and tree new|edit (ADR 0026);
// show prints a required review; task done from an agent session on a task
// whose review is required says it stays done.
func TestReviewFlags(t *testing.T) {
	h := newHarness(t)
	h.project("/w/cli-review")
	h.caller = agentctx.Caller{Cwd: "/w/cli-review"}
	add := func(args ...string) client.Task {
		t.Helper()
		code, stdout, stderr := h.run("", append([]string{"task", "add", "--project", "1", "--prompt", "p", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("add %v: %s", args, stderr)
		}
		return decode[client.Task](t, stdout)
	}
	a := add("--title", "a", "--review", "required")
	if a.Review == nil || *a.Review != db.ReviewRequired || a.EffectiveReview != db.ReviewRequired {
		t.Fatalf("--review required: %+v", a)
	}
	if code, stdout, _ := h.run("", "task", "show", fmt.Sprint(a.ID)); code != 0 || !strings.Contains(stdout, "review   required") {
		t.Fatalf("task show: %s", stdout)
	}
	if code, _, stderr := h.run("", "task", "add", "--project", "1", "--title", "x", "--prompt", "p", "--review", "sometimes"); code != 1 || !strings.Contains(stderr, "invalid review") {
		t.Fatalf("bad --review: %d %s", code, stderr)
	}
	code, stdout, stderr := h.run("", "tree", "new", "--title", "Reviewed", "--run-by", "agent", "--review", "required", fmt.Sprint(a.ID), "--json")
	tree := decode[client.TreeDetail](t, stdout)
	if code != 0 || tree.Review != db.ReviewRequired {
		t.Fatalf("tree new --review: %d %s %s", code, stdout, stderr)
	}
	if code, stdout, _ := h.run("", "tree", "show", fmt.Sprint(tree.ID)); code != 0 || !strings.Contains(stdout, "review required") {
		t.Fatalf("tree show: %s", stdout)
	}
	code, stdout, _ = h.run("", "task", "edit", fmt.Sprint(a.ID), "--review", "inherit", "--json")
	if tk := decode[client.Task](t, stdout); code != 0 || tk.Review != nil || tk.EffectiveReview != db.ReviewRequired {
		t.Fatalf("edit --review inherit: %s", stdout)
	}

	h.caller = agentctx.Caller{Session: &db.SessionRef{ConnectionID: dbtest.T3Connection, ExternalSessionID: "cli-review-agent"}}
	if code, _, stderr := h.run("", "task", "claim", fmt.Sprint(a.ID)); code != 0 {
		t.Fatalf("claim: %s", stderr)
	}
	code, stdout, stderr = h.run("", "task", "complete", fmt.Sprint(a.ID), "--summary", "Built a.")
	if code != 0 || !strings.Contains(stdout, "Review required") {
		t.Fatalf("task done under review: %d %s %s", code, stdout, stderr)
	}

	code, stdout, _ = h.run("", "tree", "edit", fmt.Sprint(tree.ID), "--review", "optional", "--json")
	if got := decode[client.TreeDetail](t, stdout); code != 0 || got.Review != db.ReviewOptional {
		t.Fatalf("tree edit --review: %s", stdout)
	}
}
