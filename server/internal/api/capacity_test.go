package api_test

import (
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
)

type machineLimitOut struct {
	RunLimit *int    `json:"runLimit"`
	Busy     *string `json:"busy"`
}

// GET /api/capacity: a machine at its run limit reads busy everywhere, a
// project narrows machines to where it can run, and a worker's agents may ask.
func TestCapacity(t *testing.T) {
	e := remoteEnv(t)
	p := e.project("/w/capacity")
	j := e.join("laptop")

	var all contract.Capacity
	e.must("GET", "/api/capacity", nil, 200, &all)
	if len(all.Machines) != 2 || all.Machines[0].Busy || all.Machines[0].RunLimit != nil || !all.Machines[0].Here || all.Machines[1].Usable || all.Machines[1].Unusable != "offline" {
		t.Fatalf("capacity: %+v", all)
	}

	var m machineLimitOut
	e.refused("PATCH", "/api/machines/1", map[string]any{"runLimit": 0}, 400)
	e.refused("PATCH", "/api/machines/1", map[string]any{"runLimit": 1, "label": "x"}, 400)
	e.must("PATCH", "/api/machines/1", map[string]any{"runLimit": 1}, 200, &m)
	if m.RunLimit == nil || *m.RunLimit != 1 || m.Busy != nil {
		t.Fatalf("limit with no runs: %+v", m)
	}
	task := e.task(p.ID, "run", nil)
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", task.ID), nil, 200, nil)
	m = machineLimitOut{}
	e.must("GET", "/api/machines/1", nil, 200, &m)
	if m.Busy == nil || *m.Busy != "1 of 1 runs" {
		t.Fatalf("at its limit: %+v", m)
	}

	var got contract.Capacity
	if rec := e.gw(j.Token, "GET", fmt.Sprintf("/api/capacity?projectId=%d", p.ID), nil, &got); rec.Code != 200 {
		t.Fatalf("through the gateway: %d", rec.Code)
	}
	local := got.Machines[0]
	if got.Project == nil || got.Project.ID != p.ID || !local.Usable || !local.Busy || local.Here || !got.Machines[1].Here ||
		len(local.Harnesses) != 1 || local.Harnesses[0].ConnectionID == 0 || len(local.Harnesses[0].Workspaces) != 1 {
		t.Fatalf("project capacity: %+v", got)
	}
	e.refused("GET", "/api/capacity?projectId=nope", nil, 400)

	m = machineLimitOut{}
	e.must("PATCH", "/api/machines/1", map[string]any{"runLimit": nil}, 200, &m)
	if m.RunLimit != nil || m.Busy != nil {
		t.Fatalf("limit cleared: %+v", m)
	}
}

// autoMachine is set on request only; choosing a connection pins the task.
func TestTaskAutoMachine(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/auto")
	type autoTask struct {
		ID           int64  `json:"id"`
		AutoMachine  bool   `json:"autoMachine"`
		ConnectionID *int64 `json:"connectionId"`
		WorkspaceID  string `json:"workspaceId"`
	}
	read := func(id int64) (out autoTask) {
		t.Helper()
		e.must("GET", fmt.Sprintf("/api/tasks/%d", id), nil, 200, &out)
		return out
	}
	plain := read(e.task(p.ID, "plain", nil).ID)
	if plain.AutoMachine {
		t.Fatal("a new task is Auto by default")
	}
	path := fmt.Sprintf("/api/tasks/%d", plain.ID)
	e.must("PATCH", path, map[string]any{"autoMachine": true}, 200, nil)
	e.must("PATCH", path, map[string]any{"title": "renamed"}, 200, nil)
	if !read(plain.ID).AutoMachine {
		t.Fatal("a rename pinned the task")
	}
	e.must("PATCH", path, map[string]any{"connectionId": plain.ConnectionID, "workspaceId": plain.WorkspaceID}, 200, nil)
	if read(plain.ID).AutoMachine {
		t.Fatal("choosing a connection left the task Auto")
	}
	e.refused("POST", "/api/tasks", map[string]any{"projectId": p.ID, "title": "no harness", "autoMachine": true}, 400)

	// The only machine takes it.
	e.must("PATCH", path, map[string]any{"autoMachine": true}, 200, nil)
	var started struct {
		State db.TaskState `json:"state"`
	}
	e.must("POST", path+"/start", nil, 200, &started)
	if started.State == db.StateBacklog {
		t.Fatalf("started: %+v", started)
	}
}
