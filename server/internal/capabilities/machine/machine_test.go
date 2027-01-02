package machine_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/capabilities/machine"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

var testDB dbtest.DB

// An agent over MCP and a person over the CLI find where a project can run,
// through the real REST handler, and machine administration stays the
// product's command.
func TestMachineContract(t *testing.T) {
	s := captest.New(t, &testDB)
	workspace := s.Workspace("/w/app")

	list := captest.Tool[machine.ListOut](s, "machine_list", nil)
	if len(list.Machines) != 1 || list.Machines[0].Kind != "local" {
		t.Fatalf("machine_list %+v", list)
	}
	local := list.Machines[0]
	for _, name := range []string{"machine_show", "get_machine"} {
		m := captest.Tool[client.Machine](s, name, map[string]any{"id": local.ID})
		if m.ID != local.ID || m.Label != local.Label {
			t.Errorf("%s %+v", name, m)
		}
	}
	if msg := s.Call("machine_show", map[string]any{"id": 999}, nil); !strings.Contains(msg, "not found") {
		t.Errorf("unknown machine: %q", msg)
	}

	// A project by title narrows capacity to where it runs, with the ids a
	// task takes.
	c := captest.Tool[contract.Capacity](s, "machine_capacity", map[string]any{"project": "App"})
	if c.Project == nil || len(c.Machines) != 1 || len(c.Machines[0].Harnesses) != 1 {
		t.Fatalf("machine_capacity %+v", c)
	}
	if h := c.Machines[0].Harnesses[0]; h.ConnectionID != dbtest.T3Connection || len(h.Workspaces) != 1 || h.Workspaces[0].WorkspaceID != workspace {
		t.Fatalf("capacity harness %+v", h)
	}
	if msg := s.Call("get_capacity", map[string]any{"project": "nope"}, nil); !strings.Contains(msg, "nope") {
		t.Errorf("unknown project: %q", msg)
	}

	// The CLI prints the machines as an array, without the tool's wrapper.
	code, out, stderr := s.Stage("", "", "machine", "ls", "--json")
	var machines []client.Machine
	if err := json.Unmarshal([]byte(out), &machines); code != 0 || err != nil || len(machines) != 1 || machines[0].ID != local.ID {
		t.Fatalf("machine ls --json: %d %v %s %s", code, err, out, stderr)
	}
	id := fmt.Sprint(local.ID)
	s.Commands([]captest.Command{
		{Args: []string{"machine"}, Want: local.Label},
		{Args: []string{"machines", "list"}, Want: local.Label},
		{Args: []string{"machine", "list", "--removed"}, Want: "No removed machines."},
		{Args: []string{"machine", "get", id}, Want: local.Label},
		{Args: []string{"machine", "capacity", "--project", "App"}, Want: "--connection 1 --workspace-id " + workspace},
		{Args: []string{"capacity"}, Want: "projects: "},
		{Args: []string{"capacity", "--project", "nope"}, Code: 1, Want: "nope"},
		{Args: []string{"machine", "list", "extra"}, Code: 2, Want: "unexpected argument"},
	})
}
