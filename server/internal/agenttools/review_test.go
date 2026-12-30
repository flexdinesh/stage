package agenttools_test

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
)

// Review over MCP (ADR 0026): create_tree, update_tree, create_task and
// update_task set it; report_task on a task whose review is required leaves
// it done and says so.
func TestReviewTools(t *testing.T) {
	e := newEnv(t)
	e.project("/w/review")
	cs := connect(t, &agenttools.Ops{Client: e.client.AsToolTransport(), Caller: agentctx.Caller{Cwd: "/w/review"}})

	var root client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "root", "prompt": "root"}, &root)
	if root.Review != nil || root.EffectiveReview != db.ReviewOptional {
		t.Fatalf("default review: %+v", root)
	}
	var tree client.TreeDetail
	mustCall(t, cs, "create_tree", map[string]any{"title": "Reviewed", "runBy": "agent", "review": "required", "tasks": []map[string]any{{"id": root.ID}}}, &tree)
	if tree.Review != db.ReviewRequired || tree.Tasks[0].EffectiveReview != db.ReviewRequired {
		t.Fatalf("tree review: %+v", tree.Tree)
	}
	if msg := call(t, cs, "create_tree", map[string]any{"title": "Bad", "review": "inherit", "tasks": []map[string]any{{"id": root.ID}}}, nil); !strings.Contains(msg, "invalid review") {
		t.Fatalf("tree review inherit: %q", msg)
	}

	var member client.Task
	mustCall(t, cs, "create_task", map[string]any{"project": "1", "title": "member", "prompt": "m", "treeId": tree.ID, "review": "optional"}, &member)
	if member.Review == nil || *member.Review != db.ReviewOptional || member.EffectiveReview != db.ReviewOptional {
		t.Fatalf("member own review: %+v", member)
	}
	mustCall(t, cs, "update_task", map[string]any{"id": member.ID, "review": "inherit"}, &member)
	if member.Review != nil || member.EffectiveReview != db.ReviewRequired {
		t.Fatalf("member back to inherit: %+v", member)
	}
	if msg := call(t, cs, "update_task", map[string]any{"id": member.ID, "review": "sometimes"}, nil); !strings.Contains(msg, "invalid review") {
		t.Fatalf("bad review: %q", msg)
	}

	var claimed struct {
		Brief string `json:"brief"`
	}
	mustCall(t, cs, "claim_task", map[string]any{"taskId": root.ID}, &claimed)
	if !strings.Contains(claimed.Brief, "Review required") {
		t.Fatalf("brief lacks review:\n%s", claimed.Brief)
	}
	var reported client.TaskReport
	mustCall(t, cs, "report_task", map[string]any{"taskId": root.ID, "state": "completed", "summary": "Built.", "requestId": "held"}, &reported)
	if !reported.ReviewRequired || reported.Message != db.ReviewRequiredMessage || reported.AcceptanceID != nil || reported.Task.State != db.StateDone {
		t.Fatalf("held report: %+v", reported)
	}

	mustCall(t, cs, "update_tree", map[string]any{"id": tree.ID, "review": "optional"}, &tree)
	if tree.Review != db.ReviewOptional {
		t.Fatalf("update_tree review: %+v", tree.Tree)
	}
	mustCall(t, cs, "report_task", map[string]any{"taskId": root.ID, "state": "completed", "summary": "Built.", "requestId": "completes"}, &reported)
	if reported.ReviewRequired || reported.AcceptanceID == nil {
		t.Fatalf("optional report: %+v", reported)
	}
}
