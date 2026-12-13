package api_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/t3"
)

type treeTargetReply struct {
	Updated   []int64 `json:"updated"`
	Unchanged []int64 `json:"unchanged"`
	Skipped   []struct {
		TaskID int64  `json:"taskId"`
		Field  string `json:"field"`
		Reason string `json:"reason"`
		Draft  struct {
			MachineID    *int64  `json:"machineId"`
			Harness      *string `json:"harness"`
			ConnectionID *int64  `json:"connectionId"`
			WorkspaceID  *string `json:"workspaceId"`
			Model        string  `json:"model"`
			Effort       string  `json:"effort"`
		} `json:"draft"`
	} `json:"skipped"`
}

func (r treeTargetReply) skippedFields() map[int64]string {
	out := map[int64]string{}
	for _, s := range r.Skipped {
		out[s.TaskID] = s.Field
	}
	return out
}

func effortOf(c *execConfig) string {
	if c == nil {
		return ""
	}
	for _, raw := range c.Options {
		s := string(raw)
		if strings.Contains(s, `"effort"`) {
			_, v, _ := strings.Cut(s, `"value":`)
			return strings.Trim(v, `"}`)
		}
	}
	return ""
}

func TestTreeTarget(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/target")
	haiku := t3.ModelKey("claude", "claude-haiku-5-5")
	a := e.task(p.ID, "a", nil)
	b := e.task(p.ID, "b", map[string]any{"executionConfig": map[string]any{"model": haiku, "options": []map[string]any{{"id": "effort", "value": "low"}}}})
	c := e.task(p.ID, "c", nil)
	var tree treeDetail
	e.must("POST", "/api/trees", map[string]any{"title": "T", "tasks": []any{
		map[string]any{"taskId": a.ID}, map[string]any{"taskId": b.ID}, map[string]any{"taskId": c.ID},
	}}, 201, &tree)
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", c.ID), nil, 200, nil)
	path := fmt.Sprintf("/api/trees/%d/target", tree.ID)

	e.refused("POST", path, map[string]any{}, 400)
	e.refused("POST", path, map[string]any{"harness": "bogus"}, 400)
	e.refused("POST", path, map[string]any{"machineId": 999}, 400)
	e.refused("POST", "/api/trees/99999/target", map[string]any{"model": ""}, 404)

	// A model change: a takes it, b already has it; started c is not listed.
	var out treeTargetReply
	e.must("POST", path, map[string]any{"model": haiku}, 200, &out)
	if !slices.Equal(out.Updated, []int64{a.ID}) || !slices.Equal(out.Unchanged, []int64{b.ID}) || len(out.Skipped) != 0 {
		t.Fatalf("model: %+v", out)
	}
	if got := e.getTask(a.ID); got.Config == nil || got.Config.Model != haiku {
		t.Fatalf("a config %+v", got.Config)
	}
	if got := e.getTask(c.ID); got.Config != nil && got.Config.Model == haiku {
		t.Fatalf("started c changed: %+v", got.Config)
	}

	// An effort the model does not take skips every member; a valid one saves.
	out = treeTargetReply{}
	e.must("POST", path, map[string]any{"effort": "max"}, 200, &out)
	if f := out.skippedFields(); len(out.Updated) != 0 || f[a.ID] != "effort" || f[b.ID] != "effort" {
		t.Fatalf("bad effort: %+v", out)
	}
	if s := out.Skipped[0]; s.Draft.ConnectionID == nil || s.Draft.Model != haiku || s.Draft.Effort != "" {
		t.Fatalf("effort draft %+v", s.Draft)
	}
	out = treeTargetReply{}
	e.must("POST", path, map[string]any{"effort": "high"}, 200, &out)
	if !slices.Equal(out.Updated, []int64{a.ID, b.ID}) {
		t.Fatalf("effort: %+v", out)
	}
	if got := e.getTask(b.ID); effortOf(got.Config) != "high" || got.Config.Model != haiku {
		t.Fatalf("b effort %+v", got.Config)
	}

	// An unknown model is a skip; nothing changes.
	out = treeTargetReply{}
	e.must("POST", path, map[string]any{"model": "claude/nope"}, 200, &out)
	if f := out.skippedFields(); len(out.Updated) != 0 || f[a.ID] != "model" || f[b.ID] != "model" {
		t.Fatalf("bad model: %+v", out)
	}
	if got := e.getTask(a.ID); got.Config.Model != haiku {
		t.Fatalf("a changed by a skip: %+v", got.Config)
	}

	// A harness the machine lacks is a skip naming it.
	out = treeTargetReply{}
	e.must("POST", path, map[string]any{"harness": "opencode"}, 200, &out)
	if len(out.Skipped) != 2 || out.Skipped[0].Field != "harness" || !strings.HasPrefix(out.Skipped[0].Reason, "No OpenCode on ") ||
		out.Skipped[0].Draft.Harness != nil || out.Skipped[0].Draft.MachineID == nil {
		t.Fatalf("missing harness: %+v", out)
	}

	// "" is the harness default model (its effort goes with it).
	out = treeTargetReply{}
	e.must("POST", path, map[string]any{"model": ""}, 200, &out)
	if !slices.Equal(out.Updated, []int64{a.ID, b.ID}) {
		t.Fatalf("default model: %+v", out)
	}
	if got := e.getTask(b.ID); got.Config.Model != "" || effortOf(got.Config) != "" {
		t.Fatalf("b default %+v", got.Config)
	}
}

func TestTreeTargetFinishedTree(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/target-closed")
	a := e.task(p.ID, "a", nil)
	var tree treeDetail
	e.must("POST", "/api/trees", map[string]any{"title": "T", "tasks": []any{map[string]any{"taskId": a.ID}}}, 201, &tree)
	e.must("POST", fmt.Sprintf("/api/trees/%d/close", tree.ID), map[string]any{"reason": "not needed"}, 200, nil)
	if msg := e.refused("POST", fmt.Sprintf("/api/trees/%d/target", tree.ID), map[string]any{"model": ""}, 409); !strings.Contains(msg, "closed") {
		t.Fatalf("closed tree: %q", msg)
	}
}
