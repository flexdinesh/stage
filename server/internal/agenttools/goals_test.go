package agenttools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// An agent manages goals over MCP, except what a person ticked.
func TestGoalTools(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/goals")
	cs := connect(t, &agenttools.Ops{Client: e.client.AsToolTransport()})

	var g contract.Goal
	mustCall(t, cs, "create_goal", map[string]any{"title": "Ship", "projectId": p.ID, "items": []string{"one", "two"}}, &g)
	if g.ProjectID == nil || *g.ProjectID != p.ID || len(g.Items) != 2 {
		t.Fatalf("create_goal %+v", g)
	}
	mustCall(t, cs, "add_goal_items", map[string]any{"id": g.ID, "items": []string{"three"}}, &g)
	mustCall(t, cs, "update_goal_item", map[string]any{"id": g.ID, "itemId": g.Items[0].ID, "done": true}, &g)
	if len(g.Items) != 3 || g.Items[0].DoneBy == nil || *g.Items[0].DoneBy != contract.ByAgent || g.DoneAt != nil {
		t.Fatalf("ticked item %+v", g)
	}
	mustCall(t, cs, "delete_goal_item", map[string]any{"id": g.ID, "itemId": g.Items[2].ID}, &g)
	mustCall(t, cs, "update_goal", map[string]any{"id": g.ID, "projectId": nil}, &g)
	if g.ProjectID != nil || g.Title != "Ship" || len(g.Items) != 2 {
		t.Fatalf("null projectId keeps the rest: %+v", g)
	}
	var list agenttools.GoalsOut
	mustCall(t, cs, "list_goals", map[string]any{"project": p.Title}, &list)
	if list.Goals == nil || len(list.Goals) != 0 {
		t.Fatalf("project filter %+v", list)
	}
	var ref agenttools.RefOut
	mustCall(t, cs, "read_ref", map[string]any{"ref": fmt.Sprintf("stage://goals/%d", g.ID)}, &ref)
	if ref.Kind != "goal" || ref.Goal == nil || ref.Goal.ID != g.ID {
		t.Fatalf("read_ref %+v", ref)
	}

	// A person finishes it: the agent neither reopens nor deletes it.
	if _, err := e.client.UpdateGoal(t.Context(), g.ID, map[string]any{"done": true}); err != nil {
		t.Fatal(err)
	}
	for tool, args := range map[string]map[string]any{
		"update_goal": {"id": g.ID, "done": false},
		"delete_goal": {"id": g.ID},
	} {
		if msg := call(t, cs, tool, args, nil); !strings.Contains(msg, "only a person can undo or change it") {
			t.Errorf("%s on a person's done goal: %q", tool, msg)
		}
	}
	mustCall(t, cs, "list_goals", map[string]any{"status": "done"}, &list)
	if len(list.Goals) != 1 || *list.Goals[0].DoneBy != contract.ByUser {
		t.Fatalf("done goals %+v", list)
	}
}
