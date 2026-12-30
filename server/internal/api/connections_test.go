package api_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/t3setup"
)

type connection struct {
	ID          int64   `json:"id"`
	Harness     string  `json:"harness"`
	Active      bool    `json:"active"`
	Label       string  `json:"label"`
	Configured  bool    `json:"configured"`
	RetiredAt   *string `json:"retiredAt"`
	ForgottenAt *string `json:"forgottenAt"`
	Tasks       int     `json:"tasks"`
	Bindings    int     `json:"bindings"`
}

func TestPairingAnotherT3RetiresTheConnectionAndItsLinks(t *testing.T) {
	e := newEnv(t, func(d *api.Deps) {
		a, err := d.Engine.Connections.Adapter(d.Store.ActiveID(db.LocalMachine, "t3"))
		if err != nil {
			t.Fatal(err)
		}
		client := a.(*t3.Adapter).Client
		withT3Setup(d, t3setup.Options{Client: client, Fake: true,
			OnSwitched: func(sw harness.Switch) {
				local, _ := d.Engine.Connections.Machines().Local(db.LocalMachine)
				local.Install(sw.Old, sw.New, t3.NewConnectionAdapter(client, sw.New))
			}})
	})
	first := e.store.ActiveID(db.LocalMachine, "t3")
	if _, err := e.store.SwitchInstance(t.Context(), db.LocalMachine, t3.Descriptor, t3.FakeEnvironmentID, "box a", 0); err != nil {
		t.Fatal(err)
	}
	p := e.project("/w/app")
	tk := e.task(p.ID, "Run", nil)
	var started task
	e.must("POST", fmt.Sprintf("/api/tasks/%d/start", tk.ID), nil, 200, &started)
	if started.Links.Web == "" || started.Links.Native == "" {
		t.Fatalf("no link before the switch %+v", started)
	}

	e.must("DELETE", "/api/harnesses/t3/connection", nil, 200, nil)
	e.fake.SetProbe(t3.Probe{Reachable: true, CheckedAt: time.Now(), Identity: &t3.Identity{EnvironmentID: "env-b", Label: "box b"}})
	var paired struct {
		ConnectionID int64       `json:"connectionId"`
		Replaced     *connection `json:"replaced"`
	}
	e.must("POST", "/api/harnesses/t3/actions/pair", map[string]any{"code": "abc"}, 200, &paired)
	if paired.Replaced == nil || paired.Replaced.ID != first || paired.Replaced.Active || paired.Replaced.Label != "box a" {
		t.Fatalf("replaced %+v", paired.Replaced)
	}
	second := e.store.ActiveID(db.LocalMachine, "t3")
	if second == first || paired.ConnectionID != second {
		t.Fatalf("connection %d -> %d (status %d)", first, second, paired.ConnectionID)
	}

	var got struct {
		task
		Harness          string `json:"harness"`
		ConnectionID     int64  `json:"connectionId"`
		ConnectionActive bool   `json:"connectionActive"`
		ConnectionLabel  string `json:"connectionLabel"`
	}
	e.must("GET", fmt.Sprintf("/api/tasks/%d", tk.ID), nil, 200, &got)
	if got.ConnectionID != first || got.ConnectionActive || got.ConnectionLabel != "box a" || got.Harness != "t3" || got.State != "running" {
		t.Fatalf("replaced task %+v", got)
	}
	// A retired connection is never reached again: its links are the stored
	// observation's, naming the old environment, never the new T3's.
	if got.Links != started.Links || strings.Contains(got.Links.Web, "env-b") || strings.Contains(got.Links.Native, "env-b") ||
		got.Links.Native != t3.AppThreadURL(t3.FakeEnvironmentID, *started.ExternalSessionID) {
		t.Fatalf("retired links %+v, want the old environment's %+v", got.Links, started.Links)
	}

	var list struct {
		Connections []connection `json:"connections"`
	}
	e.must("GET", "/api/connections", nil, 200, &list)
	byID := map[int64]connection{}
	for _, c := range list.Connections {
		byID[c.ID] = c
	}
	if c := byID[first]; c.Active || c.Configured || c.RetiredAt == nil || c.Tasks != 1 || c.Bindings != 1 {
		t.Fatalf("replaced connection %+v", c)
	}
	if c := byID[second]; !c.Active || c.Label != "box b" || c.Bindings != 0 {
		t.Fatalf("new connection %+v", c)
	}

	e.must("DELETE", fmt.Sprintf("/api/connections/%d", second), nil, 409, nil)
	e.must("DELETE", fmt.Sprintf("/api/connections/%d", first), nil, 204, nil)
	e.must("DELETE", fmt.Sprintf("/api/connections/%d", first), nil, 404, nil)
	e.must("GET", "/api/connections", nil, 200, &list)
	for _, c := range list.Connections {
		if c.ID == first && (c.ForgottenAt == nil || c.Bindings != 0) {
			t.Fatalf("forgotten %+v", c)
		}
	}
}

func TestForgettingADisconnectedConnectionRetiresIt(t *testing.T) {
	e := newEnv(t, func(d *api.Deps) {
		a, err := d.Engine.Connections.Adapter(d.Store.ActiveID(db.LocalMachine, "t3"))
		if err != nil {
			t.Fatal(err)
		}
		client := a.(*t3.Adapter).Client
		withT3Setup(d, t3setup.Options{Client: client, Fake: true})
	})
	first := e.store.ActiveID(db.LocalMachine, "t3")
	if _, err := e.store.SwitchInstance(t.Context(), db.LocalMachine, t3.Descriptor, t3.FakeEnvironmentID, "box a", 0); err != nil {
		t.Fatal(err)
	}
	p := e.project("/w/app")
	e.task(p.ID, "Planned", nil)
	e.must("PUT", "/api/preferences/default-connection", map[string]any{"connectionId": first}, 200, nil)
	// Connected: in use, never forgotten.
	e.must("DELETE", fmt.Sprintf("/api/connections/%d", first), nil, 409, nil)

	e.must("DELETE", "/api/harnesses/t3/connection", nil, 200, nil)
	if _, ok := e.engine.Connections.Machines().Adapter(first); !ok {
		t.Fatal("a disconnected connection keeps its adapter until it is forgotten")
	}
	e.must("DELETE", fmt.Sprintf("/api/connections/%d", first), nil, 204, nil)
	var list struct {
		Connections []connection `json:"connections"`
	}
	e.must("GET", "/api/connections", nil, 200, &list)
	for _, c := range list.Connections {
		if c.ID == first && (c.Active || c.RetiredAt == nil || c.ForgottenAt == nil || c.Bindings != 0 || c.Tasks != 1) {
			t.Fatalf("forgotten %+v", c)
		}
	}
	if e.store.ActiveID(db.LocalMachine, "t3") != 0 {
		t.Fatalf("an active T3 is left: %d", e.store.ActiveID(db.LocalMachine, "t3"))
	}
	// Its adapter is gone: pairing T3 again never reaches it.
	if _, ok := e.engine.Connections.Machines().Adapter(first); ok {
		t.Fatal("the forgotten connection's adapter is still installed")
	}
	if _, err := e.engine.Connections.Adapter(first); err == nil {
		t.Fatal("the forgotten connection is still reachable")
	}
	var prefs struct {
		DefaultConnectionID *int64 `json:"defaultConnectionId"`
	}
	e.must("GET", "/api/preferences", nil, 200, &prefs)
	if prefs.DefaultConnectionID != nil {
		t.Fatalf("default kept on a forgotten connection: %d", *prefs.DefaultConnectionID)
	}
	e.must("DELETE", fmt.Sprintf("/api/connections/%d", first), nil, 404, nil)
}

// connectionsOf lists the connections cookie sees, by ID.
func (se *sharingEnv) connectionsOf(t *testing.T, cookie string) map[int64]map[string]any {
	t.Helper()
	var list struct{ Connections []map[string]any }
	se.do(t, call{method: "GET", path: "/api/connections", cookie: cookie}, 200, &list)
	out := map[int64]map[string]any{}
	for _, c := range list.Connections {
		out[int64(c["id"].(float64))] = c
	}
	return out
}

// A connection grant reveals and runs that connection only: a minimal
// record without settings or counts, no configuration, no siblings. A
// machine grant covers connections added later. The last revocation ends
// use even while the connection stays the cached default.
func TestTeamsConnectionGrants(t *testing.T) {
	se := newSharingEnv(t)
	c1 := fmt.Sprintf("/api/connections/%d", se.c1)
	c2 := fmt.Sprintf("/api/connections/%d", se.c2)

	if got := se.connectionsOf(t, se.bob); got[se.c1] != nil || got[se.c2] != nil {
		t.Fatalf("private connections listed: %v", got)
	}
	var g struct{ ID int64 }
	se.do(t, call{method: "PUT", path: c1 + "/grants", body: fmt.Sprintf(`{"subject":{"kind":"member","userId":%d}}`, se.bobID), cookie: se.alice}, 201, &g)
	se.do(t, call{method: "PUT", path: "/api/preferences/default-connection", body: fmt.Sprintf(`{"connectionId":%d}`, se.c1), cookie: se.alice}, 200, nil)
	// /api/connections lists active connections only once they run; a
	// replaced one is always listed, so retire c1 to read its record.
	if err := se.store.WriteResources(t.Context(), func(tx db.ResourceTx) error { return tx.Connections().Retire(t.Context(), se.c1) }); err != nil {
		t.Fatal(err)
	}

	bob := se.connectionsOf(t, se.bob)
	if bob[se.c2] != nil || bob[se.c1] == nil {
		t.Fatalf("connection grantee connections = %v", bob)
	}
	if keys := sortedKeys(bob[se.c1]); keys != "access,active,configured,harness,id,label,machineId,retiredAt" {
		t.Fatalf("connection grantee record = %s", keys)
	}
	if a := bob[se.c1]["access"].(map[string]any); a["use"] != true || a["configure"] != false || fmt.Sprint(a["sources"]) != "[connection_member]" {
		t.Fatalf("connection grantee access = %v", a)
	}
	for _, denied := range []call{
		{method: "PUT", path: c1 + "/auto-complete", body: `{"autoComplete":true}`},
		{method: "PUT", path: c1 + "/new-task-config", body: `{}`},
		{method: "GET", path: c1 + "/facts"},
		{method: "GET", path: c1 + "/directories"},
		{method: "DELETE", path: c1},
		{method: "GET", path: c1 + "/actions"},
	} {
		denied.cookie = se.bob
		se.code(t, denied, 403, "resource_forbidden")
	}
	se.do(t, call{method: "GET", path: c2 + "/capabilities", cookie: se.bob}, 404, nil)
	se.do(t, call{method: "GET", path: c2 + "/workspaces", cookie: se.bob}, 404, nil)
	se.do(t, call{method: "PUT", path: c2 + "/auto-complete", body: `{"autoComplete":true}`, cookie: se.bob}, 404, nil)

	// The owner configures; the full record carries access.
	if a := se.connectionsOf(t, se.alice)[se.c1]; sortedKeys(a) != "access,active,autoComplete,bindings,configured,forgottenAt,harness,id,label,machineId,newTaskConfig,retiredAt,tasks" ||
		a["access"].(map[string]any)["configure"] != true {
		t.Fatalf("owner record = %v", a)
	}

	// A machine grant to Carol reaches a connection added afterwards.
	var mg struct{ ID int64 }
	se.do(t, call{method: "PUT", path: fmt.Sprintf("/api/machines/%d/grants", se.machine), body: `{"subject":{"kind":"team"}}`, cookie: se.alice}, 201, &mg)
	c3 := se.addConnection(t, "claude", "Claude")
	carol := se.connectionsOf(t, se.carol)
	if carol[se.c1] == nil || carol[se.c1]["access"].(map[string]any)["configure"] != true {
		t.Fatalf("machine grantee connections = %v", carol)
	}
	if cs := se.machines(t, se.carol)[se.machine]["connections"].([]any); len(cs) != 2 || cs[1].(map[string]any)["id"] != float64(c3) {
		t.Fatalf("machine grantee machine connections = %v", cs)
	}

	// Revoke everything: Bob loses c1 though it is still the default.
	se.do(t, call{method: "DELETE", path: fmt.Sprintf("/api/machines/%d/grants/%d", se.machine, mg.ID), cookie: se.alice}, 200, nil)
	var revoked struct{ AccessLoss map[string]any }
	se.do(t, call{method: "DELETE", path: fmt.Sprintf("%s/grants/%d", c1, g.ID), cookie: se.alice}, 200, &revoked)
	if users := revoked.AccessLoss["users"].([]any); len(users) != 1 || users[0] != float64(se.bobID) {
		t.Fatalf("last revocation loss = %v", revoked.AccessLoss)
	}
	if got := se.connectionsOf(t, se.bob); got[se.c1] != nil {
		t.Fatalf("bob after revocation = %v", got)
	}
	if got := se.machines(t, se.bob); got[se.machine] != nil {
		t.Fatalf("bob still sees the machine: %v", got[se.machine])
	}
	se.do(t, call{method: "GET", path: c1 + "/capabilities", cookie: se.bob}, 404, nil)
	var resolved map[string]any
	se.do(t, call{method: "GET", path: "/api/connections/resolve?harness=t3", cookie: se.bob}, 200, &resolved)
	if resolved["id"] != float64(1) {
		t.Fatalf("resolve on the migrated machine = %v", resolved)
	}
}
