package opencode

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/opencode/opencodetest"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/remote/remotetest"
)

// Active sessions through a worker: subagents, archived sessions and ones
// that ended meanwhile are left out, and an older worker says to update it.
func TestActiveSessionsThroughWorker(t *testing.T) {
	base := opencodetest.New(t, "").Config.Handler
	sessions := map[string]session{
		"ses_run":   {ID: "ses_run", Title: "Try the router", ProjectID: "p", Location: location{Directory: "/repo"}, Time: wireTime{Created: 10, Updated: 20}},
		"ses_ask":   {ID: "ses_ask", Title: "Pick a name", ProjectID: "p", Location: location{Directory: "/repo"}, Time: wireTime{Created: 10, Updated: 30}},
		"ses_child": {ID: "ses_child", ParentID: "ses_run", ProjectID: "p", Location: location{Directory: "/repo"}, Time: wireTime{Created: 10, Updated: 40}},
		"ses_old":   {ID: "ses_old", ProjectID: "p", Location: location{Directory: "/repo"}, Time: wireTime{Created: 10, Updated: 40, Archived: 50}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/info", "/openapi.json":
			base.ServeHTTP(w, r)
		case "/api/session/active":
			fmt.Fprint(w, `{"data":{"ses_run":{"type":"running"},"ses_child":{"type":"running"},"ses_old":{"type":"running"},"ses_gone":{"type":"running"}}}`)
		case "/api/experimental/job":
			fmt.Fprint(w, `{"data":[]}`)
		case "/api/debug/location":
			fmt.Fprint(w, `[{"directory":"/repo"}]`)
		case "/api/form":
			fmt.Fprint(w, `{"location":{"directory":"/repo"},"data":[{"sessionID":"ses_ask"}]}`)
		case "/api/permission/request":
			fmt.Fprint(w, `{"location":{"directory":"/repo"},"data":[]}`)
		default:
			s, ok := sessions[strings.TrimPrefix(r.URL.Path, "/api/session/")]
			if !ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"_tag":"SessionNotFoundError","message":"gone"}`)
				return
			}
			_ = json.NewEncoder(w).Encode(envelope[session]{Data: s})
		}
	}))
	t.Cleanup(srv.Close)
	a, err := New(17, Settings{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	rig := remotetest.New(t, 2, map[int64]execution.Adapter{17: a})
	proxy := rig.Adapter(17)
	c, err := proxy.Features(t.Context())
	if err != nil || !c.Operations[execution.OpSessionList].Available {
		t.Fatalf("worker declaration %+v %v", c.Operations[execution.OpSessionList], err)
	}
	lister, ok := execution.As[execution.SessionLister](proxy)
	if !ok {
		t.Fatal("worker hides the session list")
	}
	out, err := lister.ActiveSessions(t.Context())
	if err != nil || out.Truncated || len(out.Sessions) != 2 {
		t.Fatalf("sessions %+v %v", out, err)
	}
	if ask, run := out.Sessions[0], out.Sessions[1]; ask.ID != "ses_ask" || !ask.NeedsInput || run.ID != "ses_run" || run.NeedsInput || run.Title != "Try the router" || run.Directory != "/repo" || run.Links.Web == "" {
		t.Fatalf("sessions %+v", out.Sessions)
	}

	rig.StopWorker()
	rig.SetMissingRequestKinds(remote.KindSessionList)
	rig.StartWorker()
	c, err = rig.Adapter(17).Features(t.Context())
	if op := c.Operations[execution.OpSessionList]; err != nil || op.Available || !strings.Contains(op.Reason, "Update Stage on the worker machine") {
		t.Fatalf("older worker %+v %v", op, err)
	}
	if _, ok := execution.As[execution.SessionLister](rig.Adapter(17)); ok {
		t.Fatal("older worker offers the session list")
	}
}
