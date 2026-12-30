package serve_test

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// A stop pressed while the worker is offline survives a server restart and
// reaches the worker's harness once it reconnects (ADR 0041).
func TestStopReachesAWorkerThatWasOffline(t *testing.T) {
	short := isolate(t)
	upstream := freePort(t)
	proxy := proxyFor(t, upstream)
	var cut atomic.Bool // the worker's link to the server
	forward := proxy.Config.Handler
	proxy.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cut.Load() && strings.HasPrefix(r.URL.Path, "/api/worker/") {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		forward.ServeHTTP(w, r)
	})
	c := cfg(t, filepath.Join(short, "data"), upstream)
	c.PublicURL = proxy.URL
	mainHarness := newT3()
	setWorkflowHarnessIdentity(mainHarness.Fake, "main")
	server := start(t, c, mainHarness)

	fake := t3.NewFake()
	setWorkflowHarnessIdentity(fake, "worker")
	workspace := t.TempDir()
	external := fake.AddProject("Worker project", workspace)
	machineID, _ := joinWorkflowWorker(t, proxy, short, "worker", fake)
	h := proxy.Client()
	get := func(path string, out any) {
		t.Helper()
		(transportRequest{method: "GET", path: path}).send(t, h, proxy.URL, http.StatusOK, out)
	}
	online := func(want bool) func() bool {
		return func() bool {
			var list struct{ Machines []client.Machine }
			get("/api/machines", &list)
			for _, m := range list.Machines {
				if m.ID == machineID {
					return m.Online == want
				}
			}
			return false
		}
	}
	var harness client.HarnessStatus
	get(fmt.Sprintf("/api/machines/%d/harnesses/t3/status", machineID), &harness)
	workspaceID := db.WorkspaceID(harness.ConnectionID, external.ID, workspace)
	awaitSharedWorkflow(t, "discovery to import the worker project", func() bool {
		var catalog struct{ Workspaces []db.Workspace }
		get(fmt.Sprintf("/api/connections/%d/workspaces?refresh=false", harness.ConnectionID), &catalog)
		for _, w := range catalog.Workspaces {
			if w.WorkspaceID == workspaceID && w.Available {
				return true
			}
		}
		return false
	})
	var task client.Task
	browserPost(t, h, proxy.URL, "/api/tasks", fmt.Sprintf(`{"title":"Runs away","prompt":"p","connectionId":%d,"workspaceId":%q,"start":true}`,
		harness.ConnectionID, workspaceID), http.StatusCreated, &task)
	if task.State != db.StateRunning {
		t.Fatalf("launch: %+v", task)
	}

	cut.Store(true)
	proxy.CloseClientConnections()
	awaitSharedWorkflow(t, "the worker to go offline", online(false))
	var stopped client.Task
	browserPost(t, h, proxy.URL, fmt.Sprintf("/api/tasks/%d/stop", task.ID), "", http.StatusAccepted, &stopped)
	if stopped.Stop == nil || stopped.Stop.State != db.StopPending {
		t.Fatalf("stop while offline: %+v", stopped.Stop)
	}
	if err := server.stop(t); err != nil {
		t.Fatal(err)
	}
	start(t, c, mainHarness)
	if online(true)() {
		t.Fatal("the worker is online before its link is back")
	}
	cut.Store(false)
	awaitSharedWorkflow(t, "the kept stop to end the run", func() bool {
		var got client.Task
		get(fmt.Sprintf("/api/tasks/%d", task.ID), &got)
		return got.State == db.StateInterrupted
	})
}
