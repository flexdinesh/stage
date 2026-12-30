package api_test

import (
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/contract"
)

func TestGoals(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/app")
	var g contract.Goal
	e.must("POST", "/api/goals", map[string]any{"title": "Ship", "projectId": p.ID, "items": []string{"a", "b"}}, 201, &g)
	path := fmt.Sprintf("/api/goals/%d", g.ID)
	e.must("PATCH", fmt.Sprintf("%s/items/%d", path, g.Items[0].ID), map[string]any{"done": true}, 200, &g)
	if g.Items[0].DoneAt == nil || g.Items[1].DoneAt != nil || g.DoneAt != nil {
		t.Fatalf("ticked %+v", g)
	}
	var list struct {
		Goals []contract.Goal `json:"goals"`
	}
	e.must("GET", fmt.Sprintf("/api/goals?project=%d", p.ID), nil, 200, &list)
	if len(list.Goals) != 1 || len(list.Goals[0].Items) != 2 {
		t.Fatalf("list %+v", list)
	}
	e.must("PATCH", path, map[string]any{"done": true}, 200, &g)
	e.must("PATCH", path, map[string]any{"title": "x"}, 409, nil)
	// Open is the default list.
	e.must("GET", "/api/goals", nil, 200, &list)
	if list.Goals == nil || len(list.Goals) != 0 {
		t.Fatalf("open list %+v", list)
	}

	e.must("POST", "/api/goals", map[string]any{"title": ""}, 400, nil)
	e.must("POST", "/api/goals", map[string]any{"title": "x", "projectId": 999999}, 400, nil)
	e.must("GET", "/api/goals?status=later", nil, 400, nil)
	e.must("PATCH", path, map[string]any{"due": "tomorrow"}, 400, nil)
	e.must("DELETE", path+"/items/999999", nil, 409, nil)
	e.must("DELETE", path, nil, 204, nil)
	e.must("GET", path, nil, 404, nil)
}

func TestResolveGoalRef(t *testing.T) {
	e := newEnv(t)
	var g contract.Goal
	e.must("POST", "/api/goals", map[string]any{"title": "Ship"}, 201, &g)
	got := e.resolve(fmt.Sprintf("[stage goal #%d: Ship](http://localhost:7380/goals/%d)", g.ID, g.ID), 200)
	if got.Kind != "goal" || !isID(got.GoalID, g.ID) || got.TaskID != nil {
		t.Fatalf("goal ref %+v", got)
	}
	e.resolve("http://localhost:7380/goals/9999", 404)
}
