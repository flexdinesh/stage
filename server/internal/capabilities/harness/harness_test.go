package harness_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/api"
	capharness "github.com/flexdinesh/stage/server/internal/capabilities/harness"
	"github.com/flexdinesh/stage/server/internal/capability/captest"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/t3"
)

var testDB dbtest.DB

// kit is a harness with two project actions: one an agent may run and one
// only a person may.
type kit struct {
	execution.Adapter
	ran []execution.ActionRequest
}

func (*kit) Workspaces(context.Context) ([]execution.WorkspaceInfo, error) {
	return []execution.WorkspaceInfo{{ID: "app", Title: "app", WorkspaceRoot: "/w/app"}}, nil
}

func (*kit) Features(context.Context) (execution.Capabilities, error) {
	on := execution.Availability{Available: true}
	return execution.Capabilities{
		Models: []execution.Model{{ID: "any", Label: "Any", Availability: on}},
		Actions: []execution.Action{
			{ID: "inspect", Label: "Inspect", Target: execution.TargetProject, Confirm: "Look inside?", Availability: on,
				Callers: []execution.Caller{execution.CallerUser, execution.CallerAgent},
				Input:   []execution.Field{{ID: "label", Label: "Label", Kind: execution.FieldText, Required: true}}},
			{ID: "wipe", Label: "Wipe", Target: execution.TargetProject, Confirm: "Wipe it?", Destructive: true, Availability: on,
				Callers: []execution.Caller{execution.CallerUser}},
		},
	}, nil
}

func (k *kit) FeaturesForWorkspace(ctx context.Context, _, _ string) (execution.Capabilities, error) {
	c, err := k.Features(ctx)
	c.Models[0].ID = "scoped"
	return c, err
}

func (k *kit) Act(_ context.Context, r execution.ActionRequest) (execution.ActionResult, error) {
	k.ran = append(k.ran, r)
	return execution.ActionResult{Message: "Did " + r.ID, Facts: []execution.Fact{{ID: "f", Label: "Found", Value: "it"}}}, nil
}

// setup is the harness's connection setup on one machine.
type setup struct{ harness.Connector }

func (setup) Summary(context.Context) harness.Summary {
	return harness.Summary{ConnectionID: dbtest.T3Connection, Configured: true, Connected: true}
}

func (s setup) Status(ctx context.Context, _ bool) (harness.Status, error) {
	return harness.Status{Summary: s.Summary(ctx), State: "connected"}, nil
}

// An agent over MCP and a person over the CLI read what a harness offers and
// run its actions, through the real REST handler: MCP is always an agent, the
// CLI is one only in an agent's session, and a person's own actions stay out
// of an agent's reach.
func TestHarnessContract(t *testing.T) {
	kit := &kit{Adapter: t3.NewAdapter(t3.NewFake())}
	s := captest.New(t, &testDB, captest.WithAdapter(kit), captest.WithDeps(func(d *api.Deps) {
		var err error
		if d.Connectors, err = harness.NewConnectors(d.Harnesses, map[int64]map[string]harness.Connector{db.LocalMachine: {t3.Kind: setup{}}}); err != nil {
			t.Fatal(err)
		}
	}))
	if _, err := s.Engine.Discovery.FullSync(t.Context()); err != nil {
		t.Fatal(err)
	}
	workspace := db.WorkspaceID(dbtest.T3Connection, "app", "/w/app")
	destinations, err := s.REST.ProjectSummaries(t.Context())
	if err != nil || len(destinations.Groups) != 1 {
		t.Fatalf("projects %+v %v", destinations, err)
	}
	projectID := destinations.Groups[0].ID

	// The server's own machine, and the same one by id.
	for _, args := range []map[string]any{{"kind": t3.Kind}, {"kind": t3.Kind, "machineId": db.LocalMachine}} {
		var list client.Harnesses
		machine := map[string]any{}
		if id, ok := args["machineId"]; ok {
			machine["machineId"] = id
		}
		list = captest.Tool[client.Harnesses](s, "harness_list", machine)
		if _, ok := list.Lookup(t3.Kind); !ok || list.Machine.ID != db.LocalMachine {
			t.Errorf("harness_list %v: %+v", machine, list)
		}
		st := captest.Tool[client.HarnessStatus](s, "harness_status", args)
		if st.Kind != t3.Kind || st.State != "connected" {
			t.Errorf("harness_status %v: %+v", args, st)
		}
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"harness_list", map[string]any{"machineId": 999}, "not found"},
		{"harness_status", map[string]any{"kind": t3.Kind, "machineId": 999}, "not found"},
		{"harness_status", map[string]any{"kind": ""}, "harness_list"},
		{"harness_status", map[string]any{"kind": "nope"}, "nope"},
		{"harness_models", map[string]any{"connectionId": 0}, "project_list"},
		{"harness_models", map[string]any{"connectionId": 1, "workspaceId": ""}, "workspaceId is empty"},
		{"list_models", map[string]any{"connectionId": 1, "bindingId": 3}, "bindingId"},
	} {
		if msg := s.Call(c.tool, c.args, nil); !strings.Contains(msg, c.want) {
			t.Errorf("%s %v: %q", c.tool, c.args, msg)
		}
	}

	connections := captest.Tool[capharness.ConnectionsOut](s, "harness_connections", nil)
	if len(connections.Connections) != 1 || connections.Connections[0].ID != dbtest.T3Connection {
		t.Fatalf("harness_connections %+v", connections)
	}
	// The default is the team's (ADR 0033), set as a person sets it.
	prefs := captest.Tool[client.Preferences](s, "harness_preferences", nil)
	if prefs.DefaultConnectionID != nil {
		t.Fatalf("preferences before %+v", prefs)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, s.REST.BaseURL+"/api/preferences/default-connection",
		strings.NewReader(fmt.Sprintf(`{"connectionId":%d}`, dbtest.T3Connection)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("set the default connection: %d", res.StatusCode)
	}
	prefs = captest.Tool[client.Preferences](s, "get_preferences", nil)
	if prefs.DefaultConnectionID == nil || *prefs.DefaultConnectionID != dbtest.T3Connection {
		t.Fatalf("preferences %+v", prefs)
	}

	// Models of the connection, or of one workspace; an agent is not shown
	// what only a person may run.
	for want, args := range map[string]map[string]any{
		"any": {"connectionId": dbtest.T3Connection}, "scoped": {"connectionId": dbtest.T3Connection, "workspaceId": workspace},
	} {
		out := captest.Tool[capharness.ModelsOut](s, "harness_models", args)
		if out.Capabilities == nil || len(out.Capabilities.Models) != 1 || out.Capabilities.Models[0].ID != want ||
			slices.ContainsFunc(out.Capabilities.Actions, func(a execution.Action) bool { return a.ID == "wipe" }) {
			t.Errorf("harness_models %v: %+v", args, out.Capabilities)
		}
	}

	// Actions.
	target := func(more map[string]any) map[string]any {
		args := map[string]any{"projectId": projectID, "onConnectionId": dbtest.T3Connection, "workspaceId": workspace}
		for k, v := range more {
			args[k] = v
		}
		return args
	}
	actions := captest.Tool[capharness.ActionListOut](s, "harness_action_list", target(nil))
	if len(actions.Actions) != 1 || actions.Actions[0].ID != "inspect" {
		t.Fatalf("an agent's actions %+v", actions)
	}
	result := captest.Tool[execution.ActionResult](s, "harness_action_run", target(map[string]any{"actionId": "inspect", "input": map[string]any{"label": "x"}, "confirmed": true}))
	if result.Message != "Did inspect" || len(result.Facts) != 1 || len(kit.ran) != 1 || !kit.ran[0].Confirmed || string(kit.ran[0].Input) != `{"label":"x"}` {
		t.Fatalf("harness_action_run %+v ran %+v", result, kit.ran)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"harness_action_run", target(map[string]any{"actionId": "wipe", "confirmed": true}), "available to users only"},
		{"harness_action_run", map[string]any{"actionId": "inspect"}, "exactly one"},
		{"harness_action_run", map[string]any{"actionId": "inspect", "taskId": 1, "connectionId": 1}, "exactly one"},
		{"run_action", target(map[string]any{"actionId": "inspect", "input": []string{"x"}}), "input"},
		{"list_actions", map[string]any{"projectId": projectID, "onConnectionId": 1}, "workspaceId from project_list"},
	} {
		if msg := s.Call(c.tool, c.args, nil); !strings.Contains(msg, c.want) {
			t.Errorf("%s %v: %q", c.tool, c.args, msg)
		}
	}
	flags := []string{"--project", fmt.Sprint(projectID), "--on-connection", "1", "--workspace-id", workspace}
	for _, c := range []struct {
		session string
		args    []string
		code    int
		want    string
	}{
		{"", []string{"harness", "action", "list"}, 0, "wipe  Wipe"},
		{"th-1", []string{"action", "ls", "--json"}, 0, `"inspect"`},
		{"", []string{"harness", "action", "run", "wipe", "--confirm"}, 0, "Did wipe"},
		{"th-1", []string{"action", "run", "wipe", "--confirm"}, 1, "available to users only"},
		{"", []string{"action", "run", "wipe"}, 1, "onfirm"},
	} {
		code, out, stderr := s.Stage(c.session, "", append(c.args, flags...)...)
		if code != 0 {
			out = stderr
		}
		if code != c.code || !strings.Contains(out, c.want) || c.session != "" && code == 0 && strings.Contains(out, "wipe") {
			t.Errorf("session %q %v: %d %s", c.session, c.args, code, out)
		}
	}
	if len(kit.ran) != 2 {
		t.Errorf("ran %+v", kit.ran)
	}

	s.SameJSON("harness_list", nil, "harness", "list")
	s.SameJSON("harness_connections", nil, "harness", "connections")
	s.SameJSON("harness_preferences", nil, "harness", "preferences")
	s.SameJSON("harness_models", map[string]any{"connectionId": 1}, "models", "--connection", "1")
	s.Commands([]captest.Command{
		{Args: []string{"harness"}, Want: "stage harness " + t3.Kind + " status"},
		{Args: []string{"harness", "list", "--machine", "1"}, Want: "available"},
		{Args: []string{"harness", "status", t3.Kind, "--machine", "1"}, Want: t3.Kind + " connected"},
		{Args: []string{"harness", "status"}, Code: 2, Want: "want one KIND"},
		{Args: []string{"harness", "connections"}, Want: "active"},
		{Args: []string{"harness", "preferences"}, Want: "default connection  1"},
		{Args: []string{"models", "ls", "--connection", "1", "--workspace-id", workspace}, Want: "scoped  Any"},
		{Args: []string{"models", "--connection", "1", "--binding", "3"}, Code: 2, Want: "--binding was retired"},
	})
}
